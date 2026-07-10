import { useLocalSearchParams, useRouter } from "expo-router";
import { useCallback, useEffect, useRef, useState } from "react";
import {
  FlatList,
  KeyboardAvoidingView,
  Platform,
  Pressable,
  StyleSheet,
  TextInput,
  View,
} from "react-native";
import { appAlert } from "@/components/AppAlert";
import { BlurView } from "expo-blur";
import * as Haptics from "expo-haptics";
import { Screen } from "@/components/Screen";
import { Txt } from "@/components/Text";
import { Icon } from "@/components/Icon";
import { QuickExit } from "@/components/QuickExit";
import { ReportSheet } from "@/components/ReportSheet";
import { AudioWaveform } from "@/components/AudioWaveform";
import { api } from "@/lib/api";
import { useT } from "@/lib/i18n";
import { callManager } from "@/lib/call";
import { realtime } from "@/lib/realtime";
import {
  isCallStarted,
  isSafetyNotice,
  isSessionTerminated,
  isSessionGhosted,
  type ChatMessage,
  type SessionMode,
} from "@/lib/types";
import { useAuth } from "@/store/auth";
import { colors, font, radius, spacing } from "@/theme";

type CallState = "idle" | "connecting" | "connected" | "reconnecting" | "ended";
type EndedReason = { reported: boolean } | null;

function uid(): string {
  return `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
}

export default function SessionScreen() {
  const router = useRouter();
  const { t } = useT();
  const params = useLocalSearchParams<{
    id: string;
    mode: SessionMode;
    peer: string;
  }>();
  const sessionId = params.id;
  // Mode can change mid-session: a chat can be escalated to a call by either
  // party, so it's state (seeded from the route) rather than a constant.
  const [mode, setMode] = useState<SessionMode>(
    (params.mode as SessionMode) ?? "chat",
  );
  const peer = params.peer ?? t("common.anonymous");
  const myId = useAuth((s) => s.account?.id);

  const [messages, setMessages] = useState<ChatMessage[]>([]);
  const [draft, setDraft] = useState("");
  const [callState, setCallState] = useState<CallState>(
    mode === "call" ? "connecting" : "idle",
  );
  const [muted, setMuted] = useState(false);
  const [peerOnCall, setPeerOnCall] = useState(false);
  const [ended, setEnded] = useState<EndedReason>(null);
  const [reporting, setReporting] = useState(false);
  const [banner, setBanner] = useState<string | null>(null);
  const [feedbackOpen, setFeedbackOpen] = useState(false);
  const seenIds = useRef<Set<string>>(new Set());

  const addMessage = useCallback((m: ChatMessage) => {
    if (!m?.id || seenIds.current.has(m.id)) return;
    seenIds.current.add(m.id);
    setMessages((cur) => [...cur, m]);
  }, []);

  // The safety bot ended the conversation: stop the call and lock the screen
  // behind a clear, non-shaming message (sterner for the reported party).
  const onTerminated = useCallback((reported: boolean) => {
    void callManager.stop();
    setEnded({ reported });
  }, []);

  // Chat: history + live subscription on the session channel (messages +
  // session.terminated), plus the user channel for private safety notices.
  useEffect(() => {
    if (!sessionId) return;
    const sessionChannel = `session:${sessionId}`;
    const userChannel = myId ? `user:${myId}` : null;
    let cancelled = false;
    (async () => {
      try {
        const hist = await api.history(sessionId);
        if (!cancelled) hist.messages.forEach(addMessage);
        await realtime.connect();
        if (cancelled) return;
        realtime.subscribe(sessionChannel, (data) => {
          if (isSessionTerminated(data)) {
            onTerminated(data.reportedId === myId);
            return;
          }
          if (isCallStarted(data)) {
            // The other party started a voice call - switch into it.
            setMode("call");
            return;
          }
          addMessage(data as ChatMessage);
        });
        if (userChannel) {
          realtime.subscribe(userChannel, (data) => {
            if (isSessionGhosted(data)) {
              if (data.sessionId === sessionId) {
                appAlert(
                  t("session.noResponse"),
                  t("session.noResponseBody"),
                  [
                    {
                      text: "OK",
                      onPress: () => router.replace("/(app)/home"),
                    },
                  ],
                );
              }
              return;
            }
            if (!isSafetyNotice(data)) return;
            if (data.type === "safety.crisis") {
              router.push("/(app)/crisis");
            } else {
              setBanner(data.message);
            }
          });
        }
      } catch {
        /* surfaced via empty state */
      }
    })();
    return () => {
      cancelled = true;
      realtime.unsubscribe(sessionChannel);
      if (userChannel) realtime.unsubscribe(userChannel);
    };
  }, [sessionId, myId, addMessage, onTerminated, router]);

  // Call: join the LiveKit room (relay-only) for call sessions.
  useEffect(() => {
    if (mode !== "call" || !sessionId) return;
    let active = true;
    (async () => {
      try {
        const token = await api.callToken(sessionId);
        if (!active) return;
        await callManager.start(token, {
          onConnected: () => setCallState("connected"),
          onReconnecting: () => setCallState("reconnecting"),
          onReconnected: () => setCallState("connected"),
          onDisconnected: () => setCallState("ended"),
          onRemoteJoined: () => setPeerOnCall(true),
          onRemoteLeft: () => setPeerOnCall(false),
          // Mic couldn't start (denied / no hardware): stay on the call so the
          // user can still hear the other person; just flag mute.
          onMicFailed: () => setMuted(true),
        });
      } catch (e) {
        if (active) {
          setCallState("ended");
          appAlert(
            t("session.callFailed"),
            e instanceof Error ? e.message : t("common.retry"),
          );
        }
      }
    })();
    return () => {
      active = false;
      void callManager.stop();
    };
  }, [mode, sessionId]);

  const send = async () => {
    const body = draft.trim();
    if (!body || !sessionId) return;
    setDraft("");
    try {
      const msg = await api.sendMessage(sessionId, body, uid());
      addMessage(msg);
    } catch (e) {
      appAlert(
        t("session.msgNotSent"),
        e instanceof Error ? e.message : t("common.retry"),
      );
    }
  };

  const startCall = async () => {
    setCallState("connecting");
    try {
      // Mark the session a call on the server FIRST, then flip local mode so the
      // call effect's call-token request sees mode=call (avoids a "not a call"
      // race). The other party joins via the call.started event.
      await api.startCall(sessionId);
      setMode("call");
    } catch (e) {
      setCallState("idle");
      appAlert(
        t("session.callStartFail"),
        e instanceof Error ? e.message : t("common.retry"),
      );
    }
  };

  const toggleMute = async () => {
    const next = !muted;
    setMuted(next);
    await callManager.setMuted(next);
  };

  const leave = async () => {
    try {
      await callManager.stop();
      await api.endSession(sessionId);
    } catch {
      /* best-effort */
    }
    // Ask for a quick rating before returning home (feeds the matcher).
    setFeedbackOpen(true);
  };

  const submitFeedback = async (
    sentiment: "up" | "down",
    wouldReconnect: boolean,
  ) => {
    try {
      await api.submitFeedback(sessionId, {
        sentiment,
        would_reconnect: wouldReconnect,
      });
    } catch {
      /* best-effort - never block leaving on feedback */
    }
    router.replace("/(app)/home");
  };

  return (
    <Screen padded={false}>
      <QuickExit />
      <View style={styles.header}>
        <View>
          <Txt variant="muted">{t("session.talkingWith")}</Txt>
          <Txt variant="heading">{peer}</Txt>
        </View>
        <View style={styles.headerActions}>
          {mode === "chat" && !ended && (
            <Pressable style={styles.callBtn} onPress={startCall}>
              <Txt style={styles.callBtnLabel}>{t("session.call")}</Txt>
            </Pressable>
          )}
          <Pressable
            style={styles.menuBtn}
            onPress={() => setReporting(true)}
            hitSlop={10}
            accessibilityLabel={t("session.report")}
            testID="report-button"
          >
            <Icon name="ellipsis-vertical" size={22} />
          </Pressable>
          <Pressable style={styles.endBtn} onPress={leave}>
            <Txt style={styles.endLabel}>{t("common.end")}</Txt>
          </Pressable>
        </View>
      </View>

      {mode === "call" && (
        <CallBar
          state={callState}
          peerOnCall={peerOnCall}
          muted={muted}
          onToggleMute={toggleMute}
        />
      )}

      {banner && (
        <Pressable style={styles.banner} onPress={() => setBanner(null)}>
          <Txt style={styles.bannerText}>{banner}</Txt>
          <Txt style={styles.bannerDismiss}>{t("session.tapDismiss")}</Txt>
        </Pressable>
      )}

      <KeyboardAvoidingView
        style={styles.flex}
        behavior={Platform.OS === "ios" ? "padding" : undefined}
      >
        <FlatList
          data={messages}
          keyExtractor={(m) => m.id}
          contentContainerStyle={styles.messages}
          renderItem={({ item }) => {
            const mine = item.sender_id === myId;
            return (
              <View style={[styles.bubble, mine ? styles.mine : styles.theirs]}>
                <Txt style={styles.bubbleText}>{item.body}</Txt>
              </View>
            );
          }}
          ListEmptyComponent={
            <Txt variant="muted" style={styles.empty}>
              {t("session.sayHello")}
            </Txt>
          }
        />

        <View style={styles.inputRow}>
          <TextInput
            style={styles.input}
            value={draft}
            onChangeText={setDraft}
            placeholder={t("session.typeMessage")}
            placeholderTextColor={colors.textMuted}
            selectionColor={colors.primary}
            multiline
          />
          <Pressable style={styles.sendBtn} onPress={send}>
            <Txt style={styles.sendLabel}>{t("common.send")}</Txt>
          </Pressable>
        </View>
      </KeyboardAvoidingView>

      {/* Overlays render LAST so they sit on top of the chat input (z-order). */}
      {reporting && (
        <ReportSheet
          sessionId={sessionId}
          onClose={() => setReporting(false)}
        />
      )}
      {ended && (
        <EndedOverlay
          reported={ended.reported}
          onClose={() => router.replace("/(app)/home")}
        />
      )}
      {feedbackOpen && !ended && (
        <FeedbackOverlay
          peer={peer}
          onSubmit={submitFeedback}
          onSkip={() => router.replace("/(app)/home")}
        />
      )}
    </Screen>
  );
}

// FeedbackOverlay collects a quick post-session rating. A thumbs-up/down plus an
// optional "talk again" signal feeds the listener's rating and the reconnection
// graph; it never blocks the seeker from leaving.
function FeedbackOverlay({
  peer,
  onSubmit,
  onSkip,
}: {
  peer: string;
  onSubmit: (sentiment: "up" | "down", wouldReconnect: boolean) => void;
  onSkip: () => void;
}) {
  const { t } = useT();
  const [sentiment, setSentiment] = useState<"up" | "down" | null>(null);
  const [reconnect, setReconnect] = useState(false);
  return (
    <View style={styles.overlay}>
      <View style={styles.overlayCard}>
        <Txt variant="heading" style={styles.overlayTitle}>
          {t("session.howFeel")}
        </Txt>
        <Txt variant="muted" style={styles.overlayBody}>
          {t("session.feedbackLead")}
        </Txt>
        <View style={styles.fbRow}>
          <Pressable
            style={[styles.fbChoice, sentiment === "up" && styles.fbChoiceOn]}
            onPress={() => setSentiment("up")}
          >
            <Icon
              name="thumbs-up"
              size={18}
              color={sentiment === 'up' ? colors.primary : colors.textMuted}
            />
            <Txt style={styles.fbChoiceText}>{t("session.helped")}</Txt>
          </Pressable>
          <Pressable
            style={[styles.fbChoice, sentiment === "down" && styles.fbChoiceOn]}
            onPress={() => setSentiment("down")}
          >
            <Icon
              name="thumbs-down"
              size={18}
              color={sentiment === 'down' ? colors.primary : colors.textMuted}
            />
            <Txt style={styles.fbChoiceText}>{t("session.notReally")}</Txt>
          </Pressable>
        </View>
        <Pressable
          style={styles.fbReconnect}
          onPress={() => setReconnect((v) => !v)}
        >
          <View style={[styles.checkbox, reconnect && styles.checkboxOn]} />
          <Txt variant="body">{t("session.talkAgain", { name: peer })}</Txt>
        </Pressable>
        <Pressable
          style={[styles.overlayBtn, !sentiment && styles.overlayBtnDisabled]}
          disabled={!sentiment}
          onPress={() => sentiment && onSubmit(sentiment, reconnect)}
        >
          <Txt style={styles.overlayBtnLabel}>{t("common.submit")}</Txt>
        </Pressable>
        <Pressable onPress={onSkip}>
          <Txt variant="muted" style={styles.fbSkip}>
            {t("common.skip")}
          </Txt>
        </Pressable>
      </View>
    </View>
  );
}

// EndedOverlay locks the conversation after the safety bot disconnects it.
function EndedOverlay({
  reported,
  onClose,
}: {
  reported: boolean;
  onClose: () => void;
}) {
  const { t } = useT();
  return (
    <View style={styles.overlay}>
      <View style={styles.overlayCard}>
        <Txt variant="heading" style={styles.overlayTitle}>
          {reported ? t("session.wasEnded") : t("session.ended")}
        </Txt>
        <Txt variant="muted" style={styles.overlayBody}>
          {reported
            ? t("session.endedFlaggedBody")
            : t("session.endedSafetyBody")}
        </Txt>
        <Pressable style={styles.overlayBtn} onPress={onClose}>
          <Txt style={styles.overlayBtnLabel}>{t("session.backHome")}</Txt>
        </Pressable>
      </View>
    </View>
  );
}

function CallBar({
  state,
  peerOnCall,
  muted,
  onToggleMute,
}: {
  state: CallState;
  peerOnCall: boolean;
  muted: boolean;
  onToggleMute: () => void;
}) {
  const { t } = useT();
  const connected = state === "connected";
  const label = connected
    ? peerOnCall
      ? t("session.onCall")
      : t("session.connected")
    : state === "reconnecting"
      ? t("session.reconnecting")
      : state === "ended"
        ? t("session.callEnded")
        : t("session.connecting");
  const toggle = () => {
    Haptics.selectionAsync().catch(() => {});
    onToggleMute();
  };
  return (
    <BlurView intensity={28} tint="dark" style={styles.callBar}>
      <View style={[styles.dot, connected && styles.dotOn]} />
      <Txt variant="body" style={styles.callLabel}>
        {label}
      </Txt>
      {connected && <AudioWaveform active={!muted && peerOnCall} />}
      <Pressable
        style={[styles.muteBtn, muted && styles.muteBtnOn]}
        onPress={toggle}
        disabled={!connected}
      >
        <Txt style={[styles.muteLabel, muted && styles.muteLabelOn]}>
          {muted ? t("session.unmute") : t("session.mute")}
        </Txt>
      </Pressable>
    </BlurView>
  );
}

const styles = StyleSheet.create({
  flex: { flex: 1 },
  header: {
    flexDirection: "row",
    justifyContent: "space-between",
    alignItems: "flex-end",
    paddingHorizontal: spacing.lg,
    paddingTop: spacing.xl,
    paddingBottom: spacing.md,
  },
  headerActions: {
    flexDirection: "row",
    alignItems: "center",
    gap: spacing.sm,
  },
  callBtn: {
    backgroundColor: colors.primary,
    paddingVertical: spacing.sm,
    paddingHorizontal: spacing.md,
    borderRadius: radius.pill,
  },
  callBtnLabel: { color: colors.bg, fontWeight: "700" },
  // Ending a session is mundane, so keep it NEUTRAL. Red/danger is reserved for
  // the "Quick exit" safety control so that affordance visibly stands out.
  endBtn: {
    backgroundColor: colors.surfaceAlt,
    borderWidth: 1,
    borderColor: colors.border,
    paddingVertical: spacing.sm,
    paddingHorizontal: spacing.md,
    borderRadius: radius.pill,
  },
  endLabel: { color: colors.textMuted, fontWeight: "700" },
  menuBtn: {
    paddingHorizontal: spacing.sm,
    paddingVertical: spacing.xs,
    justifyContent: "center",
  },
  menuDots: {
    color: colors.textMuted,
    fontSize: font.heading,
    fontWeight: "700",
  },
  callBar: {
    flexDirection: "row",
    alignItems: "center",
    gap: spacing.sm,
    marginHorizontal: spacing.lg,
    paddingVertical: spacing.sm,
    paddingHorizontal: spacing.md,
    borderRadius: radius.lg,
    overflow: "hidden",
    backgroundColor: "rgba(38,49,79,0.45)",
    borderWidth: 1,
    borderColor: colors.borderSoft,
  },
  dot: {
    width: 9,
    height: 9,
    borderRadius: 5,
    backgroundColor: colors.textMuted,
  },
  dotOn: { backgroundColor: colors.success },
  callLabel: { flex: 1, fontWeight: "600" },
  muteBtn: {
    paddingVertical: spacing.xs,
    paddingHorizontal: spacing.md,
    borderRadius: radius.pill,
    borderWidth: 1,
    borderColor: colors.primary,
  },
  muteBtnOn: { backgroundColor: colors.primary, borderColor: colors.primary },
  muteLabel: { color: colors.primary, fontWeight: "700" },
  muteLabelOn: { color: colors.bg },
  messages: { padding: spacing.lg, gap: spacing.sm, flexGrow: 1 },
  empty: {
    textAlign: "center",
    marginTop: spacing.xxl,
    paddingHorizontal: spacing.lg,
  },
  bubble: {
    maxWidth: "80%",
    padding: spacing.md,
    borderRadius: radius.md,
  },
  mine: { alignSelf: "flex-end", backgroundColor: colors.primaryDark },
  theirs: { alignSelf: "flex-start", backgroundColor: colors.surface },
  bubbleText: { color: colors.text, fontSize: font.body },
  inputRow: {
    flexDirection: "row",
    alignItems: "flex-end",
    gap: spacing.sm,
    padding: spacing.md,
    borderTopWidth: 1,
    borderTopColor: colors.border,
  },
  input: {
    flex: 1,
    maxHeight: 120,
    minHeight: 48,
    borderRadius: radius.md,
    backgroundColor: colors.surface,
    borderWidth: 1,
    borderColor: colors.border,
    paddingHorizontal: spacing.md,
    paddingTop: spacing.sm,
    color: colors.text,
    fontSize: font.body,
  },
  sendBtn: {
    height: 48,
    paddingHorizontal: spacing.lg,
    borderRadius: radius.md,
    backgroundColor: colors.primary,
    alignItems: "center",
    justifyContent: "center",
  },
  sendLabel: { color: colors.bg, fontWeight: "700" },
  banner: {
    marginHorizontal: spacing.lg,
    marginTop: spacing.sm,
    padding: spacing.md,
    borderRadius: radius.md,
    backgroundColor: colors.surface,
    borderWidth: 1,
    borderColor: colors.primary,
  },
  bannerText: { color: colors.text },
  bannerDismiss: {
    color: colors.textMuted,
    fontSize: font.small,
    marginTop: spacing.xs,
  },
  overlay: {
    position: "absolute",
    top: 0,
    left: 0,
    right: 0,
    bottom: 0,
    backgroundColor: "rgba(0,0,0,0.85)",
    alignItems: "center",
    justifyContent: "center",
    padding: spacing.lg,
  },
  overlayCard: {
    backgroundColor: colors.surface,
    borderRadius: radius.lg,
    padding: spacing.xl,
    gap: spacing.md,
    width: "100%",
    maxWidth: 420,
    borderWidth: 1,
    borderColor: colors.border,
  },
  overlayTitle: { textAlign: "center" },
  overlayBody: { lineHeight: 22, textAlign: "center" },
  overlayBtn: {
    marginTop: spacing.sm,
    height: 48,
    borderRadius: radius.md,
    backgroundColor: colors.primary,
    alignItems: "center",
    justifyContent: "center",
  },
  overlayBtnLabel: { color: colors.bg, fontWeight: "700" },
  overlayBtnDisabled: { opacity: 0.5 },
  fbRow: { flexDirection: "row", gap: spacing.sm, marginTop: spacing.sm },
  fbChoice: {
    flex: 1,
    flexDirection: "row",
    gap: spacing.xs,
    padding: spacing.md,
    borderRadius: radius.md,
    borderWidth: 1,
    borderColor: colors.border,
    backgroundColor: colors.bg,
    alignItems: "center",
    justifyContent: "center",
  },
  fbChoiceOn: {
    borderColor: colors.primary,
    backgroundColor: colors.primaryDark,
  },
  fbChoiceText: { color: colors.text, fontWeight: "700" },
  fbReconnect: {
    flexDirection: "row",
    alignItems: "center",
    gap: spacing.sm,
    marginTop: spacing.md,
  },
  checkbox: {
    width: 20,
    height: 20,
    borderRadius: radius.sm,
    borderWidth: 1,
    borderColor: colors.border,
    backgroundColor: colors.bg,
  },
  checkboxOn: { backgroundColor: colors.primary, borderColor: colors.primary },
  fbSkip: { textAlign: "center", marginTop: spacing.md },
});
