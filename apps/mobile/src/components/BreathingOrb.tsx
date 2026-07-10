import { useEffect } from 'react';
import { StyleSheet, View } from 'react-native';
import { LinearGradient } from 'expo-linear-gradient';
import Animated, {
  Easing,
  useAnimatedStyle,
  useSharedValue,
  withRepeat,
  withTiming,
} from 'react-native-reanimated';
import { motion } from '@/theme';
import { useTheme, useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';

/**
 * A calm, breathing gradient orb with two soft halos, the "we're here, take a
 * breath" centerpiece for the searching/connecting states. Pure Reanimated, no
 * heavy native deps.
 */
export function BreathingOrb({ size = 200 }: { size?: number }) {
  const { gradients } = useTheme();
  const styles = useThemedStyles(makeStyles);
  const p = useSharedValue(0);

  useEffect(() => {
    p.value = withRepeat(
      withTiming(1, { duration: motion.duration.breathe, easing: Easing.inOut(Easing.ease) }),
      -1,
      true,
    );
  }, [p]);

  const core = useAnimatedStyle(() => ({
    transform: [{ scale: 0.92 + p.value * 0.16 }],
    opacity: 0.85 + p.value * 0.15,
  }));
  const halo = useAnimatedStyle(() => ({
    transform: [{ scale: 1.05 + p.value * 0.4 }],
    opacity: 0.32 - p.value * 0.24,
  }));
  const halo2 = useAnimatedStyle(() => ({
    transform: [{ scale: 1.1 + p.value * 0.75 }],
    opacity: 0.18 - p.value * 0.14,
  }));

  const ring = (d: number) => ({ width: d, height: d, borderRadius: d / 2 });

  return (
    <View style={[styles.wrap, { width: size * 2, height: size * 2 }]} pointerEvents="none">
      <Animated.View style={[styles.ring, ring(size * 1.4), halo2]}>
        <LinearGradient colors={gradients.orbSoft} style={[StyleSheet.absoluteFill, styles.round]} />
      </Animated.View>
      <Animated.View style={[styles.ring, ring(size * 1.15), halo]}>
        <LinearGradient colors={gradients.orbSoft} style={[StyleSheet.absoluteFill, styles.round]} />
      </Animated.View>
      <Animated.View style={[styles.ring, ring(size), core, styles.glow]}>
        <LinearGradient
          colors={gradients.orb}
          start={{ x: 0.1, y: 0 }}
          end={{ x: 0.9, y: 1 }}
          style={[StyleSheet.absoluteFill, styles.round]}
        />
      </Animated.View>
    </View>
  );
}

const makeStyles = (t: ThemedTokens) =>
  StyleSheet.create({
    wrap: { alignItems: 'center', justifyContent: 'center' },
    ring: { position: 'absolute', overflow: 'hidden' },
    round: { borderRadius: 9999 },
    glow: {
      shadowColor: t.colors.primary,
      shadowOpacity: 0.55,
      shadowRadius: 40,
      shadowOffset: { width: 0, height: 0 },
      elevation: 12,
    },
  });
