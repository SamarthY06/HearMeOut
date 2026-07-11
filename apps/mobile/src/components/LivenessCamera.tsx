import { CameraView, useCameraPermissions } from "expo-camera";
import { useEffect, useRef, useState } from "react";
import {
  Modal,
  Pressable,
  StyleSheet,
  View,
  ActivityIndicator,
} from "react-native";
import { Txt } from "@/components/Text";
import { useT } from "@/lib/i18n";
import { useTheme } from "@/theme/ThemeProvider";
import { radius, spacing } from "@/theme";

// Longest liveness clip we record. Kept short on purpose: 5s at 480p (muted) is
// a tiny file, far under the 12MB server cap, so upload + storage stay cheap.
const MAX_SECONDS = 5;
// Hard native cap as a second guard, aligned with the caller's MAX_VIDEO_BYTES.
const MAX_BYTES = 10 * 1024 * 1024;

type Captured = { uri: string; mime: "video/mp4" | "video/quicktime" };

// Full-screen front-camera recorder for the listener liveness check. Records at
// 480p with audio muted (liveness needs no sound) so the resulting mp4/mov is
// reliably tiny. Auto-stops at MAX_SECONDS via recordAsync's maxDuration plus a
// belt-and-braces timer, then hands the local uri back through onCaptured.
export function LivenessCamera({
  visible,
  onCaptured,
  onCancel,
}: {
  visible: boolean;
  onCaptured: (v: Captured) => void;
  onCancel: () => void;
}) {
  const { t } = useT();
  const { colors } = useTheme();
  const [permission, requestPermission] = useCameraPermissions();
  const camRef = useRef<CameraView>(null);
  const timerRef = useRef<ReturnType<typeof setInterval> | null>(null);
  const [recording, setRecording] = useState(false);
  const [elapsed, setElapsed] = useState(0);

  const clearTimer = () => {
    if (timerRef.current) {
      clearInterval(timerRef.current);
      timerRef.current = null;
    }
  };

  // Reset transient recording state whenever the modal is dismissed so a
  // re-open always starts clean.
  useEffect(() => {
    if (!visible) {
      clearTimer();
      setRecording(false);
      setElapsed(0);
    }
    return clearTimer;
  }, [visible]);

  const record = async () => {
    const cam = camRef.current;
    if (!cam || recording) return;
    setRecording(true);
    setElapsed(0);
    // Drive the countdown UI; also force a stop at the limit in case the native
    // maxDuration is not honoured on some devices.
    timerRef.current = setInterval(() => {
      setElapsed((e) => {
        const next = e + 1;
        if (next >= MAX_SECONDS) cam.stopRecording();
        return next;
      });
    }, 1000);
    try {
      const result = await cam.recordAsync({
        maxDuration: MAX_SECONDS,
        maxFileSize: MAX_BYTES,
      });
      clearTimer();
      setRecording(false);
      setElapsed(0);
      if (result?.uri) {
        const uri = result.uri;
        onCaptured({
          uri,
          mime: uri.toLowerCase().endsWith(".mov")
            ? "video/quicktime"
            : "video/mp4",
        });
      }
    } catch {
      clearTimer();
      setRecording(false);
      setElapsed(0);
    }
  };

  const cancel = () => {
    if (recording) camRef.current?.stopRecording();
    clearTimer();
    onCancel();
  };

  const remaining = Math.max(0, MAX_SECONDS - elapsed);

  return (
    <Modal
      visible={visible}
      animationType="slide"
      onRequestClose={cancel}
      statusBarTranslucent
    >
      <View style={styles.root}>
        {!permission ? (
          <View style={styles.center}>
            <ActivityIndicator color="#FFFFFF" />
          </View>
        ) : !permission.granted ? (
          <View style={styles.center}>
            <Txt variant="heading" style={styles.deniedTitle}>
              {t("listener.cameraNeeded")}
            </Txt>
            <Txt style={styles.deniedBody}>{t("liveness.denied")}</Txt>
            {permission.canAskAgain && (
              <Pressable
                style={[styles.allowBtn, { backgroundColor: colors.primary }]}
                onPress={requestPermission}
              >
                <Txt style={styles.allowLabel}>{t("liveness.allow")}</Txt>
              </Pressable>
            )}
            <Pressable style={styles.closeLink} onPress={cancel}>
              <Txt style={styles.closeLinkLabel}>{t("common.cancel")}</Txt>
            </Pressable>
          </View>
        ) : (
          <>
            <CameraView
              ref={camRef}
              style={StyleSheet.absoluteFill}
              facing="front"
              mode="video"
              videoQuality="480p"
              mute
            />
            {/* Top bar: title + countdown */}
            <View style={styles.topBar} pointerEvents="box-none">
              <Txt style={styles.title}>{t("liveness.title")}</Txt>
              <Txt style={styles.hint}>
                {recording ? t("liveness.recording") : t("liveness.hold")}
              </Txt>
            </View>

            {/* Bottom controls */}
            <View style={styles.controls} pointerEvents="box-none">
              {recording ? (
                <Txt style={styles.count}>{remaining}</Txt>
              ) : (
                <Txt style={styles.tapHint}>{t("liveness.tapToRecord")}</Txt>
              )}
              <Pressable
                onPress={recording ? undefined : record}
                disabled={recording}
                style={styles.shutterOuter}
                hitSlop={12}
              >
                <View
                  style={[
                    styles.shutterInner,
                    recording && styles.shutterInnerRec,
                  ]}
                />
              </Pressable>
              {!recording && (
                <Pressable style={styles.closeLink} onPress={cancel}>
                  <Txt style={styles.closeLinkLabel}>{t("common.cancel")}</Txt>
                </Pressable>
              )}
            </View>
          </>
        )}
      </View>
    </Modal>
  );
}

const styles = StyleSheet.create({
  root: { flex: 1, backgroundColor: "#0B0B0D" },
  center: {
    flex: 1,
    alignItems: "center",
    justifyContent: "center",
    padding: spacing.lg,
    gap: spacing.md,
  },
  deniedTitle: { color: "#FFFFFF", textAlign: "center" },
  deniedBody: {
    color: "rgba(255,255,255,0.75)",
    textAlign: "center",
    lineHeight: 22,
  },
  allowBtn: {
    marginTop: spacing.sm,
    paddingVertical: spacing.sm + 2,
    paddingHorizontal: spacing.lg,
    borderRadius: radius.pill,
  },
  allowLabel: { color: "#FFFFFF" },
  topBar: {
    position: "absolute",
    top: 64,
    left: 0,
    right: 0,
    alignItems: "center",
    gap: 4,
  },
  title: { color: "#FFFFFF", fontSize: 18 },
  hint: { color: "rgba(255,255,255,0.8)" },
  controls: {
    position: "absolute",
    bottom: 56,
    left: 0,
    right: 0,
    alignItems: "center",
    gap: spacing.md,
  },
  tapHint: { color: "rgba(255,255,255,0.85)" },
  count: { color: "#FFFFFF", fontSize: 34 },
  shutterOuter: {
    width: 78,
    height: 78,
    borderRadius: 39,
    borderWidth: 4,
    borderColor: "#FFFFFF",
    alignItems: "center",
    justifyContent: "center",
  },
  shutterInner: {
    width: 58,
    height: 58,
    borderRadius: 29,
    backgroundColor: "#E5484D",
  },
  shutterInnerRec: {
    width: 30,
    height: 30,
    borderRadius: 6,
  },
  closeLink: { paddingVertical: spacing.xs, paddingHorizontal: spacing.md },
  closeLinkLabel: { color: "rgba(255,255,255,0.85)" },
});
