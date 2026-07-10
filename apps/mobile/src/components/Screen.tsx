import type { ReactNode } from 'react';
import { StyleSheet, View } from 'react-native';
import Animated, { FadeIn } from 'react-native-reanimated';
import { LinearGradient } from 'expo-linear-gradient';
import { SafeAreaView } from 'react-native-safe-area-context';
import { spacing } from '@/theme';
import { useTheme } from '@/theme/ThemeProvider';

interface Props {
  children: ReactNode;
  /** Adds default horizontal padding. */
  padded?: boolean;
  /** Renders a subtle calming gradient background for depth. */
  gradient?: boolean;
}

/** Base screen wrapper: safe area + calm (optionally gradient) background. A
 *  gentle app-wide fade-in on mount keeps navigation feeling soft, not abrupt. */
export function Screen({ children, padded = true, gradient = false }: Props) {
  const { colors, gradients } = useTheme();
  return (
    <SafeAreaView style={[styles.safe, { backgroundColor: colors.bg }]} edges={['top', 'bottom']}>
      {gradient && <LinearGradient colors={gradients.bg} style={StyleSheet.absoluteFill} />}
      <Animated.View
        entering={FadeIn.duration(260)}
        style={[styles.body, padded && styles.padded]}
      >
        {children}
      </Animated.View>
    </SafeAreaView>
  );
}

const styles = StyleSheet.create({
  safe: { flex: 1 },
  body: { flex: 1 },
  padded: { paddingHorizontal: spacing.lg },
});
