import { useEffect } from 'react';
import { StyleSheet, View } from 'react-native';
import Animated, {
  Easing,
  useAnimatedStyle,
  useSharedValue,
  withDelay,
  withRepeat,
  withTiming,
} from 'react-native-reanimated';
import { useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';

function Bar({ delay, active }: { delay: number; active: boolean }) {
  const styles = useThemedStyles(makeStyles);
  const h = useSharedValue(0.25);
  useEffect(() => {
    if (active) {
      h.value = withDelay(
        delay,
        withRepeat(
          withTiming(1, { duration: 460 + (delay % 180), easing: Easing.inOut(Easing.ease) }),
          -1,
          true,
        ),
      );
    } else {
      h.value = withTiming(0.22, { duration: 300 });
    }
  }, [active, delay, h]);

  const style = useAnimatedStyle(() => ({ transform: [{ scaleY: 0.22 + h.value * 0.78 }] }));
  return <Animated.View style={[styles.bar, style]} />;
}

/** A soft, audio-reactive-looking voice waveform for the call bar. */
export function AudioWaveform({ active, bars = 7 }: { active: boolean; bars?: number }) {
  const styles = useThemedStyles(makeStyles);
  return (
    <View style={styles.row}>
      {Array.from({ length: bars }).map((_, i) => (
        <Bar key={i} delay={i * 85} active={active} />
      ))}
    </View>
  );
}

const makeStyles = (t: ThemedTokens) => StyleSheet.create({
  row: { flexDirection: 'row', alignItems: 'center', height: 24, gap: 4 },
  bar: { width: 3.5, height: 24, borderRadius: 2, backgroundColor: t.colors.primary },
});
