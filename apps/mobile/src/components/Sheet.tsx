import type { ReactNode } from 'react';
import { Modal, Pressable, StyleSheet, View } from 'react-native';
import Animated, { FadeIn, FadeOut, SlideInDown, SlideOutDown } from 'react-native-reanimated';
// Lifts the bottom-anchored panel above the keyboard so a focused field (and the
// buttons below it, e.g. the report details + submit) stays visible on BOTH
// platforms. Requires <KeyboardProvider> at the app root, already mounted.
import { KeyboardAvoidingView } from 'react-native-keyboard-controller';
import { radius, spacing } from '@/theme';
import { useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';

interface Props {
  visible: boolean;
  onClose: () => void;
  children: ReactNode;
}

/**
 * A reusable bottom sheet base: a dimmed backdrop over a rounded-top surface
 * panel with a small drag handle and a slide-up entrance. Tapping the backdrop
 * (or the hardware back button on Android) calls onClose. Backs the agreement,
 * intake, and report sheets. Generalizes the inline overlay pattern used by the
 * home IntakeSheet and ReportSheet.
 */
export function Sheet({ visible, onClose, children }: Props) {
  const styles = useThemedStyles(makeStyles);
  return (
    <Modal visible={visible} transparent animationType="none" onRequestClose={onClose}>
      <KeyboardAvoidingView style={styles.root} behavior="padding">
        <AnimatedBackdrop onClose={onClose} styles={styles} />
        <Animated.View
          entering={SlideInDown.duration(280)}
          exiting={SlideOutDown.duration(200)}
          style={styles.panel}
        >
          <View style={styles.handle} />
          {children}
        </Animated.View>
      </KeyboardAvoidingView>
    </Modal>
  );
}

function AnimatedBackdrop({
  onClose,
  styles,
}: {
  onClose: () => void;
  styles: ReturnType<typeof makeStyles>;
}) {
  return (
    <Animated.View entering={FadeIn.duration(200)} exiting={FadeOut.duration(200)} style={styles.backdrop}>
      <Pressable style={styles.fill} onPress={onClose} accessibilityRole="button" />
    </Animated.View>
  );
}

const makeStyles = (t: ThemedTokens) =>
  StyleSheet.create({
    root: { flex: 1, justifyContent: 'flex-end' },
    backdrop: {
      position: 'absolute',
      top: 0,
      left: 0,
      right: 0,
      bottom: 0,
      backgroundColor: t.colors.overlay,
    },
    fill: { flex: 1 },
    panel: {
      backgroundColor: t.colors.surface,
      borderTopLeftRadius: radius.xl,
      borderTopRightRadius: radius.xl,
      paddingHorizontal: spacing.lg,
      paddingTop: spacing.sm,
      paddingBottom: spacing.xl,
      gap: spacing.md,
      ...t.elevation.lg,
    },
    handle: {
      alignSelf: 'center',
      width: 40,
      height: 4,
      borderRadius: radius.pill,
      backgroundColor: t.colors.border,
      marginBottom: spacing.sm,
    },
  });
