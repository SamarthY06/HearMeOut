import { useRouter } from "expo-router";
import { useCallback, useEffect, useState } from "react";
import { AppState, StyleSheet, View } from "react-native";
import { appAlert } from "@/components/AppAlert";
import { Button } from "@/components/Button";
import { Txt } from "@/components/Text";
import { api, ApiRequestError } from "@/lib/api";
import { realtime } from "@/lib/realtime";
import { useT } from "@/lib/i18n";
import {
  isOfferRevoked,
  isSessionOffered,
  type SessionMode,
  type SessionOfferedEvent,
} from "@/lib/types";
import { useAuth } from "@/store/auth";
import { useListenerPresence } from "@/store/listenerPresence";
import { radius, spacing } from "@/theme";
import { useThemedStyles, type ThemedTokens } from "@/theme/ThemeProvider";

/**
 * Global incoming-offer host. Mounted once at the (app) layout so the accept/pass
 * card can appear on ANY screen while a verified listener is online, not only on
 * the Listen tab. It also fetches any pending offer whenever the app becomes
 * active, so a cold start from a tapped match-offer push surfaces the offer.
 *
 * This is the single owner of the offer state, subscription, poll, and presence
 * heartbeat: home.tsx no longer runs any of that.
 */
export function ListenerOfferHost() {
  const router = useRouter();
  const { t } = useT();
  const styles = useThemedStyles(makeStyles);
  const account = useAuth((s) => s.account);
  const online = useListenerPresence((s) => s.online);
  const setOnline = useListenerPresence((s) => s.setOnline);
  const hydrate = useListenerPresence((s) => s.hydrate);
  const [offer, setOffer] = useState<SessionOfferedEvent | null>(null);

  // Only a verified listener can receive offers; for everyone else this is a
  // pure no-op (nothing subscribed, nothing rendered).
  const isVerifiedListener =
    !!account?.is_listener && account.verification_status === "verified";
  const accountId = account?.id;

  // Map the REST poll shape (snake_case) onto the realtime event shape so the
  // OfferCard renders identically no matter which path surfaced the offer.
  const showPending = useCallback(
    (o: Awaited<ReturnType<typeof api.pendingOffer>>) => {
      if (!o || !o.request_id) return;
      setOffer(
        (cur) =>
          cur ?? {
            type: "session.offered",
            requestId: o.request_id as string,
            mode: (o.mode as SessionMode) ?? "chat",
            seekerAlias: o.seeker_alias ?? "Someone",
            topics: o.topics,
            genderPref: o.gender_pref,
            intent: o.intent,
            expiresInSec: o.expires_in_sec ?? 30,
          },
      );
    },
    [],
  );

  // Hydrate the online flag from the server once we know we're a verified
  // listener, so the host knows to run even if the listener never opened Home
  // this session (e.g. cold start from a tapped notification).
  useEffect(() => {
    if (isVerifiedListener) void hydrate();
  }, [isVerifiedListener, hydrate]);

  const handleEvent = useCallback((data: unknown) => {
    // A seeker is being offered to us; surface the accept/pass card with context.
    if (isSessionOffered(data)) {
      setOffer(data);
      return;
    }
    // The pending offer is no longer valid (seeker cancelled / taken by another
    // listener): dismiss the card so we don't accept a stale offer.
    if (isOfferRevoked(data)) {
      setOffer((cur) =>
        cur && data.requestId && cur.requestId !== data.requestId ? cur : null,
      );
    }
  }, []);

  // Realtime fast path: subscribe to our user channel while online. Guarded so we
  // never double-subscribe, and torn down on unmount / when going offline.
  useEffect(() => {
    if (!isVerifiedListener || !online || !accountId) return;
    let cancelled = false;
    let dispose: (() => void) | null = null;
    const channel = `user:${accountId}`;
    (async () => {
      try {
        await realtime.connect();
        if (!cancelled) dispose = realtime.subscribe(channel, handleEvent);
      } catch {
        /* connection retried by centrifuge */
      }
    })();
    return () => {
      cancelled = true;
      dispose?.();
    };
  }, [isVerifiedListener, online, accountId, handleEvent]);

  // Poll fallback: realtime is the fast path, but a seeker can request in the
  // brief window before our subscription establishes (user channels don't replay),
  // so also poll for a pending offer while online.
  useEffect(() => {
    if (!isVerifiedListener || !online) return;
    let stop = false;
    const tick = async () => {
      if (stop) return;
      try {
        showPending(await api.pendingOffer());
      } catch {
        /* keep polling */
      }
    };
    const id = setInterval(tick, 2000);
    void tick();
    return () => {
      stop = true;
      clearInterval(id);
    };
  }, [isVerifiedListener, online, showPending]);

  // Presence heartbeat: while online + foregrounded, ping every 15s so the server
  // knows we're alive. Backgrounding stops the beats -> the server drops us within
  // the presence TTL (so seekers never match a dead listener). If presence lapsed
  // (e.g. long background), go back offline so the user re-announces.
  useEffect(() => {
    if (!isVerifiedListener || !online) return;
    let stop = false;
    const beat = async () => {
      if (stop || AppState.currentState !== "active") return;
      try {
        const r = await api.heartbeat();
        if (!r.available) setOnline(false);
      } catch {
        /* transient; next beat retries */
      }
    };
    const id = setInterval(beat, 15000);
    void beat();
    const sub = AppState.addEventListener("change", (s) => {
      if (s === "active") void beat();
    });
    return () => {
      stop = true;
      clearInterval(id);
      sub.remove();
    };
  }, [isVerifiedListener, online, setOnline]);

  // Cold-start / return-to-foreground: fetch any pending offer once so a tapped
  // match-offer push (app backgrounded or killed) surfaces the card even before
  // the realtime subscription or poll interval has established.
  useEffect(() => {
    if (!isVerifiedListener) return;
    const fetchOnce = () => {
      void (async () => {
        try {
          showPending(await api.pendingOffer());
        } catch {
          /* best-effort */
        }
      })();
    };
    fetchOnce();
    const sub = AppState.addEventListener("change", (s) => {
      if (s === "active") fetchOnce();
    });
    return () => sub.remove();
  }, [isVerifiedListener, showPending]);

  const accept = async () => {
    if (!offer) return;
    const current = offer;
    setOffer(null);
    try {
      const res = await api.acceptOffer(current.requestId);
      router.push({
        pathname: "/(app)/session/[id]",
        params: {
          id: res.session.id,
          mode: current.mode,
          peer: res.listener_alias,
        },
      });
    } catch (e) {
      if (e instanceof ApiRequestError && e.code === "offer_gone") {
        appAlert(t("listener.justMissed"), t("listener.justMissedBody"));
      } else {
        appAlert(
          t("listener.couldNotAccept"),
          e instanceof Error ? e.message : t("common.retry"),
        );
      }
    }
  };

  const pass = async () => {
    if (!offer) return;
    const current = offer;
    setOffer(null);
    try {
      await api.declineOffer(current.requestId);
    } catch {
      /* best-effort */
    }
  };

  if (!isVerifiedListener || !offer) return null;
  return <OfferCard offer={offer} onAccept={accept} onPass={pass} styles={styles} />;
}

// OfferCard shows an incoming match with enough context for the listener to
// accept knowing who they're about to support and why.
function OfferCard({
  offer,
  onAccept,
  onPass,
  styles,
}: {
  offer: SessionOfferedEvent;
  onAccept: () => void;
  onPass: () => void;
  styles: ReturnType<typeof makeStyles>;
}) {
  const { t } = useT();
  const topics = offer.topics?.length
    ? offer.topics.join(", ")
    : t("offer.something");
  return (
    <View style={styles.offerOverlay}>
      <View style={styles.offerCard}>
        <View style={styles.offerBadge}>
          <Txt style={styles.offerBadgeGlyph}>💛</Txt>
        </View>
        <Txt variant="heading" style={styles.offerTitle}>
          {t("listener.someoneWantsTalk")}
        </Txt>
        <Txt variant="muted" style={styles.offerLine}>
          {t("offer.wants", {
            name: offer.seekerAlias,
            mode: offer.mode === "call" ? t("offer.modeCall") : t("offer.modeChat"),
            topics,
          })}
        </Txt>
        {!!offer.intent && (
          <View style={styles.offerNote}>
            <Txt style={styles.offerNoteText}>&ldquo;{offer.intent}&rdquo;</Txt>
          </View>
        )}
        <View style={styles.offerActions}>
          <Button label={t("listener.accept")} onPress={onAccept} style={styles.offerBtn} />
          <Button
            label={t("listener.pass")}
            variant="ghost"
            onPress={onPass}
            style={styles.offerBtn}
          />
        </View>
      </View>
    </View>
  );
}

const makeStyles = (t: ThemedTokens) =>
  StyleSheet.create({
    // ---- Live offer popup (mockup frame 7): centered dimmed overlay + calm card ----
    offerOverlay: {
      position: "absolute",
      top: 0,
      left: 0,
      right: 0,
      bottom: 0,
      backgroundColor: t.colors.overlay,
      alignItems: "center",
      justifyContent: "center",
      padding: spacing.lg,
    },
    offerCard: {
      width: "100%",
      backgroundColor: t.colors.surface,
      borderRadius: radius.xl,
      borderWidth: 1,
      borderColor: t.colors.borderSoft,
      padding: spacing.lg,
      alignItems: "center",
      gap: spacing.sm,
      ...t.elevation.lg,
    },
    offerBadge: {
      width: 56,
      height: 56,
      borderRadius: radius.pill,
      backgroundColor: t.colors.primarySoft,
      alignItems: "center",
      justifyContent: "center",
      marginBottom: spacing.xs,
    },
    offerBadgeGlyph: { fontSize: 26 },
    offerTitle: { textAlign: "center" },
    offerLine: { lineHeight: 22, textAlign: "center" },
    offerNote: {
      alignSelf: "stretch",
      padding: spacing.md,
      borderRadius: radius.md,
      backgroundColor: t.colors.bg,
      borderWidth: 1,
      borderColor: t.colors.border,
    },
    offerNoteText: { color: t.colors.text, fontStyle: "italic", textAlign: "center" },
    offerActions: {
      flexDirection: "row",
      gap: spacing.sm,
      alignSelf: "stretch",
      marginTop: spacing.sm,
    },
    offerBtn: { flex: 1 },
  });
