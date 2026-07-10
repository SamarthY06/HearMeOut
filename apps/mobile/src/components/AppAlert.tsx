import { useEffect, useRef, useState } from 'react';
import { Modal, Pressable, StyleSheet, View } from 'react-native';
import * as Haptics from 'expo-haptics';
import { BlurView } from 'expo-blur';
import { Txt } from './Text';
import { fonts, radius, spacing } from '@/theme';
import { useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';

/**
 * Calm, on-brand replacement for React Native's stock Alert.alert (which renders
 * a jarring white/black Material dialog with ALL-CAPS buttons, the exact
 * "clinical" pattern the design language says to avoid). Fires at the app's most
 * sensitive moments, so it must feel warm, not like a system error.
 *
 * Imperative API so migrating existing Alert.alert call sites is trivial:
 *   showAppAlert({ title, message, actions: [{ label, onPress, variant }] })
 */

export type AlertAction = {
  label: string;
  onPress?: () => void;
  variant?: 'primary' | 'ghost' | 'danger';
};

export type AlertOptions = {
  title: string;
  message?: string;
  actions?: AlertAction[];
};

type Controller = (opts: AlertOptions) => void;
let controllerRef: Controller | null = null;

/** Show the app's themed alert from anywhere (even outside React components). */
export function showAppAlert(opts: AlertOptions) {
  controllerRef?.(opts);
}

/**
 * Drop-in replacement for React Native's Alert.alert with the SAME signature, so
 * existing call sites migrate with a one-word swap (Alert.alert -> appAlert).
 * Maps RN button styles to our action variants.
 */
export function appAlert(
  title: string,
  message?: string,
  buttons?: { text: string; onPress?: () => void; style?: 'default' | 'cancel' | 'destructive' }[],
) {
  showAppAlert({
    title,
    message,
    actions: buttons?.map((b) => ({
      label: b.text,
      onPress: b.onPress,
      variant: b.style === 'destructive' ? 'danger' : b.style === 'cancel' ? 'ghost' : 'primary',
    })),
  });
}

/** Host component: mount once near the app root. Renders the active alert. */
export function AppAlertHost() {
  const styles = useThemedStyles(makeStyles);
  const [opts, setOpts] = useState<AlertOptions | null>(null);
  const mounted = useRef(true);

  useEffect(() => {
    mounted.current = true;
    controllerRef = (o) => {
      if (mounted.current) {
        setOpts(o);
        Haptics.notificationAsync(Haptics.NotificationFeedbackType.Warning).catch(() => {});
      }
    };
    return () => {
      mounted.current = false;
      controllerRef = null;
    };
  }, []);

  const close = () => setOpts(null);

  const actions: AlertAction[] = opts?.actions?.length ? opts.actions : [{ label: 'OK' }];

  return (
    <Modal visible={!!opts} transparent animationType="fade" onRequestClose={close} statusBarTranslucent>
      <BlurView intensity={24} tint="dark" style={styles.overlay}>
        <Pressable style={styles.overlayPress} onPress={close} />
        <View style={styles.card}>
          <Txt variant="heading" style={styles.title}>
            {opts?.title}
          </Txt>
          {!!opts?.message && (
            <Txt variant="muted" style={styles.message}>
              {opts.message}
            </Txt>
          )}
          <View style={styles.actions}>
            {actions.map((a, i) => {
              const isPrimary = a.variant === 'primary' || (!a.variant && actions.length === 1);
              const isDanger = a.variant === 'danger';
              return (
                <Pressable
                  key={i}
                  style={[
                    styles.btn,
                    isPrimary && styles.btnPrimary,
                    isDanger && styles.btnDanger,
                    !isPrimary && !isDanger && styles.btnGhost,
                  ]}
                  onPress={() => {
                    close();
                    a.onPress?.();
                  }}
                >
                  <Txt
                    style={[
                      styles.btnLabel,
                      isPrimary && styles.btnLabelPrimary,
                      isDanger && styles.btnLabelDanger,
                    ]}
                  >
                    {a.label}
                  </Txt>
                </Pressable>
              );
            })}
          </View>
        </View>
      </BlurView>
    </Modal>
  );
}

const makeStyles = (t: ThemedTokens) => StyleSheet.create({
  overlay: { flex: 1, alignItems: 'center', justifyContent: 'center', padding: spacing.xl },
  overlayPress: { position: 'absolute', top: 0, left: 0, right: 0, bottom: 0 },
  card: {
    width: '100%',
    maxWidth: 380,
    backgroundColor: t.colors.surface,
    borderRadius: radius.xl,
    borderWidth: 1,
    borderColor: t.colors.borderSoft,
    padding: spacing.xl,
    ...t.elevation.lg,
  },
  title: { marginBottom: spacing.sm },
  message: { lineHeight: 22, marginBottom: spacing.lg },
  actions: { gap: spacing.sm, marginTop: spacing.sm },
  btn: {
    paddingVertical: spacing.md,
    borderRadius: radius.lg,
    alignItems: 'center',
    justifyContent: 'center',
  },
  btnPrimary: { backgroundColor: t.colors.primary },
  btnDanger: { backgroundColor: t.colors.danger },
  btnGhost: { backgroundColor: t.colors.surfaceAlt, borderWidth: 1, borderColor: t.colors.border },
  btnLabel: { fontFamily: fonts.bodySemi, color: t.colors.text, fontSize: 16 },
  btnLabelPrimary: { color: t.colors.bg },
  btnLabelDanger: { color: t.colors.text },
});
