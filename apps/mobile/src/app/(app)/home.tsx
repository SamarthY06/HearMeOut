import { useRouter } from "expo-router";
import { useCameraPermissions } from "expo-camera";
import * as FileSystem from "expo-file-system/legacy";
import { useEffect, useState } from "react";
import {
  BackHandler,
  Image,
  Modal,
  Platform,
  Pressable,
  ScrollView,
  StyleSheet,
  Switch,
  useWindowDimensions,
  View,
} from "react-native";
import { useSafeAreaInsets } from "react-native-safe-area-context";
// KeyboardAwareScrollView keeps a focused field in view on the listener setup
// form; it needs <KeyboardProvider> at the app root, already mounted in
// src/app/_layout.tsx.
import { appAlert } from "@/components/AppAlert";
import { Avatar } from "@/components/Avatar";
import { KeyboardAwareScrollView } from "@/components/KeyboardAwareScrollView";
import { LivenessCamera } from "@/components/LivenessCamera";
import { BottomTabs } from "@/components/BottomTabs";
import { Button } from "@/components/Button";
import { Screen } from "@/components/Screen";
import { SegmentedControl } from "@/components/SegmentedControl";
import { TextField } from "@/components/TextField";
import { Txt } from "@/components/Text";
import { api, ApiRequestError } from "@/lib/api";
import { ensureMicPermission } from "@/lib/mic";
import { TOPICS } from "@/lib/options";
import { realtime } from "@/lib/realtime";
import * as storage from "@/lib/storage";
import { useT, tTopic } from "@/lib/i18n";
import {
  isScheduleConnect,
  type GenderPref,
  type Role,
  type SessionMode,
} from "@/lib/types";
import { useAuth } from "@/store/auth";
import { useListenerPresence } from "@/store/listenerPresence";
import { useExitConfirm } from "@/lib/useExitConfirm";
import { font, fonts, radius, spacing } from "@/theme";
import { useTheme, useThemedStyles, type ThemedTokens } from "@/theme/ThemeProvider";

const HERO = require("../../../assets/art/cream/hero.png");

// Time-of-day greeting for the Home header (matches the mockup's "Good evening").
function greetingKey(): string {
  const h = new Date().getHours();
  if (h < 12) return "home.goodMorning";
  if (h < 17) return "home.goodAfternoon";
  return "home.goodEvening";
}

// Gender preference options for the seeker intake. "Anyone" is the default so
// matching stays unbiased; picking a specific option becomes a hard filter.
const GENDER_PREFS: { value: GenderPref; labelKey: string }[] = [
  { value: "any", labelKey: "intake.anyone" },
  { value: "female", labelKey: "intake.woman" },
  { value: "male", labelKey: "intake.man" },
  { value: "nonbinary", labelKey: "intake.nonbinary" },
];

// Persisted onboarding path choice (set in (onboard)/path.tsx). "listener" means
// the user chose "I want to be there for someone", so Home should open on the
// listener side instead of the seeker default.
const START_SIDE_KEY = "hmo.startSide";

// Approximate height of the pinned BottomTabs bar. The intake sheet sits in a
// full-screen absolute overlay (which ignores the tab bar's flex slot), so we
// pad its bottom by this much + the safe-area inset to lift the Find-a-listener
// button clear of the tab bar. This screen isn't in a Tabs navigator, so there
// is no useBottomTabBarHeight() to read; a constant is the correct fallback.
const TAB_BAR_HEIGHT = 64;

export default function HomeScreen() {
  const [mode, setMode] = useState<Role>("seeker");
  const { t } = useT();
  const styles = useThemedStyles(makeStyles);
  // Open on the side the user picked during onboarding. Read once on mount; after
  // that the SegmentedControl is fully user-driven (we don't fight their choice).
  useEffect(() => {
    let active = true;
    void storage.getItem(START_SIDE_KEY).then((side) => {
      if (active && side === "listener") setMode("listener");
    });
    return () => {
      active = false;
    };
  }, []);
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
      <BottomTabs active="home" />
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
  const { t } = useT();
  useEffect(() => {
    if (!account?.id) return;
    const channel = `user:${account.id}`;
    let active = true;
    let dispose: (() => void) | null = null;
    (async () => {
      await realtime.connect();
      if (!active) return;
      dispose = realtime.subscribe(channel, (data) => {
        if (!isScheduleConnect(data)) return;
        const iAmSeeker = data.seekerId === account.id;
        if (iAmSeeker) {
          appAlert(t("home.timeToTalk"), t("home.scheduledReady"), [
            { text: t("common.later"), style: "cancel" },
            {
              text: t("conn.reconnect"),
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
                  appAlert(t("home.notOnlineYet"), t("home.notOnlineYetBody"));
                }
              },
            },
          ]);
        } else {
          appAlert(
            t("home.scheduledSession"),
            t("home.scheduledSessionBody"),
          );
        }
      });
    })();
    return () => {
      active = false;
      dispose?.();
    };
  }, [account?.id, router]);
}

function Header() {
  const account = useAuth((s) => s.account);
  const avatar = useAuth((s) => s.avatar);
  const router = useRouter();
  const { t } = useT();
  const styles = useThemedStyles(makeStyles);
  return (
    <View style={styles.header}>
      <View>
        <Txt variant="muted">{t(greetingKey())}</Txt>
        <Txt variant="heading">{account?.alias ?? t("common.anonymous")}</Txt>
      </View>
      <Pressable hitSlop={8} onPress={() => router.push("/(app)/profile")}>
        <Avatar name={account?.alias ?? t("common.you")} size={44} avatar={avatar} />
      </Pressable>
    </View>
  );
}

function SeekerPane() {
  const router = useRouter();
  const { t } = useT();
  const styles = useThemedStyles(makeStyles);
  const account = useAuth((s) => s.account);
  // When set, the intake sheet is open for this mode.
  const [intakeMode, setIntakeMode] = useState<SessionMode | null>(null);

  // Seeker agreement is accepted on-demand: the FIRST time someone chooses to
  // seek (talk to a human or the AI companion) we send them to the seeker terms.
  // A user who only ever listens never has to accept it. (Backend enforces it too.)
  const seek = (run: () => void) => {
    if (!account?.seeker_agreement_accepted) {
      router.push("/(onboard)/agreement");
      return;
    }
    run();
  };

  return (
    <>
      <View style={styles.body}>
        <View style={styles.heroCard}>
          <Image source={HERO} style={styles.heroImg} />
          <View style={styles.heroBody}>
            <Txt style={styles.heroTitle}>{t("home.feeling")}</Txt>
            <Txt variant="muted" style={styles.heroLead}>
              {t("home.findKindListener")}
            </Txt>
            <Button label={t("home.talkNow")} onPress={() => seek(() => setIntakeMode("chat"))} />
          </View>
        </View>

        {/* The AI companion is a first-class path from Home, not only a no-match
            fallback: reachable directly, always available. */}
        <View style={styles.companionBlock}>
          <Button
            label={`✨  ${t("home.orCompanion")}`}
            variant="ghost"
            onPress={() => seek(() => router.push("/(app)/ai-session"))}
          />
          <Txt variant="muted" style={styles.companionNote}>
            {t("home.companionAvail")}
          </Txt>
        </View>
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
  const styles = useThemedStyles(makeStyles);
  // A concrete pixel cap (not a "%" against the absolutely-positioned overlay,
  // which Yoga resolves unreliably and let the sheet overflow past the screen so
  // the ScrollView never bounded/scrolled). 82% of the window keeps the sheet on
  // screen; the ScrollView (flexShrink:1) then bounds inside it and scrolls, with
  // the action buttons pinned below.
  const windowHeight = useWindowDimensions().height;
  const insets = useSafeAreaInsets();
  const [genderPref, setGenderPref] = useState<GenderPref>("any");
  const [topics, setTopics] = useState<string[]>([]);
  const [note, setNote] = useState("");
  const [submitting, setSubmitting] = useState(false);

  // While the sheet is open, Android hardware BACK should just close it, not fall
  // through to Home's exit-confirm ("Leave HearMeOut?"). The sheet mounts after
  // Home, so this listener runs first and consumes the event by returning true.
  useEffect(() => {
    if (Platform.OS !== "android") return;
    const sub = BackHandler.addEventListener("hardwareBackPress", () => {
      onClose();
      return true;
    });
    return () => sub.remove();
  }, [onClose]);

  const toggleTopic = (topic: string) =>
    setTopics((cur) =>
      cur.includes(topic) ? cur.filter((x) => x !== topic) : [...cur, topic],
    );

  const start = async () => {
    setSubmitting(true);
    try {
      // Ask for the mic up front when starting a call session, so it opens ready
      // to talk (a clear prompt now, not mid-call). A denial doesn't block the
      // request: they can still connect and retry the mic in-call.
      if (mode === "call") await ensureMicPermission();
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
      if (e instanceof ApiRequestError && e.code === "seeker_agreement_required") {
        onClose();
        router.push("/(onboard)/agreement");
        return;
      }
      if (e instanceof ApiRequestError && e.code === "waitlisted") {
        onClose();
        router.push("/(app)/waitlist");
        return;
      }
      if (e instanceof ApiRequestError && e.code === "insufficient_balance") {
        onClose();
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
      if (e instanceof ApiRequestError && e.code === "filtered_empty") {
        // Listeners are online but the chosen gender preference left none free.
        // Offer to widen the search to anyone rather than dead-ending.
        appAlert(
          t("search.filteredEmptyTitle"),
          t("search.filteredEmptyBody"),
          [
            { text: t("common.notNow"), style: "cancel" },
            {
              text: t("search.tryAnyone"),
              onPress: () => {
                void (async () => {
                  try {
                    const res = await api.requestSession(mode, {
                      topics,
                      intent: note.trim() || undefined,
                    });
                    onClose();
                    router.push({
                      pathname: "/(app)/searching",
                      params: { requestId: res.request_id, mode },
                    });
                  } catch {
                    appAlert(t("home.couldNotStart"), t("common.retry"));
                  }
                })();
              },
            },
          ],
        );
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
            t("match.noneTitle"),
            t("match.aiOffer"),
            [
              { text: t("common.notNow"), style: "cancel" },
              {
                text: t("match.talkToAI"),
                onPress: () => {
                  onClose();
                  router.push("/(app)/ai-session");
                },
              },
            ],
          );
        } else {
          appAlert(
            t("match.noneTitle"),
            t("match.noneBody"),
          );
        }
      } else {
        appAlert(
          t("home.couldNotStart"),
          e instanceof Error ? e.message : t("common.retry"),
        );
      }
    } finally {
      setSubmitting(false);
    }
  };

  return (
    // Present the sheet in a real Modal (its own window). As an in-tree absolute
    // overlay the inner ScrollView would not scroll AT ALL (verified on device);
    // inside a Modal a plain ScrollView scrolls normally. maxHeight caps the sheet
    // at 82% of the screen and flexShrink bounds the ScrollView so its content
    // scrolls, with the Find-a-listener button pinned below (clear of the tab bar).
    <Modal
      transparent
      visible
      animationType="slide"
      statusBarTranslucent
      onRequestClose={onClose}
    >
      {/* Tapping the dimmed backdrop dismisses the sheet (there is no Cancel
          button; on Android the back gesture also closes it via onRequestClose).
          The inner Pressable swallows taps on the sheet so they don't bubble up
          and close it. */}
      <Pressable style={styles.overlay} onPress={onClose}>
        <Pressable
          style={[styles.sheet, { maxHeight: windowHeight * 0.82 }]}
          onPress={() => {}}
        >
          <ScrollView
            style={styles.sheetScroll}
            contentContainerStyle={styles.sheetContent}
            showsVerticalScrollIndicator={false}
            keyboardShouldPersistTaps="handled"
          >
          {/* Chat-first + pricing: chatting is free, a call is 50 for 30 min and
              only the listener can start it. */}
          <View style={styles.priceBox}>
            <Txt style={styles.priceBoxTitle}>{t("intake.beforeConnect")}</Txt>
            <Txt variant="muted" style={styles.priceBoxBody}>
              {t("intake.chatFirstNote")}
            </Txt>
          </View>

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
                label={tTopic(topic)}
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
          <View
            style={[
              styles.sheetActions,
              { paddingBottom: insets.bottom + TAB_BAR_HEIGHT },
            ]}
          >
            <Button label={t("intake.find")} onPress={start} loading={submitting} />
          </View>
        </Pressable>
      </Pressable>
    </Modal>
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
  const styles = useThemedStyles(makeStyles);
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
  // Not applied yet -> the become-a-listener setup.
  if (!account?.is_listener) return <ListenerSetup />;
  // Applied: only a VERIFIED listener ever sees the go-online UI. Anyone still
  // pending review or rejected gets a status screen (with a resubmit path) and
  // never the availability toggle, so they aren't misled into thinking they can
  // go live before we've actually verified them.
  if (account.verification_status === "verified") return <ListenerAvailable />;
  return <ListenerReview rejected={account.verification_status === "rejected"} />;
}

// Shown to an applied-but-not-yet-verified listener: a calm status card (in
// review, or not approved) plus a resubmit path. The go-online toggle stays
// hidden until verification actually passes.
function ListenerReview({ rejected }: { rejected: boolean }) {
  const { t } = useT();
  const styles = useThemedStyles(makeStyles);
  const refreshAccount = useAuth((s) => s.refreshAccount);
  const [resubmitting, setResubmitting] = useState(false);

  // While this status screen is showing, poll /me so an admin's verify/reject
  // decision reflects without a relaunch: refreshAccount updates the store, and
  // the reactive ListenerPane re-renders (into ListenerAvailable once verified,
  // or updates the copy on rejection). Only runs while we're in the review
  // state (not on the resubmit form), and the interval is cleared on unmount.
  useEffect(() => {
    if (resubmitting) return;
    // Immediate refresh so a just-verified listener sees it without waiting.
    void refreshAccount();
    const id = setInterval(() => {
      void refreshAccount();
    }, 10000);
    return () => clearInterval(id);
  }, [resubmitting, refreshAccount]);

  if (resubmitting) return <ListenerSetup resubmit />;
  return (
    <View style={styles.body}>
      <View style={styles.availCard}>
        <Txt variant="heading" style={styles.availTitle}>
          {rejected ? t("listener.rejectedTitle") : t("listener.pendingTitle")}
        </Txt>
        <Txt variant="muted" style={styles.availLead}>
          {rejected ? t("listener.rejectedBody") : t("listener.pendingBody")}
        </Txt>
        <Button
          label={t("listener.resubmit")}
          variant={rejected ? "primary" : "secondary"}
          onPress={() => setResubmitting(true)}
          style={styles.actions}
        />
      </View>
    </View>
  );
}

// Max liveness video size accepted client-side (server caps at 12MB too).
const MAX_VIDEO_BYTES = 10 * 1024 * 1024;

function ListenerSetup({ resubmit = false }: { resubmit?: boolean }) {
  const { t } = useT();
  const router = useRouter();
  const styles = useThemedStyles(makeStyles);
  const account = useAuth((s) => s.account);
  const refreshAccount = useAuth((s) => s.refreshAccount);
  const [bio, setBio] = useState("");
  const [social, setSocial] = useState("");
  const [video, setVideo] = useState<{
    uri: string;
    mime: "video/mp4" | "video/quicktime";
  } | null>(null);
  const [busy, setBusy] = useState(false);
  // Whether the full-screen liveness recorder modal is open.
  const [recording, setRecording] = useState(false);
  const [camPermission, requestCamPermission] = useCameraPermissions();

  // Open the low-res (480p, muted) front-camera recorder. It proves a real,
  // present person (a downloaded photo can't pass this) and keeps the clip tiny.
  // Ask for the camera here, at the moment of intent (an expected prompt), rather
  // than letting the CameraView mount trigger it implicitly. The recorder still
  // renders its own denied UI as a fallback.
  const recordVideo = async () => {
    if (!camPermission?.granted) await requestCamPermission();
    setRecording(true);
  };

  // The recorder hands back a local uri + mime. Re-check the file size as a
  // client-side backstop (the recorder also hard-caps, and the server caps too)
  // before accepting the clip.
  const onCaptured = async (v: {
    uri: string;
    mime: "video/mp4" | "video/quicktime";
  }) => {
    setRecording(false);
    try {
      const info = await FileSystem.getInfoAsync(v.uri);
      if (
        info.exists &&
        typeof info.size === "number" &&
        info.size > MAX_VIDEO_BYTES
      ) {
        appAlert(
          t("listener.videoTooLarge"),
          t("listener.videoTooLargeBody"),
        );
        return;
      }
      setVideo(v);
    } catch (e) {
      appAlert(
        t("listener.couldNotRecord"),
        e instanceof Error ? e.message : t("common.retry"),
      );
    }
  };

  const apply = async () => {
    if (social.trim().length < 3 || !video) {
      appAlert(
        t("listener.almostThere"),
        t("listener.almostThereBody"),
      );
      return;
    }
    // The listener responsibilities must be accepted (per role) before verifying.
    if (!account?.listener_agreement_accepted) {
      router.push("/(app)/responsibilities");
      return;
    }
    setBusy(true);
    try {
      // On a resubmit the listener row + bio already exist; only send a fresh
      // liveness video (avoids overwriting the saved bio with an empty field).
      if (!resubmit) await api.becomeListener(bio.trim());
      const { status } = await api.submitLiveness(
        video.uri,
        video.mime,
        social.trim(),
      );
      await refreshAccount();
      if (status !== "verified") {
        appAlert(
          t("listener.submitted"),
          t("listener.submittedBody"),
        );
      }
    } catch (e) {
      appAlert(
        t("listener.couldNotSubmit"),
        e instanceof ApiRequestError ? e.message : t("common.retry"),
      );
    } finally {
      setBusy(false);
    }
  };

  return (
    <KeyboardAwareScrollView contentContainerStyle={styles.setupBody}>
      <Txt variant="title">{resubmit ? t("listener.resubmitTitle") : t("listener.become")}</Txt>
      <Txt variant="muted" style={styles.lead}>
        {resubmit ? t("listener.resubmitLead") : t("listener.setupLead")}
      </Txt>

      {/* Calm cream card holding the bio + social handle fields (mockup frame 1).
          On a resubmit the bio is already saved, so only the handle is shown. */}
      <View style={styles.setupCard}>
        {!resubmit && (
          <TextField
            label={t("listener.bio")}
            value={bio}
            onChangeText={setBio}
            placeholder={t("listener.bioPlaceholder")}
            maxLength={160}
          />
        )}
        <TextField
          label={t("listener.social")}
          value={social}
          onChangeText={setSocial}
          placeholder={t("listener.socialPlaceholder")}
          autoCapitalize="none"
        />
      </View>

      {/* Verify step (mockup frame 3): a dashed camera frame around the liveness
          record action, tinted green when a clip is captured. */}
      <View style={styles.verifyCard}>
        <View style={[styles.cameraFrame, video && styles.cameraFrameOn]}>
          <View style={styles.cameraRing} />
          <View style={styles.cameraDot}>
            <Txt style={styles.cameraGlyph}>{video ? "✓" : "📷"}</Txt>
          </View>
        </View>
        <Button
          label={
            video
              ? t("listener.videoRecorded")
              : t("listener.recordVideo")
          }
          variant={video ? "ghost" : "secondary"}
          onPress={recordVideo}
        />
      </View>

      <Button
        label={t("listener.apply")}
        onPress={apply}
        loading={busy}
        disabled={social.trim().length < 3 || !video}
        style={styles.actions}
      />

      <LivenessCamera
        visible={recording}
        onCaptured={onCaptured}
        onCancel={() => setRecording(false)}
      />
    </KeyboardAwareScrollView>
  );
}

function ListenerAvailable() {
  const router = useRouter();
  const { t } = useT();
  const { colors } = useTheme();
  const styles = useThemedStyles(makeStyles);
  // The online flag is now global (store): the incoming-offer machinery lives in
  // <ListenerOfferHost/> (mounted at the app layout) and keys off this same flag,
  // so an offer can surface on ANY screen, not only while this pane is mounted.
  const online = useListenerPresence((s) => s.online);
  const setOnline = useListenerPresence((s) => s.setOnline);
  const hydrate = useListenerPresence((s) => s.hydrate);
  const [busy, setBusy] = useState(false);

  // Hydrate the toggle from the server on mount so it reflects the real online
  // state and stays consistent across navigation (rather than resetting to
  // offline every time this pane mounts). If the endpoint isn't available yet we
  // just keep the offline default.
  useEffect(() => {
    void hydrate();
  }, [hydrate]);

  const toggle = async (value: boolean) => {
    setBusy(true);
    try {
      await api.setAvailability(value);
      setOnline(value);
    } catch (e) {
      // Verification gate: show a friendly, status-specific title instead of the
      // generic "Could not update" so a listener awaiting review isn't confused.
      if (
        e instanceof ApiRequestError &&
        e.code === "listener_agreement_required"
      ) {
        router.push("/(app)/responsibilities");
      } else if (e instanceof ApiRequestError && e.code === "verification_pending") {
        appAlert(t("listener.underReview"), e.message);
      } else if (
        e instanceof ApiRequestError &&
        (e.code === "verification_required" || e.code === "verification_rejected")
      ) {
        appAlert(t("listener.verifyToGoOnline"), e.message);
      } else {
        appAlert(t("listener.couldNotUpdate"), e instanceof Error ? e.message : t("common.retry"));
      }
    } finally {
      setBusy(false);
    }
  };

  return (
    <View style={styles.body}>
        {/* Go online (mockup frame 6): a calm centered card with the serif
            status, a soft lead, and the green online toggle row. */}
        <View style={styles.availCard}>
          <Txt variant="heading" style={styles.availTitle}>
            {online ? t("home.available") : t("home.offline")}
          </Txt>
          <Txt variant="muted" style={styles.availLead}>
            {online
              ? t("listener.availStayNearby")
              : t("listener.availCalmMoment")}
          </Txt>

          <View style={[styles.toggleRow, online && styles.toggleRowOn]}>
            <Txt style={styles.toggleLabel}>
              {online ? t("common.online") : t("common.offline")}
            </Txt>
            <Switch
              testID="online-toggle"
              value={online}
              onValueChange={toggle}
              disabled={busy}
              trackColor={{ true: colors.primary, false: colors.border }}
              thumbColor={colors.surfaceRaised}
            />
          </View>
        </View>
      </View>
  );
}

const makeStyles = (t: ThemedTokens) =>
  StyleSheet.create({
    header: {
      flexDirection: "row",
      justifyContent: "space-between",
      alignItems: "center",
      paddingVertical: spacing.md,
    },
    headerRight: { flexDirection: "row", alignItems: "center", gap: spacing.md },
    bellBtn: {
      width: 40,
      height: 40,
      borderRadius: radius.pill,
      alignItems: "center",
      justifyContent: "center",
      backgroundColor: t.colors.surface,
      borderWidth: 1,
      borderColor: t.colors.borderSoft,
    },
    bigTitle: {
      fontSize: font.display,
      lineHeight: 42,
      fontWeight: "800",
      color: t.colors.text,
    },
    modeSwitch: { paddingBottom: spacing.sm },
    body: { flex: 1, justifyContent: "center", gap: spacing.md },
    lead: { lineHeight: 22 },
    actions: { gap: spacing.md, marginTop: spacing.lg },
    // ---- Listener apply/verify (mockup frames 1 + 3) ----
    setupBody: { gap: spacing.md, paddingVertical: spacing.md },
    setupCard: {
      backgroundColor: t.colors.surface,
      borderRadius: radius.xl,
      borderWidth: 1,
      borderColor: t.colors.borderSoft,
      padding: spacing.lg,
      gap: spacing.md,
      marginTop: spacing.sm,
      ...t.elevation.sm,
    },
    verifyCard: {
      backgroundColor: t.colors.surface,
      borderRadius: radius.xl,
      borderWidth: 1,
      borderColor: t.colors.borderSoft,
      padding: spacing.lg,
      gap: spacing.md,
      ...t.elevation.sm,
    },
    cameraFrame: {
      height: 132,
      borderRadius: radius.lg,
      backgroundColor: t.colors.primarySoft,
      alignItems: "center",
      justifyContent: "center",
    },
    cameraFrameOn: { backgroundColor: t.colors.primarySoft },
    cameraRing: {
      position: "absolute",
      width: 92,
      height: 92,
      borderRadius: radius.pill,
      borderWidth: 2,
      borderStyle: "dashed",
      borderColor: t.colors.primary,
      opacity: 0.5,
    },
    cameraDot: {
      width: 60,
      height: 60,
      borderRadius: radius.pill,
      backgroundColor: t.colors.surfaceRaised,
      alignItems: "center",
      justifyContent: "center",
      ...t.elevation.sm,
    },
    cameraGlyph: { fontSize: 26, color: t.colors.primaryDark },
    // ---- Listener available (mockup frame 6) ----
    availCard: {
      backgroundColor: t.colors.surface,
      borderRadius: radius.xl,
      borderWidth: 1,
      borderColor: t.colors.borderSoft,
      padding: spacing.lg,
      gap: spacing.sm,
      alignItems: "center",
      ...t.elevation.md,
    },
    availTitle: { textAlign: "center" },
    availLead: { textAlign: "center", lineHeight: 21, marginBottom: spacing.xs },
    toggleLabel: { fontFamily: fonts.bodySemi, color: t.colors.text },
    // Home hero card (matches the redesign frame): cozy illustration on top, the
    // greeting + primary "Quick chat" CTA inside a white rounded card.
    heroCard: {
      backgroundColor: t.colors.surface,
      borderRadius: radius.xl,
      borderWidth: 1,
      borderColor: t.colors.borderSoft,
      overflow: "hidden",
      ...t.elevation.md,
    },
    heroImg: { width: "100%", height: 200, resizeMode: "cover" },
    heroBody: { padding: spacing.lg, gap: spacing.sm },
    heroTitle: {
      fontSize: 26,
      lineHeight: 32,
      color: t.colors.text,
      fontFamily: fonts.serifSemi,
      letterSpacing: -0.3,
    },
    heroLead: { lineHeight: 21, marginBottom: spacing.xs },
    companionBlock: { marginTop: spacing.lg, gap: spacing.xs, alignItems: "center" },
    companionNote: { textAlign: "center", lineHeight: 20 },
    priceBox: {
      backgroundColor: t.colors.primarySoft,
      borderRadius: radius.md,
      padding: spacing.md,
      gap: spacing.xs,
      marginBottom: spacing.sm,
    },
    priceBoxTitle: { color: t.colors.primaryDark, fontFamily: fonts.bodySemi, lineHeight: 20 },
    priceBoxBody: { lineHeight: 19 },
    toggleRow: {
      flexDirection: "row",
      justifyContent: "space-between",
      alignItems: "center",
      paddingVertical: spacing.sm,
      paddingHorizontal: spacing.md,
      borderRadius: radius.md,
      backgroundColor: t.colors.primarySoft,
      borderWidth: 1,
      borderColor: t.colors.borderSoft,
      alignSelf: "stretch",
      marginTop: spacing.sm,
    },
    toggleRowOn: { borderColor: t.colors.primary },
    footerLinks: {
      flexDirection: "row",
      justifyContent: "space-around",
      paddingVertical: spacing.md,
      gap: spacing.sm,
    },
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
      backgroundColor: t.colors.surface,
      borderTopLeftRadius: radius.lg,
      borderTopRightRadius: radius.lg,
      borderWidth: 1,
      borderColor: t.colors.border,
      padding: spacing.lg,
      // maxHeight is applied inline as a concrete pixel value (windowHeight*0.82);
      // a "%" here resolved unreliably against the absolute overlay and let the
      // sheet overflow the screen, so the inner ScrollView never scrolled.
      gap: spacing.sm,
    },
    // flexShrink lets the ScrollView bound its own frame inside the maxHeight
    // sheet (with the pinned action buttons below), so long intake content
    // actually scrolls instead of being clipped.
    // Inside the Modal, flexShrink bounds the ScrollView within the maxHeight
    // sheet so it scrolls, with the action row pinned below it.
    sheetScroll: { flexShrink: 1 },
    sheetContent: { gap: spacing.sm, paddingBottom: spacing.md },
    sheetSection: { marginTop: spacing.md },
    sheetActions: { gap: spacing.sm, marginTop: spacing.md },
    chips: { flexDirection: "row", flexWrap: "wrap", gap: spacing.sm },
    chip: {
      paddingVertical: spacing.sm,
      paddingHorizontal: spacing.md,
      borderRadius: radius.pill,
      borderWidth: 1,
      borderColor: t.colors.border,
      backgroundColor: t.colors.bg,
    },
    chipOn: { borderColor: t.colors.primary, backgroundColor: t.colors.primaryDark },
    chipText: { color: t.colors.textMuted, fontSize: font.body },
    // Selected chip sits on dark green (chipOn -> primaryDark); use the light
    // on-primary color so the label stays high-contrast and readable.
    chipTextOn: { color: t.colors.onPrimary, fontWeight: "700" },
    // The live offer popup styles now live with the OfferCard in
    // src/components/ListenerOfferHost.tsx (rendered globally).
  });
