import { useRouter } from "expo-router";
import * as ImagePicker from "expo-image-picker";
import * as FileSystem from "expo-file-system/legacy";
import { useCallback, useEffect, useState } from "react";
import {
  AppState,
  Image,
  Pressable,
  ScrollView,
  StyleSheet,
  Switch,
  View,
} from "react-native";
import { appAlert } from "@/components/AppAlert";
import { Avatar } from "@/components/Avatar";
import { Button } from "@/components/Button";
import { Screen } from "@/components/Screen";
import { SegmentedControl } from "@/components/SegmentedControl";
import { TextField } from "@/components/TextField";
import { Txt } from "@/components/Text";
import { Icon } from "@/components/Icon";
import { api, ApiRequestError } from "@/lib/api";
import { TOPICS } from "@/lib/options";
import { realtime } from "@/lib/realtime";
import { useT } from "@/lib/i18n";
import {
  isScheduleConnect,
  isSessionOffered,
  type GenderPref,
  type Role,
  type SessionMode,
  type SessionOfferedEvent,
} from "@/lib/types";
import { useAuth } from "@/store/auth";
import { useExitConfirm } from "@/lib/useExitConfirm";
import { colors, elevation, font, radius, spacing } from "@/theme";

const HERO = require("../../../assets/art/hero.png");

// Gender preference options for the seeker intake. "Anyone" is the default so
// matching stays unbiased; picking a specific option becomes a hard filter.
const GENDER_PREFS: { value: GenderPref; labelKey: string }[] = [
  { value: "any", labelKey: "intake.anyone" },
  { value: "female", labelKey: "intake.woman" },
  { value: "male", labelKey: "intake.man" },
  { value: "nonbinary", labelKey: "intake.nonbinary" },
];

export default function HomeScreen() {
  const [mode, setMode] = useState<Role>("seeker");
  const { t } = useT();
  useScheduleConnect();
  useExitConfirm();
  return (
    <Screen gradient>
      <Header />
      <View style={styles.modeSwitch}>
        <SegmentedControl<Role>
          segments={[
            { value: "seeker", label: t("home.seekerTab") },
            { value: "listener", label: t("home.listenerTab") },
          ]}
          value={mode}
          onChange={setMode}
        />
      </View>
      {mode === "seeker" ? <SeekerPane /> : <ListenerPane />}
    </Screen>
  );
}

// useScheduleConnect listens for the scheduler's due-time prompt. When a
// scheduled session comes due, the seeker is offered a one-tap reconnect with
// the pinned listener (reusing the normal preferred-listener flow); the listener
// is nudged to come online and accept.
function useScheduleConnect() {
  const account = useAuth((s) => s.account);
  const router = useRouter();
  useEffect(() => {
    if (!account?.id) return;
    const channel = `user:${account.id}`;
    let active = true;
    (async () => {
      await realtime.connect();
      if (!active) return;
      realtime.subscribe(channel, (data) => {
        if (!isScheduleConnect(data)) return;
        const iAmSeeker = data.seekerId === account.id;
        if (iAmSeeker) {
          appAlert("Time to talk", "Your scheduled session is ready.", [
            { text: "Later", style: "cancel" },
            {
              text: "Reconnect",
              onPress: async () => {
                try {
                  const res = await api.requestSession(data.mode, {
                    preferredListenerId: data.listenerId,
                  });
                  router.push({
                    pathname: "/(app)/searching",
                    params: { requestId: res.request_id, mode: data.mode },
                  });
                } catch {
                  appAlert("They are not online yet", "Try again in a moment.");
                }
              },
            },
          ]);
        } else {
          appAlert(
            "Scheduled session",
            "Someone you scheduled with is ready. Go online to connect.",
          );
        }
      });
    })();
    return () => {
      active = false;
      realtime.unsubscribe(channel);
    };
  }, [account?.id, router]);
}

function Header() {
  const account = useAuth((s) => s.account);
  const avatar = useAuth((s) => s.avatar);
  const logout = useAuth((s) => s.logout);
  const router = useRouter();
  return (
    <View style={styles.header}>
      <View style={styles.headerLeft}>
        <Avatar name={account?.alias ?? "You"} size={46} avatar={avatar} />
        <View>
          <Txt variant="muted">You are</Txt>
          <Txt variant="heading">{account?.alias ?? "Anonymous"}</Txt>
        </View>
      </View>
      <Pressable
        hitSlop={10}
        onPress={() => {
          appAlert("Log out?", "You can sign back in anytime.", [
            { text: "Cancel", style: "cancel" },
            {
              text: "Log out",
              style: "destructive",
              onPress: () => {
                void logout();
                router.replace("/(auth)/sign-in");
              },
            },
          ]);
        }}
      >
        <Txt variant="muted">Log out</Txt>
      </Pressable>
    </View>
  );
}

function SeekerPane() {
  const router = useRouter();
  const { t } = useT();
  // When set, the intake sheet is open for this mode.
  const [intakeMode, setIntakeMode] = useState<SessionMode | null>(null);

  return (
    <>
      <View style={styles.body}>
        <View style={styles.heroCard}>
          <Image source={HERO} style={styles.heroImg} />
          <View style={styles.heroBody}>
            <Txt style={styles.heroTitle}>{t("home.feeling")}</Txt>
            <Txt variant="muted" style={styles.heroLead}>
              {t("home.lead")}
            </Txt>
            <Button label={t("home.quickChat")} onPress={() => setIntakeMode("chat")} />
          </View>
        </View>

        <View style={styles.actionRow}>
          <Button
            label={t("home.quickCall")}
            variant="secondary"
            onPress={() => setIntakeMode("call")}
            style={styles.rowBtn}
          />
          <Button
            label={t("home.browse")}
            variant="ghost"
            onPress={() => router.push("/(app)/browse")}
            style={styles.rowBtn}
          />
        </View>
      </View>

      <View style={styles.footerLinks}>
        <Pressable
          style={styles.navItem}
          onPress={() => router.push("/(app)/connections")}
        >
          <Icon name="people-outline" size={22} color={colors.primary} />
          <Txt variant="muted" style={styles.navLabel}>
            {t("home.yourPeople")}
          </Txt>
        </Pressable>
        <Pressable
          style={styles.navItem}
          onPress={() => router.push("/(app)/wallet")}
        >
          <Icon name="wallet-outline" size={22} color={colors.primary} />
          <Txt variant="muted" style={styles.navLabel}>
            {t("home.wallet")}
          </Txt>
        </Pressable>
        <Pressable
          style={styles.navItem}
          onPress={() => router.push("/(app)/preferences")}
        >
          <Icon name="settings-outline" size={22} color={colors.primary} />
          <Txt variant="muted" style={styles.navLabel}>
            {t("home.preferences")}
          </Txt>
        </Pressable>
      </View>

      {intakeMode && (
        <IntakeSheet mode={intakeMode} onClose={() => setIntakeMode(null)} />
      )}
    </>
  );
}

// IntakeSheet gathers what the seeker wants this session (who to talk to, about
// what, and an optional note) before dispatching to the matcher.
function IntakeSheet({
  mode,
  onClose,
}: {
  mode: SessionMode;
  onClose: () => void;
}) {
  const router = useRouter();
  const { t } = useT();
  const [genderPref, setGenderPref] = useState<GenderPref>("any");
  const [topics, setTopics] = useState<string[]>([]);
  const [note, setNote] = useState("");
  const [submitting, setSubmitting] = useState(false);

  const toggleTopic = (topic: string) =>
    setTopics((cur) =>
      cur.includes(topic) ? cur.filter((x) => x !== topic) : [...cur, topic],
    );

  const start = async () => {
    setSubmitting(true);
    try {
      const res = await api.requestSession(mode, {
        genderPref,
        topics,
        intent: note.trim() || undefined,
      });
      onClose();
      router.push({
        pathname: "/(app)/searching",
        params: { requestId: res.request_id, mode },
      });
    } catch (e) {
      if (e instanceof ApiRequestError && e.code === "waitlisted") {
        onClose();
        router.push("/(app)/waitlist");
        return;
      }
      if (e instanceof ApiRequestError && e.code === "insufficient_balance") {
        onClose();
        router.push("/(app)/wallet");
        return;
      }
      if (e instanceof ApiRequestError && e.code === "no_listeners") {
        // Offer the AI companion as the no-human-free fallback (if enabled).
        let aiEnabled = false;
        try {
          aiEnabled = (await api.aiConfig()).enabled;
        } catch {
          /* treat as unavailable */
        }
        if (aiEnabled) {
          appAlert(
            "No one is free right now",
            "Would you like to talk to our AI companion in the meantime?",
            [
              { text: "Not now", style: "cancel" },
              {
                text: "Talk to AI",
                onPress: () => {
                  onClose();
                  router.push("/(app)/ai-session");
                },
              },
            ],
          );
        } else {
          appAlert(
            "No one is free right now",
            "Please try again in a little while.",
          );
        }
      } else {
        appAlert(
          "Could not start",
          e instanceof Error ? e.message : "Try again",
        );
      }
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <View style={styles.overlay}>
      <View style={styles.sheet}>
        <ScrollView
          contentContainerStyle={styles.sheetContent}
          showsVerticalScrollIndicator={false}
        >
          <Txt variant="heading">{t("intake.who")}</Txt>
          <View style={styles.chips}>
            {GENDER_PREFS.map((g) => (
              <Chip
                key={g.value}
                label={t(g.labelKey)}
                selected={genderPref === g.value}
                onPress={() => setGenderPref(g.value)}
              />
            ))}
          </View>

          <Txt variant="heading" style={styles.sheetSection}>
            {t("intake.mind")}
          </Txt>
          <View style={styles.chips}>
            {TOPICS.map((topic) => (
              <Chip
                key={topic}
                label={topic}
                selected={topics.includes(topic)}
                onPress={() => toggleTopic(topic)}
              />
            ))}
          </View>

          <Txt variant="heading" style={styles.sheetSection}>
            {t("intake.note")}
          </Txt>
          <TextField
            label=""
            value={note}
            onChangeText={setNote}
            placeholder={t("intake.notePlaceholder")}
            maxLength={280}
            multiline
          />
        </ScrollView>

        <View style={styles.sheetActions}>
          <Button
            label={t("intake.find")}
            onPress={start}
            loading={submitting}
          />
          <Button
            label={t("common.cancel")}
            onPress={onClose}
            variant="ghost"
          />
        </View>
      </View>
    </View>
  );
}

function Chip({
  label,
  selected,
  onPress,
}: {
  label: string;
  selected: boolean;
  onPress: () => void;
}) {
  return (
    <Pressable
      onPress={onPress}
      style={[styles.chip, selected && styles.chipOn]}
    >
      <Txt style={[styles.chipText, selected && styles.chipTextOn]}>
        {label}
      </Txt>
    </Pressable>
  );
}

function ListenerPane() {
  const account = useAuth((s) => s.account);
  if (!account?.is_listener) return <ListenerSetup />;
  return <ListenerAvailable />;
}

// Max liveness video size accepted client-side (server caps at 12MB too).
const MAX_VIDEO_BYTES = 10 * 1024 * 1024;

function ListenerSetup() {
  const refreshAccount = useAuth((s) => s.refreshAccount);
  const [bio, setBio] = useState("");
  const [social, setSocial] = useState("");
  const [video, setVideo] = useState<{
    uri: string;
    mime: "video/mp4" | "video/quicktime";
  } | null>(null);
  const [busy, setBusy] = useState(false);

  // Record a short, low-res liveness video (proves a real, present person, a
  // downloaded photo can't pass this). Capped in length + size so storage and
  // upload stay small.
  const recordVideo = async () => {
    try {
      const perm = await ImagePicker.requestCameraPermissionsAsync();
      if (!perm.granted) {
        appAlert(
          "Camera needed",
          "Allow camera access to record your verification video.",
        );
        return;
      }
      const result = await ImagePicker.launchCameraAsync({
        mediaTypes: ["videos"],
        videoMaxDuration: 6,
        cameraType: ImagePicker.CameraType.front,
        quality: 0.5,
      });
      if (result.canceled || !result.assets[0]) return;
      const uri = result.assets[0].uri;
      const info = await FileSystem.getInfoAsync(uri);
      if (
        info.exists &&
        typeof info.size === "number" &&
        info.size > MAX_VIDEO_BYTES
      ) {
        appAlert(
          "Video too large",
          "Please record a shorter clip (a few seconds).",
        );
        return;
      }
      setVideo({
        uri,
        mime: uri.toLowerCase().endsWith(".mov")
          ? "video/quicktime"
          : "video/mp4",
      });
    } catch (e) {
      appAlert(
        "Could not record",
        e instanceof Error ? e.message : "Try again",
      );
    }
  };

  const apply = async () => {
    if (social.trim().length < 3 || !video) {
      appAlert(
        "Almost there",
        "Add your social profile and record the short verification video.",
      );
      return;
    }
    setBusy(true);
    try {
      await api.becomeListener(bio.trim());
      const { status } = await api.submitLiveness(
        video.uri,
        video.mime,
        social.trim(),
      );
      await refreshAccount();
      if (status !== "verified") {
        appAlert(
          "Submitted for review",
          "Thanks! Our team verifies listeners to keep people safe. You'll be able to go online once you're approved.",
        );
      }
    } catch (e) {
      appAlert(
        "Could not submit",
        e instanceof ApiRequestError ? e.message : "Try again",
      );
    } finally {
      setBusy(false);
    }
  };

  return (
    <ScrollView
      contentContainerStyle={styles.body}
      showsVerticalScrollIndicator={false}
    >
      <Txt variant="title">Become a listener</Txt>
      <Txt variant="muted" style={styles.lead}>
        Listeners are verified so the space stays genuine and safe. Add a short
        bio, your social profile, and a quick selfie video. You stay anonymous
        to seekers, verification is private.
      </Txt>
      <TextField
        label="Short bio"
        value={bio}
        onChangeText={setBio}
        placeholder="I'm here to listen, no judgment."
        maxLength={160}
      />
      <TextField
        label="Social profile (Instagram / LinkedIn link or @handle)"
        value={social}
        onChangeText={setSocial}
        placeholder="@yourhandle or profile link"
        autoCapitalize="none"
      />
      <Button
        label={
          video
            ? "Video recorded, re-record"
            : "Record a 5-second verification video"
        }
        variant={video ? "ghost" : "secondary"}
        onPress={recordVideo}
      />
      <Button
        label="Apply to listen"
        onPress={apply}
        loading={busy}
        disabled={social.trim().length < 3 || !video}
        style={styles.actions}
      />
    </ScrollView>
  );
}

function ListenerAvailable() {
  const router = useRouter();
  const account = useAuth((s) => s.account);
  const [online, setOnline] = useState(false);
  const [busy, setBusy] = useState(false);
  const [offer, setOffer] = useState<SessionOfferedEvent | null>(null);

  const handleEvent = useCallback((data: unknown) => {
    // A seeker is being offered to us; surface the accept/pass card with context.
    if (isSessionOffered(data)) {
      setOffer(data);
    }
  }, []);

  useEffect(() => {
    if (!online || !account) return;
    let cancelled = false;
    const channel = `user:${account.id}`;
    (async () => {
      try {
        await realtime.connect();
        if (!cancelled) realtime.subscribe(channel, handleEvent);
      } catch {
        /* connection retried by centrifuge */
      }
    })();
    return () => {
      cancelled = true;
      realtime.unsubscribe(channel);
    };
  }, [online, account, handleEvent]);

  // Poll fallback: realtime is the fast path, but a seeker can request in the
  // brief window before our subscription establishes (user channels don't replay),
  // so also poll for a pending offer while online.
  useEffect(() => {
    if (!online) return;
    let stop = false;
    const tick = async () => {
      if (stop) return;
      try {
        const o = await api.pendingOffer();
        if (o && o.request_id) {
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
        }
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
  }, [online]);

  // Presence heartbeat: while online + foregrounded, ping every 15s so the server
  // knows we're alive. Backgrounding stops the beats -> the server drops us within
  // the presence TTL (so seekers never match a dead listener). If presence lapsed
  // (e.g. long background), go back offline so the user re-announces.
  useEffect(() => {
    if (!online) return;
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
  }, [online]);

  const toggle = async (value: boolean) => {
    setBusy(true);
    try {
      await api.setAvailability(value);
      setOnline(value);
    } catch (e) {
      // Verification gate: show a friendly, status-specific title instead of the
      // generic "Could not update" so a listener awaiting review isn't confused.
      if (e instanceof ApiRequestError && e.code === "verification_pending") {
        appAlert("Verification under review", e.message);
      } else if (
        e instanceof ApiRequestError &&
        (e.code === "verification_required" || e.code === "verification_rejected")
      ) {
        appAlert("Verify to go online", e.message);
      } else {
        appAlert("Could not update", e instanceof Error ? e.message : "Try again");
      }
    } finally {
      setBusy(false);
    }
  };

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
        appAlert("Just missed it", "That request was taken or expired.");
      } else {
        appAlert(
          "Could not accept",
          e instanceof Error ? e.message : "Try again",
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

  return (
    <>
      <View style={styles.body}>
        <Txt variant="title">
          {online ? "You are available" : "You are offline"}
        </Txt>
        <Txt variant="muted" style={styles.lead}>
          {online
            ? "Stay nearby - we'll send you someone who needs to talk."
            : "Go online when you have a calm moment to listen."}
        </Txt>

        <View style={[styles.toggleRow, online && styles.toggleRowOn]}>
          <Txt variant="body">{online ? "Online" : "Offline"}</Txt>
          <Switch
            testID="online-toggle"
            value={online}
            onValueChange={toggle}
            disabled={busy}
            trackColor={{ true: colors.primary, false: colors.border }}
            thumbColor={colors.text}
          />
        </View>
      </View>

      <View style={styles.footerLinks}>
        <Pressable onPress={() => router.push("/(app)/earnings")}>
          <Txt variant="muted">Earnings</Txt>
        </Pressable>
        <Pressable onPress={() => router.push("/(app)/preferences")}>
          <Txt variant="muted">Preferences</Txt>
        </Pressable>
      </View>

      {offer && <OfferCard offer={offer} onAccept={accept} onPass={pass} />}
    </>
  );
}

// OfferCard shows an incoming match with enough context for the listener to
// accept knowing who they're about to support and why.
function OfferCard({
  offer,
  onAccept,
  onPass,
}: {
  offer: SessionOfferedEvent;
  onAccept: () => void;
  onPass: () => void;
}) {
  const topics = offer.topics?.length
    ? offer.topics.join(", ")
    : "something on their mind";
  return (
    <View style={styles.overlay}>
      <View style={styles.sheet}>
        <Txt variant="heading">Someone would like to talk</Txt>
        <Txt variant="muted" style={styles.offerLine}>
          {offer.seekerAlias} wants a {offer.mode === "call" ? "call" : "chat"}{" "}
          about {topics}.
        </Txt>
        {!!offer.intent && (
          <View style={styles.offerNote}>
            <Txt style={styles.offerNoteText}>&ldquo;{offer.intent}&rdquo;</Txt>
          </View>
        )}
        <View style={styles.sheetActions}>
          <Button label="Accept" onPress={onAccept} />
          <Button label="Pass" variant="ghost" onPress={onPass} />
        </View>
      </View>
    </View>
  );
}

const styles = StyleSheet.create({
  header: {
    flexDirection: "row",
    justifyContent: "space-between",
    alignItems: "center",
    paddingVertical: spacing.md,
  },
  headerLeft: { flexDirection: "row", alignItems: "center", gap: spacing.sm },
  bigTitle: {
    fontSize: font.display,
    lineHeight: 42,
    fontWeight: "800",
    color: colors.text,
  },
  modeSwitch: { paddingBottom: spacing.sm },
  body: { flex: 1, justifyContent: "center", gap: spacing.md },
  lead: { lineHeight: 22 },
  actions: { gap: spacing.md, marginTop: spacing.lg },
  // Home hero card (matches the redesign frame): cozy illustration on top, the
  // greeting + primary "Quick chat" CTA inside a white rounded card.
  heroCard: {
    backgroundColor: colors.surface,
    borderRadius: radius.xl,
    borderWidth: 1,
    borderColor: colors.borderSoft,
    overflow: "hidden",
    ...elevation.md,
  },
  heroImg: { width: "100%", height: 150, resizeMode: "cover" },
  heroBody: { padding: spacing.lg, gap: spacing.sm },
  heroTitle: {
    fontSize: 24,
    lineHeight: 30,
    fontWeight: "800",
    color: colors.text,
    fontFamily: "PlusJakartaSans_800ExtraBold",
  },
  heroLead: { lineHeight: 21, marginBottom: spacing.xs },
  actionRow: { flexDirection: "row", gap: spacing.md, marginTop: spacing.md },
  rowBtn: { flex: 1 },
  toggleRow: {
    flexDirection: "row",
    justifyContent: "space-between",
    alignItems: "center",
    padding: spacing.md,
    borderRadius: radius.md,
    backgroundColor: colors.surface,
    borderWidth: 1,
    borderColor: colors.border,
    marginTop: spacing.lg,
  },
  toggleRowOn: { borderColor: colors.primary },
  footerLinks: {
    flexDirection: "row",
    justifyContent: "space-around",
    paddingVertical: spacing.md,
    gap: spacing.sm,
  },
  navItem: {
    flex: 1,
    alignItems: "center",
    gap: spacing.xs,
    paddingVertical: spacing.md,
    backgroundColor: colors.surface,
    borderRadius: radius.lg,
    borderWidth: 1,
    borderColor: colors.borderSoft,
  },
  navLabel: { fontSize: font.small },
  overlay: {
    position: "absolute",
    top: 0,
    left: 0,
    right: 0,
    bottom: 0,
    backgroundColor: "rgba(0,0,0,0.6)",
    justifyContent: "flex-end",
  },
  sheet: {
    backgroundColor: colors.surface,
    borderTopLeftRadius: radius.lg,
    borderTopRightRadius: radius.lg,
    borderWidth: 1,
    borderColor: colors.border,
    padding: spacing.lg,
    maxHeight: "88%",
    gap: spacing.sm,
  },
  sheetContent: { gap: spacing.sm, paddingBottom: spacing.md },
  sheetSection: { marginTop: spacing.md },
  sheetActions: { gap: spacing.sm, marginTop: spacing.md },
  chips: { flexDirection: "row", flexWrap: "wrap", gap: spacing.sm },
  chip: {
    paddingVertical: spacing.sm,
    paddingHorizontal: spacing.md,
    borderRadius: radius.pill,
    borderWidth: 1,
    borderColor: colors.border,
    backgroundColor: colors.bg,
  },
  chipOn: { borderColor: colors.primary, backgroundColor: colors.primaryDark },
  chipText: { color: colors.textMuted, fontSize: font.body },
  chipTextOn: { color: colors.text, fontWeight: "700" },
  offerLine: { lineHeight: 22 },
  offerNote: {
    padding: spacing.md,
    borderRadius: radius.md,
    backgroundColor: colors.bg,
    borderWidth: 1,
    borderColor: colors.border,
  },
  offerNoteText: { color: colors.text, fontStyle: "italic" },
});
