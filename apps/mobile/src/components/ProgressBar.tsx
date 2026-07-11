import { useEffect } from 'react';
import { StyleSheet, View } from 'react-native';
import Animated, {
  useAnimatedStyle,
  useSharedValue,
  withTiming,
  Easing,
} from 'react-native-reanimated';
import { radius } from '@/theme';
import { useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';

interface Props {
  /** Fill fraction, 0..1. Values outside the range are clamped. */
  progress: number;
}

/**
 * A thin rounded progress track with a primary-colored fill. Used for onboarding
 * step indicators (20%, 35%, ...). The fill width animates gently on change.
 * Mirrors the mockup's `.progress` / `.progress i` classes.
 */
export function ProgressBar({ progress }: Props) {
  const styles = useThemedStyles(makeStyles);
  const clamped = Math.max(0, Math.min(1, progress));
  const width = useSharedValue(clamped);

  useEffect(() => {
    width.value = withTiming(clamped, { duration: 240, easing: Easing.out(Easing.cubic) });
  }, [clamped, width]);

  const fillStyle = useAnimatedStyle(() => ({
    width: `${width.value * 100}%`,
  }));

  return (
    <View style={styles.track}>
      <Animated.View style={[styles.fill, fillStyle]} />
    </View>
  );
}

const makeStyles = (t: ThemedTokens) =>
  StyleSheet.create({
    track: {
      height: 6,
      borderRadius: radius.pill,
      backgroundColor: t.colors.surfaceAlt,
      overflow: 'hidden',
    },
    fill: {
      height: '100%',
      borderRadius: radius.pill,
      backgroundColor: t.colors.primary,
    },
  });
