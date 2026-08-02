import { useLocalSearchParams, useRouter } from "expo-router";
import { useCallback, useEffect, useRef, useState } from "react";
import {
  BackHandler,
  FlatList,
  Keyboard,
  Linking,
  Pressable,
  StyleSheet,
  TextInput,
  View,
} from "react-native";
// The keyboard-controller KeyboardAvoidingView tracks the keyboard natively and
// pushes the composer up reliably on BOTH iOS and Android (the RN one relied on
// Android adjustResize and was flaky). Requires <KeyboardProvider> at the app
// root, which is already mounted in src/app/_layout.tsx.
import { KeyboardAvoidingView } from "react-native-keyboard-controller";
import { LinearGradient } from "expo-linear-gradient";
import { appAlert } from "@/components/AppAlert";
import * as Haptics from "expo-haptics";
import { Screen } from "@/components/Screen";
import { Txt } from "@/components/Text";
import { Icon } from "@/components/Icon";
import { Avatar } from "@/components/Avatar";
import { Stars } from "@/components/Stars";
import { ReportSheet } from "@/components/ReportSheet";
import { AudioWaveform } from "@/components/AudioWaveform";
import { api, ApiRequestError } from "@/lib/api";
import { useT } from "@/lib/i18n";
import { callManager } from "@/lib/call";
import { ensureMicPermission, getMicPermission, requestMicPermission } from "@/lib/mic";
import { realtime } from "@/lib/realtime";
import {
  isCallStarted,
  isCallEnded,
  isCallDeclined,
  isCallGrant,
  isPresence,
  isSafetyNotice,
  isSessionTerminated,
  isSessionGhosted,
  type ChatMessage,
  type PresenceEvent,
  type SessionMode,
} from "@/lib/types";
import { useAuth } from "@/store/auth";
import { font, fonts, radius, spacing } from "@/theme";
import {
  useTheme,
  useThemedStyles,
  type ThemedTokens,
} from "@/theme/ThemeProvider";

type CallState = "idle" | "connecting" | "connected" | "reconnecting" | "ended";
type EndedReason = { reported: boolean } | null;

function uid(): string {
  return `${Date.now()}-${Math.random().toString(36).slice(2, 8)}`;
}

function fmtClock(sec: number): string {
  const m = Math.floor(sec / 60);
  const s = sec % 60;
  return `${m}:${s.toString().padStart(2, "0")}`;
}

type TFn = (key: string, vars?: Record<string, string | number>) => string;

// A short relative "last seen" for the chat header (e.g. "5m ago"). Null when we
// have no timestamp to show.
function relativeLastSeen(iso: string | undefined, t: TFn): string | null {
  if (!iso) return null;
  const then = new Date(iso).getTime();
  if (Number.isNaN(then)) return null;
  const secs = Math.max(0, Math.floor((Date.now() - then) / 1000));
  if (secs < 60) return t("session.lastSeenJustNow");
  const mins = Math.floor(secs / 60);
  if (mins < 60) return t("session.lastSeenMin", { n: mins });
  const hours = Math.floor(mins / 60);
  if (hours < 24) return t("session.lastSeenHour", { n: hours });
  return t("session.lastSeenDay", { n: Math.floor(hours / 24) });
}

// Header presence line: a label + whether to show the green online dot.
function describePresence(
  p: PresenceEvent | null,
  t: TFn,
): { label: string; online: boolean } | null {
  if (!p) return null;
  if (p.state === "online") return { label: t("session.presenceOnline"), online: true };
  if (p.state === "busy") return { label: t("session.presenceBusy"), online: true };
  const when = relativeLastSeen(p.lastSeen, t);
  return {
    label: when ? t("session.lastSeen", { when }) : t("session.presenceOffline"),
    online: false,
  };
}

export default function SessionScreen() {
  const router = useRouter();
  const { t } = useT();
  const styles = useThemedStyles(makeStyles);
  const { colors, gradients } = useTheme();
  const params = useLocalSearchParams<{
    id: string;
    mode: SessionMode;
    peer: string;
  }>();
  const sessionId = params.id;
  // Mode can change mid-session: a chat can be escalated to a call by the
  // LISTENER, so it's state (seeded from the route) rather than a constant.
  const [mode, setMode] = useState<SessionMode>(
    (params.mode as SessionMode) ?? "chat",
  );
  const peer = params.peer ?? t("common.anonymous");
  const myId = useAuth((s) => s.account?.id);

  const [messages, setMessages] = useState<ChatMessage[]>([]);
  // History load status, so a load FAILURE (retry affordance) is never mistaken
  // for a genuinely empty thread (the friendly greeting).
  const [histLoading, setHistLoading] = useState(true);
  const [histError, setHistError] = useState(false);
  // Peer presence, published on the session channel. Drives the header status
  // line (Online / Last seen ... / Offline). Null until the first event.
  const [peerPresence, setPeerPresence] = useState<PresenceEvent | null>(null);
  const [draft, setDraft] = useState("");
  const [callState, setCallState] = useState<CallState>(
    mode === "call" ? "connecting" : "idle",
  );
  const [callSeconds, setCallSeconds] = useState(0);
  const [muted, setMuted] = useState(false);
  const [peerOnCall, setPeerOnCall] = useState(false);
  const [ended, setEnded] = useState<EndedReason>(null);
  const [reporting, setReporting] = useState(false);
  const [banner, setBanner] = useState<string | null>(null);
  const [feedbackOpen, setFeedbackOpen] = useState(false);
  // The seeker never joins a call automatically: when the listener starts one we
  // show an invite card and only connect once they tap Join.
  const [incomingCall, setIncomingCall] = useState(false);
  // Role decides the whole call affordance: only a LISTENER may start a call or
  // grant the seeker standing permission to call. Seeded false, set once the
  // session detail resolves. A ref backs the realtime callback (which captures a
  // stale closure) so the call.started handler routes correctly.
  const [amListener, setAmListener] = useState(false);
  const amListenerRef = useRef(false);
  // Standing "let the seeker call me anytime" grant. Shared truth for both sides:
  // the listener toggles it (persisted via api.grantCall) and the seeker reads it
  // to show / hide their Call button. Seeded from the session detail and kept in
  // sync by live call.grant events.
  const [allowSeekerCall, setAllowSeekerCall] = useState(false);
  const seenIds = useRef<Set<string>>(new Set());
  // Set true right before an intentional call teardown (endCall/leave) so the
  // room's onDisconnected callback knows this was a deliberate hang-up (fall back
  // into the chat thread) rather than an unexpected drop that must settle the
  // call server-side.
  const endingCallRef = useRef(false);
  // Chat thread ref: used to keep the newest message in view when a message
  // arrives (onContentSizeChange) and when the keyboard opens (the list shrinks).
  const listRef = useRef<FlatList<ChatMessage>>(null);

  // scrollToEnd is a safe no-op on an empty list, so no length guard is needed.
  const scrollToEnd = useCallback((animated = true) => {
    listRef.current?.scrollToEnd({ animated });
  }, []);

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

  // Mic couldn't start (permission denied): prompt IN-APP to fix it rather than
  // dead-ending in Settings. "Allow microphone" asks for the permission and, on
  // grant, retries enabling the mic live. Only when the OS won't ask again (a
  // permanent denial) do we fall back to the Settings deep link. The user can
  // always "continue and just listen".
  const promptMicRetry = useCallback(async () => {
    const perm = await getMicPermission();
    const permanentlyDenied = !perm.granted && !perm.canAskAgain;
    appAlert(t("session.micOffTitle"), t("session.micOffBody"), [
      { text: t("session.micJustListen"), style: "cancel" },
      {
        text: permanentlyDenied
          ? t("session.micOpenSettings")
          : t("session.micAllow"),
        onPress: () => {
          void (async () => {
            if (permanentlyDenied) {
              // Last resort only: the OS will no longer show the in-app prompt.
              await Linking.openSettings().catch(() => {});
              return;
            }
            const res = await requestMicPermission();
            if (!res.granted) return;
            const ok = await callManager.retryMic();
            if (ok) setMuted(false);
          })();
        },
      },
    ]);
  }, [t]);

  // Resolve which side of the session we're on (seeker vs listener) so call
  // controls can be gated. Best-effort: a failure just leaves us as the seeker
  // (no call button), which is the safe default.
  useEffect(() => {
    if (!sessionId || !myId) return;
    let cancelled = false;
    (async () => {
      try {
        const { session } = await api.getSession(sessionId);
        if (cancelled) return;
        const listener = session.listener_id === myId;
        amListenerRef.current = listener;
        setAmListener(listener);
        // Hydrate the standing call grant from the detail when the server exposes
        // it, so the toggle / seeker Call button reflects reality on load rather
        // than waiting for a live call.grant event.
        if (typeof session.call_grant === "boolean") {
          setAllowSeekerCall(session.call_grant);
        }
      } catch {
        /* default: treat as seeker (no call button) */
      }
    })();
    return () => {
      cancelled = true;
    };
  }, [sessionId, myId]);

  // Load the thread's history. Tracks loading + error so the empty state can
  // tell "load failed" (offer a retry) apart from "no messages yet" (greeting).
  const loadHistory = useCallback(async () => {
    if (!sessionId) return;
    setHistLoading(true);
    setHistError(false);
    try {
      const hist = await api.history(sessionId);
      hist.messages.forEach(addMessage);
    } catch {
      setHistError(true);
    } finally {
      setHistLoading(false);
    }
  }, [sessionId, addMessage]);

  // Chat: history + live subscription on the session channel (messages +
  // session.terminated), plus the user channel for private safety notices.
  useEffect(() => {
    if (!sessionId) return;
    const sessionChannel = `session:${sessionId}`;
    const userChannel = myId ? `user:${myId}` : null;
    let cancelled = false;
    let disposeSession: (() => void) | null = null;
    let disposeUser: (() => void) | null = null;
    (async () => {
      try {
        await loadHistory();
        await realtime.connect();
        if (cancelled) return;
        disposeSession = realtime.subscribe(sessionChannel, (data) => {
          if (isSessionTerminated(data)) {
            onTerminated(data.reportedId === myId);
            return;
          }
          if (isPresence(data)) {
            // The session channel is shared, so our OWN presence (published when
            // we send / go online) echoes back. Ignore it: only the peer's
            // presence drives the header status line.
            if (data.accountId && data.accountId === myId) return;
            setPeerPresence(data);
            return;
          }
          if (isCallStarted(data)) {
            // The listener started a voice call. The listener (initiator) is
            // already switching locally; the seeker gets an invite card and only
            // joins when they choose to.
            if (amListenerRef.current) {
              setMode("call");
            } else {
              setIncomingCall(true);
            }
            return;
          }
          if (isCallEnded(data)) {
            // The call ended but the conversation lives on: both parties drop back
            // into the persistent chat thread (no "call ended" dead-end / reconnect).
            void callManager.stop();
            setIncomingCall(false);
            setCallState("idle");
            setMode("chat");
            return;
          }
          if (isCallDeclined(data)) {
            // The seeker chose "stay on chat": drop the call for BOTH parties
            // (this is what pulls the LISTENER out of the call screen) and return
            // to the thread. The server also posts a "wants to chat" system line.
            void callManager.stop();
            setIncomingCall(false);
            setCallState("idle");
            setMode("chat");
            return;
          }
          if (isCallGrant(data)) {
            // The listener flipped the standing call grant: reveal (granted:true)
            // or hide (granted:false) the seeker's Call button. Both sides track
            // this so the listener's toggle also reflects the server truth.
            setAllowSeekerCall(data.granted);
            return;
          }
          addMessage(data as ChatMessage);
        });
        if (userChannel) {
          disposeUser = realtime.subscribe(userChannel, (data) => {
            if (isSessionGhosted(data)) {
              if (data.sessionId === sessionId) {
                appAlert(
                  t("session.noResponse"),
                  t("session.noResponseBody"),
                  [
                    {
                      text: t("common.ok"),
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
        /* history errors are surfaced by loadHistory; realtime retries itself */
      }
    })();
    return () => {
      cancelled = true;
      disposeSession?.();
      disposeUser?.();
    };
  }, [sessionId, myId, addMessage, onTerminated, router, loadHistory]);

  // Call: join the LiveKit room (relay-only) for call sessions.
  useEffect(() => {
    if (mode !== "call" || !sessionId) return;
    let active = true;
    (async () => {
      try {
        const token = await api.callToken(sessionId);
        if (!active) return;
        await callManager.start(
          token,
          {
          onConnected: () => setCallState("connected"),
          onReconnecting: () => setCallState("reconnecting"),
          onReconnected: () => setCallState("connected"),
          onDisconnected: () => {
            // The call ended: return to the persistent chat thread (never a dead
            // end). An intentional hang-up already settled the call server-side;
            // an unexpected drop settles it here so the thread isn't left stuck in
            // "call" mode.
            if (endingCallRef.current) {
              endingCallRef.current = false;
            } else {
              void api.endCall(sessionId).catch(() => {});
            }
            setCallState("idle");
            setMode("chat");
          },
          onRemoteJoined: () => setPeerOnCall(true),
          onRemoteLeft: () => setPeerOnCall(false),
          // Mic couldn't start (denied / no hardware): stay on the call so the
          // user can still hear the other person; flag mute and offer an in-app
          // fix (allow + retry) instead of a Settings dead-end.
          onMicFailed: () => {
            setMuted(true);
            void promptMicRetry();
          },
        },
          sessionId,
        );
      } catch (e) {
        if (!active) return;
        // No balance for the listener-escalated call: send the seeker to the
        // top-up screen (same as the initial call request) instead of dumping
        // them on a dead "call ended" surface with no way to pay.
        if (e instanceof ApiRequestError && e.code === "insufficient_balance") {
          setMode("chat");
          setCallState("idle");
          router.push({
            pathname: "/(app)/insufficient-balance",
            params: {
              context: "call",
              required_paise: String(e.requiredPaise ?? ""),
              balance_paise: String(e.balancePaise ?? 0),
              return_to: "home",
            },
          });
          return;
        }
        setCallState("ended");
        appAlert(
          t("session.callFailed"),
          e instanceof Error ? e.message : t("common.retry"),
        );
      }
    })();
    return () => {
      active = false;
      void callManager.stop();
    };
  }, [mode, sessionId]);

  // A running call timer: ticks only while connected, freezes on end so the
  // call-ended screen can show the final duration.
  useEffect(() => {
    if (callState !== "connected") return;
    const id = setInterval(() => setCallSeconds((s) => s + 1), 1000);
    return () => clearInterval(id);
  }, [callState]);

  // Bring the latest message back into view when the keyboard opens: the
  // KeyboardAvoidingView shrinks the thread's height, so without this the bottom
  // messages slide up under the input instead of staying visible.
  useEffect(() => {
    const sub = Keyboard.addListener("keyboardDidShow", () => scrollToEnd());
    return () => sub.remove();
  }, [scrollToEnd]);

  // An incoming call invite is a bottom-anchored overlay that sits OUTSIDE the
  // composer's KeyboardAvoidingView, so if the seeker is mid-typing (keyboard up)
  // when the listener starts a call, the keyboard would hide the card. Dismiss the
  // keyboard the moment an invite arrives so the Join / Stay card is fully visible.
  useEffect(() => {
    if (incomingCall) Keyboard.dismiss();
  }, [incomingCall]);

  const send = async () => {
    const body = draft.trim();
    if (!body || !sessionId) return;
    setDraft("");
    try {
      const msg = await api.sendMessage(sessionId, body, uid());
      addMessage(msg);
    } catch (e) {
      // The thread is closed to new messages (ended/terminated, or the pair
      // shares a permanent never-match bar after a report): give a clear reason
      // rather than the generic "message not sent". Restore the draft so the
      // text isn't lost.
      if (e instanceof ApiRequestError && e.code === "session_closed") {
        setDraft(body);
        appAlert(t("session.closedTitle"), t("session.closedBody"));
        return;
      }
      appAlert(
        t("session.msgNotSent"),
        e instanceof Error ? e.message : t("common.retry"),
      );
    }
  };

  // Listener-only: escalate the chat to a voice call.
  const startCall = async () => {
    // Ask for the mic up front so the call opens ready to talk. If it's denied
    // we still start (they can hear + retry the mic in-call), just muted.
    const mic = await ensureMicPermission();
    if (!mic.granted) setMuted(true);
    setCallState("connecting");
    try {
      // Mark the session a call on the server FIRST, then flip local mode so the
      // call effect's call-token request sees mode=call (avoids a "not a call"
      // race). The seeker gets the call.started event and is invited to join.
      await api.startCall(sessionId);
      setMode("call");
    } catch (e) {
      setCallState("idle");
      // Already on another call with someone else: show the same friendly
      // "not available" note instead of the generic start failure.
      if (e instanceof ApiRequestError && e.code === "listener_on_call") {
        appAlert(
          t("session.listenerBusyTitle"),
          t("session.listenerBusyBody", { peer }),
        );
        return;
      }
      appAlert(
        t("session.callStartFail"),
        e instanceof Error ? e.message : t("common.retry"),
      );
    }
  };

  // Listener-only: flip the standing "call me anytime" grant. Update optimistically
  // then persist; on failure revert so the toggle never lies about server state.
  // The server broadcasts call.grant so the seeker's Call button appears / hides.
  const toggleGrant = async () => {
    const next = !allowSeekerCall;
    setAllowSeekerCall(next);
    try {
      await api.grantCall(sessionId, next);
    } catch {
      setAllowSeekerCall(!next);
    }
  };

  // Seeker-only: start a voice call once the listener has granted standing
  // permission. Same escrow path the listener uses (ensureMic -> api.startCall ->
  // mode=call). A 402 (no balance) routes to the top-up screen, matching the
  // listener-escalated call flow, instead of dead-ending.
  const startSeekerCall = async () => {
    const mic = await ensureMicPermission();
    if (!mic.granted) setMuted(true);
    setCallState("connecting");
    try {
      await api.startCall(sessionId);
      setMode("call");
    } catch (e) {
      setCallState("idle");
      if (e instanceof ApiRequestError && e.code === "insufficient_balance") {
        router.push({
          pathname: "/(app)/insufficient-balance",
          params: {
            context: "call",
            required_paise: String(e.requiredPaise ?? ""),
            balance_paise: String(e.balancePaise ?? 0),
            return_to: "home",
          },
        });
        return;
      }
      // The listener is already on another call: this isn't a balance or a
      // generic failure, so show a friendly "try again later" note and keep the
      // seeker in the chat rather than routing them anywhere.
      if (e instanceof ApiRequestError && e.code === "listener_on_call") {
        appAlert(
          t("session.listenerBusyTitle"),
          t("session.listenerBusyBody", { peer }),
        );
        return;
      }
      appAlert(
        t("session.callStartFail"),
        e instanceof Error ? e.message : t("common.retry"),
      );
    }
  };

  // Seeker accepts the listener's call invite: connect via the existing call
  // effect (flip mode) and dismiss the invite. Ask for the mic up front; a
  // denial still lets them join (muted) and retry in-call.
  const joinCall = async () => {
    const mic = await ensureMicPermission();
    if (!mic.granted) setMuted(true);
    setIncomingCall(false);
    setCallState("connecting");
    setMode("call");
  };

  // Seeker declines the call invite ("stay on chat"): dismiss the card locally
  // AND tell the server, which pulls the LISTENER out of the call screen (via the
  // call.declined event) and posts a "wants to chat" system line to the thread.
  const declineIncomingCall = () => {
    setIncomingCall(false);
    void api.declineCall(sessionId).catch(() => {});
  };

  const toggleMute = async () => {
    Haptics.selectionAsync().catch(() => {});
    const next = !muted;
    setMuted(next);
    try {
      await callManager.setMuted(next);
    } catch {
      // Enabling the mic failed (permission denied): keep the UI muted and offer
      // the in-app allow + retry prompt, rather than showing "unmuted" over a
      // dead mic.
      setMuted(true);
      if (!next) void promptMicRetry();
    }
  };

  // End the voice call ONLY: the conversation thread stays alive. Drop the room,
  // settle this call on the server, and fall back into the chat thread (no "call
  // ended" dead-end) so either party can text and start another call later.
  const endCall = async () => {
    endingCallRef.current = true;
    try {
      await callManager.stop();
      await api.endCall(sessionId);
    } catch {
      /* best-effort */
    }
    setCallState("idle");
    setMode("chat");
  };

  const leave = useCallback(async () => {
    endingCallRef.current = true;
    try {
      // Leave the room and settle any in-progress call, but DON'T end the thread:
      // it persists so the seeker can return and text anytime. endCall is a no-op
      // server-side when not on a call.
      await callManager.stop();
      await api.endCall(sessionId);
    } catch {
      /* best-effort */
    }
    // Tell the server we left: it posts a "left the chat" system line to the peer
    // and marks us offline in their header. Best-effort, never blocks leaving.
    void api.leaveChat(sessionId).catch(() => {});
    router.replace("/(app)/home");
  }, [sessionId, router]);

  // Confirm before leaving the chat: exiting is easy to hit by accident (back
  // gesture / hardware back), and the thread is a real conversation. Only Exit
  // runs the teardown + navigation. Exiting does NOT end the thread: it stays so
  // they can return and message anytime.
  const confirmLeave = useCallback(() => {
    appAlert(t("session.exitTitle"), t("session.exitBody"), [
      { text: t("session.exitStay"), style: "cancel" },
      { text: t("session.exitConfirm"), onPress: () => void leave() },
    ]);
  }, [t, leave]);

  // Android hardware back must run the same graceful teardown as the on-screen
  // back/End controls: stop the call (kills the mic) and end the session so the
  // other person is not stranded in a "peer left" state, then prompt for
  // feedback. If an end/feedback overlay is already showing, back returns home.
  useEffect(() => {
    const sub = BackHandler.addEventListener("hardwareBackPress", () => {
      if (ended || feedbackOpen) {
        router.replace("/(app)/home");
        return true;
      }
      confirmLeave();
      return true;
    });
    return () => sub.remove();
  }, [ended, feedbackOpen, confirmLeave, router]);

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

  // Seed a warm system greeting at the top of an otherwise-loaded thread, so a
  // fresh conversation opens with a safe-space welcome rather than a bare "say
  // hello" hint. Client-side only (never persisted). Suppressed while loading or
  // after a load error, where a retry is shown instead so a failure is never
  // mistaken for an empty thread.
  const showGreeting = !histLoading && !histError;
  const greeting: ChatMessage = {
    id: "__system_greeting__",
    session_id: sessionId,
    sender_id: "system",
    sender_alias: "",
    body: t("session.greeting"),
    sent_at: "",
    kind: "system",
  };
  const thread = showGreeting ? [greeting, ...messages] : messages;

  // --- Voice-call surface (frames 5 + 6) --------------------------------------
  if (mode === "call") {
    return (
      <Screen padded={false}>
        {callState === "ended" ? (
          <CallEndedSurface
            seconds={callSeconds}
            onDone={() => setFeedbackOpen(true)}
          />
        ) : (
          <LinearGradient
            colors={gradients.call}
            start={{ x: 0, y: 0 }}
            end={{ x: 1, y: 1 }}
            style={styles.callSurface}
          >
            <View style={styles.callTop}>
              <View style={styles.connectedPill}>
                <View style={styles.pillDot} />
                <Txt style={styles.pillText}>
                  {callState === "connected"
                    ? peerOnCall
                      ? t("session.onCall")
                      : t("session.connected")
                    : callState === "reconnecting"
                      ? t("session.reconnecting")
                      : t("session.connecting")}
                </Txt>
              </View>
            </View>

            <View style={styles.callCenter}>
              <View style={styles.callAvatarRing}>
                <Avatar name={peer} size={104} />
              </View>
              <Txt style={styles.callPeer}>{peer}</Txt>
              <Txt style={styles.callTimer}>{fmtClock(callSeconds)}</Txt>
              {callState === "connected" && (
                <View style={styles.callWave}>
                  <AudioWaveform active={!muted && peerOnCall} />
                </View>
              )}
            </View>

            <View style={styles.callControls}>
              <Pressable
                style={[styles.roundBtn, muted && styles.roundBtnOn]}
                onPress={toggleMute}
                disabled={callState !== "connected"}
                accessibilityLabel={muted ? t("session.unmute") : t("session.mute")}
              >
                <Icon
                  name={muted ? "mic-off" : "mic"}
                  size={24}
                  color={muted ? colors.primary : "#FFFFFF"}
                />
              </Pressable>
              <Pressable
                style={styles.endCallBtn}
                onPress={endCall}
                accessibilityLabel={t("common.end")}
              >
                <Icon name="call" size={26} color="#FFFFFF" />
              </Pressable>
            </View>
          </LinearGradient>
        )}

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

  // --- Chat surface (frames 3, 4 + listener frame 8) --------------------------
  return (
    <Screen padded={false}>
      <View style={styles.header}>
        <Pressable
          onPress={confirmLeave}
          hitSlop={10}
          accessibilityLabel={t("common.back")}
        >
          <Icon name="chevron-back" size={26} color={colors.text} />
        </Pressable>
        <Avatar name={peer} size={40} />
        <View style={styles.headerText}>
          <View style={styles.nameRow}>
            <Txt variant="heading" style={styles.headerName} numberOfLines={1}>
              {peer}
            </Txt>
            {!amListener && (
              <Icon name="checkmark-circle" size={16} color={colors.primary} />
            )}
          </View>
          {(() => {
            const pres = describePresence(peerPresence, t);
            if (pres) {
              return (
                <View style={styles.presenceRow}>
                  <View
                    style={[
                      styles.presenceDot,
                      pres.online ? styles.presenceDotOn : styles.presenceDotOff,
                    ]}
                  />
                  <Txt
                    variant="muted"
                    style={styles.headerStatus}
                    numberOfLines={1}
                  >
                    {pres.label}
                  </Txt>
                </View>
              );
            }
            return (
              <Txt variant="muted" style={styles.headerStatus} numberOfLines={1}>
                {amListener ? t("common.anonymous") : t("profile.verified")}
              </Txt>
            );
          })()}
        </View>
        <Pressable
          style={styles.shieldBtn}
          onPress={() => setReporting(true)}
          hitSlop={10}
          accessibilityLabel={t("session.report")}
          testID="report-button"
        >
          <Icon name="shield-outline" size={20} color={colors.text} />
        </Pressable>
      </View>

      {banner && (
        <Pressable style={styles.banner} onPress={() => setBanner(null)}>
          <Txt style={styles.bannerText}>{banner}</Txt>
          <Txt style={styles.bannerDismiss}>{t("session.tapDismiss")}</Txt>
        </Pressable>
      )}

      <KeyboardAvoidingView style={styles.flex} behavior="padding">
        <FlatList
          ref={listRef}
          data={thread}
          keyExtractor={(m) => m.id}
          contentContainerStyle={styles.messages}
          // Fires as the thread grows (a sent or received message) and on first
          // layout: keeps the newest bubble pinned to the bottom.
          onContentSizeChange={() => scrollToEnd()}
          renderItem={({ item }) => {
            // System note: a centered chip (the client-seeded greeting, or a
            // server "wants to chat" line) instead of a left/right bubble.
            if (item.kind === "system") {
              return (
                <View style={styles.sysChipRow}>
                  <View style={styles.sysChip}>
                    <Txt style={styles.sysChipText}>{item.body}</Txt>
                  </View>
                </View>
              );
            }
            // A peer leaving the thread rides the call-event path but reads as a
            // plain "Left the chat" note, not a call chip (no phone icon).
            if (item.kind === "call_event" && item.event === "left") {
              return (
                <View style={styles.sysChipRow}>
                  <View style={styles.sysChip}>
                    <Txt style={styles.sysChipText}>{t("session.chipLeft")}</Txt>
                  </View>
                </View>
              );
            }
            // System call event: a centered chip (e.g. "Call ended · 3:24")
            // instead of a left/right bubble.
            if (item.kind === "call_event") {
              const label =
                item.event === "call_ended"
                  ? t("session.callChipEnded")
                  : item.event === "call_declined"
                    ? t("session.callChipDeclined")
                    : t("session.callChipStarted");
              const dur = item.duration_sec ?? 0;
              const showDur = item.event === "call_ended" && dur > 0;
              return (
                <View style={styles.callChipRow}>
                  <View style={styles.callChip}>
                    <Icon name="call" size={13} color={colors.textMuted} />
                    <Txt style={styles.callChipText}>
                      {showDur ? `${label} · ${fmtClock(dur)}` : label}
                    </Txt>
                  </View>
                </View>
              );
            }
            const mine = item.sender_id === myId;
            return (
              <View style={[styles.bubble, mine ? styles.mine : styles.theirs]}>
                <Txt style={styles.bubbleText}>{item.body}</Txt>
              </View>
            );
          }}
          ListEmptyComponent={
            // A load FAILURE offers a retry (so it isn't mistaken for an empty
            // thread); while loading we show nothing. A successfully-loaded empty
            // thread is never empty here, it carries the seeded greeting.
            histError ? (
              <Pressable
                onPress={() => void loadHistory()}
                style={styles.empty}
                accessibilityRole="button"
              >
                <Txt variant="muted" style={styles.emptyRetry}>
                  {t("session.loadFailed")}
                </Txt>
              </Pressable>
            ) : null
          }
        />

        {amListener ? (
          // Listener controls (frame 8): grant standing call permission + start a
          // voice call now.
          <View style={styles.listenerControls}>
            <Pressable style={styles.grantRow} onPress={toggleGrant}>
              {/* Persisted via api.grantCall; broadcasts call.grant to the seeker. */}
              <Txt style={styles.grantLabel}>
                {t("session.grantCall", { peer })}
              </Txt>
              <View
                style={[styles.toggle, allowSeekerCall && styles.toggleOn]}
              >
                <View
                  style={[styles.knob, allowSeekerCall && styles.knobOn]}
                />
              </View>
            </Pressable>
            {!ended && (
              <Pressable
                style={[
                  styles.startCallBtn,
                  callState !== "idle" && styles.startCallBtnBusy,
                ]}
                onPress={startCall}
                disabled={callState !== "idle"}
              >
                <Icon name="call" size={18} color={colors.onPrimary} />
                <Txt style={styles.startCallLabel}>{t("session.call")}</Txt>
              </Pressable>
            )}
          </View>
        ) : allowSeekerCall && !ended ? (
          // Seeker with a standing call grant: they can start a voice call now.
          <View style={styles.listenerControls}>
            <Pressable
              style={[
                styles.startCallBtn,
                callState !== "idle" && styles.startCallBtnBusy,
              ]}
              onPress={startSeekerCall}
              disabled={callState !== "idle"}
            >
              <Icon name="call" size={18} color={colors.onPrimary} />
              <Txt style={styles.startCallLabel}>
                {t("session.callPeer", { peer })}
              </Txt>
            </Pressable>
          </View>
        ) : (
          // Seeker note (frame 3): only the listener can start a call.
          <Txt variant="muted" style={styles.seekerNote}>
            {t("session.seekerNote", { peer })}
          </Txt>
        )}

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
          <Pressable
            style={styles.sendBtn}
            onPress={send}
            accessibilityLabel={t("common.send")}
          >
            <Icon name="send" size={20} color={colors.onPrimary} />
          </Pressable>
        </View>
      </KeyboardAvoidingView>

      {/* Overlays render LAST so they sit on top of the chat input (z-order). */}
      {incomingCall && (
        <IncomingCallCard
          peer={peer}
          onJoin={joinCall}
          onStay={declineIncomingCall}
        />
      )}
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

// IncomingCallCard (frame 4, seeker view): the listener started a voice call.
// The seeker can Join (connects via the existing call flow) or Stay on chat.
function IncomingCallCard({
  peer,
  onJoin,
  onStay,
}: {
  peer: string;
  onJoin: () => void;
  onStay: () => void;
}) {
  const { t } = useT();
  const { colors } = useTheme();
  const styles = useThemedStyles(makeStyles);
  return (
    <View style={styles.inviteWrap}>
      <View style={styles.inviteCard}>
        <View style={styles.inviteIcon}>
          <Icon name="call" size={24} color={colors.primary} />
        </View>
        <Txt variant="heading" style={styles.inviteTitle}>
          {t("session.inviteTitle", { peer })}
        </Txt>
        <Txt variant="muted" style={styles.inviteBody}>
          {t("session.inviteBody")}
        </Txt>
        <View style={styles.inviteRow}>
          <Pressable style={styles.invitePrimary} onPress={onJoin}>
            <Txt style={styles.invitePrimaryLabel}>{t("session.joinCall")}</Txt>
          </Pressable>
          <Pressable style={styles.inviteGhost} onPress={onStay}>
            <Txt style={styles.inviteGhostLabel}>{t("session.stayChat")}</Txt>
          </Pressable>
        </View>
      </View>
    </View>
  );
}

// CallEndedSurface (frame 6): a gentle close after a voice call, with the final
// duration and a Done button (which opens the feedback prompt).
function CallEndedSurface({
  seconds,
  onDone,
}: {
  seconds: number;
  onDone: () => void;
}) {
  const { t } = useT();
  const { colors } = useTheme();
  const styles = useThemedStyles(makeStyles);
  const minutes = Math.max(1, Math.round(seconds / 60));
  return (
    <View style={styles.endedCall}>
      <View style={styles.endedCallInner}>
        <View style={styles.endedAvatar}>
          <Icon name="leaf-outline" size={30} color={colors.primary} />
        </View>
        <Txt variant="heading" style={styles.endedCallTitle}>
          {t("session.callEnded")}
        </Txt>
        <Txt variant="muted" style={styles.endedCallBody}>
          {t("session.callEndedBody", {
            count: minutes,
            unit: minutes === 1 ? t("session.minute") : t("session.minutes"),
          })}
        </Txt>
      </View>
      <Pressable style={styles.overlayBtn} onPress={onDone}>
        <Txt style={styles.overlayBtnLabel}>{t("session.backHome")}</Txt>
      </Pressable>
    </View>
  );
}

// FeedbackOverlay (frame 7): a 5-star post-session rating. An optional thank-you
// note + "talk again" signal feed the listener's rating and the reconnection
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
  const { colors } = useTheme();
  const styles = useThemedStyles(makeStyles);
  const [stars, setStars] = useState(0);
  const [note, setNote] = useState("");
  const [reconnect, setReconnect] = useState(false);

  const submit = () => {
    if (!stars) return;
    // Map the 5-star rating onto the existing feedback contract (unchanged):
    // sentiment = 'down' for 1-2 stars, 'up' for 3-5. would_reconnect comes from
    // the "talk again" chip. The free-text note has no API field yet, so it is
    // collected but not sent (kept local).
    const sentiment: "up" | "down" = stars <= 2 ? "down" : "up";
    onSubmit(sentiment, reconnect);
  };

  return (
    // The note field lives inside a centered overlay card. behavior="padding"
    // shrinks the space below so the card (stars + note + submit) re-centers ABOVE
    // the keyboard instead of the keyboard covering the submit button and stars.
    <KeyboardAvoidingView style={styles.overlay} behavior="padding">
      <View style={styles.overlayCard}>
        <View style={styles.fbLeaf}>
          <Icon name="leaf-outline" size={26} color={colors.primary} />
        </View>
        <Txt variant="heading" style={styles.overlayTitle}>
          {t("session.howFeel")}
        </Txt>
        <View style={styles.starsRow}>
          <Stars value={stars} onChange={setStars} size={34} />
        </View>
        <Txt variant="muted" style={styles.overlayBody}>
          {t("session.feedbackLead")}
        </Txt>
        <TextInput
          style={styles.noteInput}
          value={note}
          onChangeText={setNote}
          placeholder={t("session.notePlaceholder")}
          placeholderTextColor={colors.textMuted}
          selectionColor={colors.primary}
          multiline
        />
        <Pressable
          style={[styles.reconnectChip, reconnect && styles.reconnectChipOn]}
          onPress={() => setReconnect((v) => !v)}
        >
          <Icon
            name={reconnect ? "checkmark" : "add"}
            size={16}
            color={reconnect ? colors.primary : colors.textMuted}
          />
          <Txt
            style={[
              styles.reconnectLabel,
              reconnect && styles.reconnectLabelOn,
            ]}
          >
            {t("session.talkAgain", { name: peer })}
          </Txt>
        </Pressable>
        <Pressable
          style={[styles.overlayBtn, !stars && styles.overlayBtnDisabled]}
          disabled={!stars}
          onPress={submit}
        >
          <Txt style={styles.overlayBtnLabel}>{t("common.submit")}</Txt>
        </Pressable>
        <Pressable onPress={onSkip}>
          <Txt variant="muted" style={styles.fbSkip}>
            {t("common.skip")}
          </Txt>
        </Pressable>
      </View>
    </KeyboardAvoidingView>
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
  const styles = useThemedStyles(makeStyles);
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

const makeStyles = (t: ThemedTokens) =>
  StyleSheet.create({
    flex: { flex: 1 },
    header: {
      flexDirection: "row",
      alignItems: "center",
      gap: spacing.sm,
      paddingHorizontal: spacing.lg,
      paddingTop: spacing.md,
      paddingBottom: spacing.md,
      borderBottomWidth: 1,
      borderBottomColor: t.colors.borderSoft,
    },
    headerText: { flex: 1, minWidth: 0 },
    nameRow: { flexDirection: "row", alignItems: "center", gap: spacing.xs },
    headerName: { fontSize: font.body + 2 },
    headerStatus: { fontSize: font.small, marginTop: 1 },
    shieldBtn: {
      width: 38,
      height: 38,
      borderRadius: radius.md,
      backgroundColor: t.colors.surfaceRaised,
      borderWidth: 1,
      borderColor: t.colors.border,
      alignItems: "center",
      justifyContent: "center",
    },
    // --- chat thread ---
    messages: { padding: spacing.lg, gap: spacing.sm, flexGrow: 1 },
    empty: {
      textAlign: "center",
      marginTop: spacing.xxl,
      paddingHorizontal: spacing.lg,
    },
    bubble: {
      maxWidth: "80%",
      paddingVertical: spacing.sm + 2,
      paddingHorizontal: spacing.md,
      borderRadius: radius.lg,
    },
    mine: {
      alignSelf: "flex-end",
      backgroundColor: t.colors.primarySoft,
      borderBottomRightRadius: radius.sm,
    },
    theirs: {
      alignSelf: "flex-start",
      backgroundColor: t.colors.surfaceRaised,
      borderWidth: 1,
      borderColor: t.colors.border,
      borderBottomLeftRadius: radius.sm,
    },
    bubbleText: { color: t.colors.text, fontSize: font.body },
    // --- system call-event chip (WhatsApp-style, centered) ---
    callChipRow: { alignItems: "center", paddingVertical: spacing.xs },
    callChip: {
      flexDirection: "row",
      alignItems: "center",
      gap: spacing.xs,
      paddingVertical: spacing.xs,
      paddingHorizontal: spacing.md,
      borderRadius: radius.pill,
      backgroundColor: t.colors.surfaceRaised,
      borderWidth: 1,
      borderColor: t.colors.borderSoft,
    },
    callChipText: {
      color: t.colors.textMuted,
      fontSize: font.small,
      fontFamily: fonts.bodySemi,
    },
    // --- system note chip (greeting / "wants to chat"): centered, wraps text ---
    sysChipRow: {
      alignItems: "center",
      paddingVertical: spacing.sm,
      paddingHorizontal: spacing.md,
    },
    sysChip: {
      maxWidth: "92%",
      paddingVertical: spacing.sm,
      paddingHorizontal: spacing.md,
      borderRadius: radius.lg,
      backgroundColor: t.colors.surfaceRaised,
      borderWidth: 1,
      borderColor: t.colors.borderSoft,
    },
    sysChipText: {
      color: t.colors.textMuted,
      fontSize: font.small,
      textAlign: "center",
      lineHeight: 19,
    },
    emptyRetry: {
      textAlign: "center",
      marginTop: spacing.xxl,
      paddingHorizontal: spacing.lg,
    },
    // --- header presence line ---
    presenceRow: {
      flexDirection: "row",
      alignItems: "center",
      gap: spacing.xs,
      marginTop: 1,
    },
    presenceDot: { width: 7, height: 7, borderRadius: 4 },
    presenceDotOn: { backgroundColor: t.colors.primary },
    presenceDotOff: { backgroundColor: t.colors.textMuted },
    seekerNote: {
      textAlign: "center",
      fontSize: font.small,
      paddingHorizontal: spacing.lg,
      paddingBottom: spacing.sm,
    },
    // --- listener controls (frame 8) ---
    listenerControls: {
      paddingHorizontal: spacing.lg,
      paddingBottom: spacing.sm,
      gap: spacing.sm,
    },
    grantRow: {
      flexDirection: "row",
      alignItems: "center",
      justifyContent: "space-between",
      backgroundColor: t.colors.primarySoft,
      borderRadius: radius.md,
      paddingVertical: spacing.sm + 2,
      paddingHorizontal: spacing.md,
    },
    grantLabel: {
      flex: 1,
      color: t.colors.primaryDark,
      fontFamily: fonts.bodySemi,
      fontSize: font.small,
    },
    toggle: {
      width: 44,
      height: 26,
      borderRadius: radius.pill,
      backgroundColor: t.colors.surfaceRaised,
      borderWidth: 1,
      borderColor: t.colors.border,
      justifyContent: "center",
      paddingHorizontal: 3,
    },
    toggleOn: { backgroundColor: t.colors.primary, borderColor: t.colors.primary },
    knob: {
      width: 18,
      height: 18,
      borderRadius: 9,
      backgroundColor: t.colors.textMuted,
      alignSelf: "flex-start",
    },
    knobOn: { backgroundColor: "#FFFFFF", alignSelf: "flex-end" },
    startCallBtn: {
      flexDirection: "row",
      alignItems: "center",
      justifyContent: "center",
      gap: spacing.sm,
      height: 50,
      borderRadius: radius.md,
      backgroundColor: t.colors.primary,
      ...t.elevation.sm,
    },
    // Dimmed + untappable while a call is connecting so a double-tap can't fire
    // two StartCalls (which would hold the fee twice server-side).
    startCallBtnBusy: { opacity: 0.5 },
    startCallLabel: {
      color: t.colors.onPrimary,
      fontFamily: fonts.displaySemi,
      fontSize: font.body,
    },
    // --- composer ---
    inputRow: {
      flexDirection: "row",
      alignItems: "flex-end",
      gap: spacing.sm,
      paddingHorizontal: spacing.lg,
      paddingTop: spacing.sm,
      paddingBottom: spacing.md,
      borderTopWidth: 1,
      borderTopColor: t.colors.borderSoft,
    },
    input: {
      flex: 1,
      maxHeight: 120,
      minHeight: 48,
      borderRadius: radius.lg,
      backgroundColor: t.colors.surfaceRaised,
      borderWidth: 1,
      borderColor: t.colors.border,
      paddingHorizontal: spacing.md,
      paddingTop: spacing.sm,
      color: t.colors.text,
      fontSize: font.body,
      fontFamily: fonts.body,
    },
    sendBtn: {
      width: 48,
      height: 48,
      borderRadius: radius.pill,
      backgroundColor: t.colors.primary,
      alignItems: "center",
      justifyContent: "center",
      ...t.elevation.sm,
    },
    // --- safety banner ---
    banner: {
      marginHorizontal: spacing.lg,
      marginTop: spacing.sm,
      padding: spacing.md,
      borderRadius: radius.md,
      backgroundColor: t.colors.surface,
      borderWidth: 1,
      borderColor: t.colors.primary,
    },
    bannerText: { color: t.colors.text },
    bannerDismiss: {
      color: t.colors.textMuted,
      fontSize: font.small,
      marginTop: spacing.xs,
    },
    // --- incoming call invite (frame 4) ---
    inviteWrap: {
      position: "absolute",
      left: 0,
      right: 0,
      bottom: 0,
      padding: spacing.lg,
    },
    inviteCard: {
      backgroundColor: t.colors.surfaceRaised,
      borderRadius: radius.xl,
      padding: spacing.xl,
      alignItems: "center",
      gap: spacing.sm,
      borderWidth: 1,
      borderColor: t.colors.border,
      ...t.elevation.lg,
    },
    inviteIcon: {
      width: 52,
      height: 52,
      borderRadius: radius.pill,
      backgroundColor: t.colors.primarySoft,
      alignItems: "center",
      justifyContent: "center",
      marginBottom: spacing.xs,
    },
    inviteTitle: { textAlign: "center" },
    inviteBody: { textAlign: "center", lineHeight: 20 },
    inviteRow: {
      flexDirection: "row",
      gap: spacing.sm,
      marginTop: spacing.sm,
      alignSelf: "stretch",
    },
    invitePrimary: {
      flex: 1,
      height: 50,
      borderRadius: radius.md,
      backgroundColor: t.colors.primary,
      alignItems: "center",
      justifyContent: "center",
    },
    invitePrimaryLabel: {
      color: t.colors.onPrimary,
      fontFamily: fonts.displaySemi,
      fontSize: font.body,
    },
    inviteGhost: {
      flex: 1,
      height: 50,
      borderRadius: radius.md,
      backgroundColor: t.colors.surface,
      borderWidth: 1,
      borderColor: t.colors.border,
      alignItems: "center",
      justifyContent: "center",
    },
    inviteGhostLabel: {
      color: t.colors.text,
      fontFamily: fonts.bodySemi,
      fontSize: font.body,
    },
    // --- voice call surface (frame 5) ---
    callSurface: {
      flex: 1,
      alignItems: "center",
      justifyContent: "space-between",
      paddingVertical: spacing.xxl,
      paddingHorizontal: spacing.lg,
    },
    callTop: { alignItems: "center" },
    connectedPill: {
      flexDirection: "row",
      alignItems: "center",
      gap: spacing.xs,
      paddingVertical: spacing.xs,
      paddingHorizontal: spacing.md,
      borderRadius: radius.pill,
      backgroundColor: "rgba(255,255,255,0.18)",
    },
    pillDot: {
      width: 8,
      height: 8,
      borderRadius: 4,
      backgroundColor: "#FFFFFF",
    },
    pillText: {
      color: "#FFFFFF",
      fontFamily: fonts.bodySemi,
      fontSize: font.small,
    },
    callCenter: { alignItems: "center", gap: spacing.sm },
    callAvatarRing: {
      padding: 6,
      borderRadius: radius.pill,
      backgroundColor: "rgba(255,255,255,0.22)",
    },
    callPeer: {
      color: "#FFFFFF",
      fontFamily: fonts.serifSemi,
      fontSize: font.title,
      marginTop: spacing.sm,
    },
    callTimer: {
      color: "rgba(255,255,255,0.85)",
      fontFamily: fonts.bodyMedium,
      fontSize: font.body,
    },
    callWave: { marginTop: spacing.md },
    callControls: {
      flexDirection: "row",
      alignItems: "center",
      gap: spacing.xl,
    },
    roundBtn: {
      width: 60,
      height: 60,
      borderRadius: 30,
      backgroundColor: "rgba(255,255,255,0.18)",
      alignItems: "center",
      justifyContent: "center",
    },
    roundBtnOn: { backgroundColor: "#FFFFFF" },
    endCallBtn: {
      width: 68,
      height: 68,
      borderRadius: 34,
      backgroundColor: t.colors.danger,
      alignItems: "center",
      justifyContent: "center",
      transform: [{ rotate: "135deg" }],
    },
    // --- call ended (frame 6) ---
    endedCall: {
      flex: 1,
      alignItems: "center",
      justifyContent: "center",
      padding: spacing.xl,
      gap: spacing.xl,
    },
    endedCallInner: { alignItems: "center", gap: spacing.sm },
    endedAvatar: {
      width: 72,
      height: 72,
      borderRadius: 36,
      backgroundColor: t.colors.surfaceRaised,
      alignItems: "center",
      justifyContent: "center",
      marginBottom: spacing.sm,
      ...t.elevation.md,
    },
    endedCallTitle: { textAlign: "center" },
    endedCallBody: {
      textAlign: "center",
      lineHeight: 22,
      maxWidth: 280,
    },
    // --- overlays (feedback + safety end) ---
    overlay: {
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
    overlayCard: {
      backgroundColor: t.colors.surfaceRaised,
      borderRadius: radius.xl,
      padding: spacing.xl,
      gap: spacing.md,
      width: "100%",
      maxWidth: 420,
      borderWidth: 1,
      borderColor: t.colors.border,
      alignItems: "center",
      ...t.elevation.lg,
    },
    overlayTitle: { textAlign: "center" },
    overlayBody: { lineHeight: 22, textAlign: "center" },
    overlayBtn: {
      marginTop: spacing.sm,
      height: 52,
      borderRadius: radius.md,
      backgroundColor: t.colors.primary,
      alignItems: "center",
      justifyContent: "center",
      alignSelf: "stretch",
      ...t.elevation.sm,
    },
    overlayBtnLabel: {
      color: t.colors.onPrimary,
      fontFamily: fonts.displaySemi,
      fontSize: font.body,
    },
    overlayBtnDisabled: { opacity: 0.5 },
    // --- feedback (frame 7) ---
    fbLeaf: {
      width: 52,
      height: 52,
      borderRadius: radius.pill,
      backgroundColor: t.colors.primarySoft,
      alignItems: "center",
      justifyContent: "center",
    },
    starsRow: { marginVertical: spacing.xs },
    noteInput: {
      alignSelf: "stretch",
      minHeight: 48,
      maxHeight: 120,
      borderRadius: radius.md,
      backgroundColor: t.colors.surface,
      borderWidth: 1,
      borderColor: t.colors.border,
      paddingHorizontal: spacing.md,
      paddingTop: spacing.sm,
      color: t.colors.text,
      fontSize: font.body,
      fontFamily: fonts.body,
    },
    reconnectChip: {
      flexDirection: "row",
      alignItems: "center",
      gap: spacing.xs,
      paddingVertical: spacing.sm,
      paddingHorizontal: spacing.md,
      borderRadius: radius.pill,
      borderWidth: 1,
      borderColor: t.colors.border,
      backgroundColor: t.colors.surface,
    },
    reconnectChipOn: {
      borderColor: t.colors.primary,
      backgroundColor: t.colors.primarySoft,
    },
    reconnectLabel: {
      color: t.colors.textMuted,
      fontFamily: fonts.bodySemi,
      fontSize: font.small,
    },
    reconnectLabelOn: { color: t.colors.primaryDark },
    fbSkip: { textAlign: "center", marginTop: spacing.xs },
  });
