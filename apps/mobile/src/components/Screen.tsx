import type { ReactNode } from 'react';
import { StyleSheet, View } from 'react-native';
import { LinearGradient } from 'expo-linear-gradient';
import { SafeAreaView } from 'react-native-safe-area-context';
import { colors, gradients, spacing } from '@/theme';

interface Props {
  children: ReactNode;
  /** Adds default horizontal padding. */
  padded?: boolean;
  /** Renders a subtle calming gradient background for depth. */
  gradient?: boolean;
}

/** Base screen wrapper: safe area + calm (optionally gradient) background. */
export function Screen({ children, padded = true, gradient = false }: Props) {
  return (
    <SafeAreaView style={styles.safe} edges={['top', 'bottom']}>
      {gradient && <LinearGradient colors={gradients.bg} style={StyleSheet.absoluteFill} />}
      <View style={[styles.body, padded && styles.padded]}>{children}</View>
    </SafeAreaView>
  );
}

const styles = StyleSheet.create({
  safe: { flex: 1, backgroundColor: colors.bg },
  body: { flex: 1 },
  padded: { paddingHorizontal: spacing.lg },
});
