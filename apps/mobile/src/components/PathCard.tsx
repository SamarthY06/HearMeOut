import type { ReactNode } from 'react';
import { Pressable, StyleSheet, Text, View } from 'react-native';
import * as Haptics from 'expo-haptics';
import Animated, { useAnimatedStyle, useSharedValue, withSpring } from 'react-native-reanimated';
import { fonts, motion, radius, spacing } from '@/theme';
import { useTheme, useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';
import { Icon } from './Icon';

const AnimatedPressable = Animated.createAnimatedComponent(Pressable);

interface Props {
  /** Emoji shown in the leading chip. Ignored when `icon` is given. */
  emoji?: string;
  /** A ready-made node for the leading chip (overrides `emoji`). */
  icon?: ReactNode;
  title: string;
  description: string;
  selected: boolean;
  onPress: () => void;
}

/**
 * A large tappable option card with a leading emoji or icon, a bold title, a
 * muted description, and a selected state (primary border, a soft ring, and a
 * check mark top-right). Used for "Choose your path" and similar selectable
 * option lists. Press feedback (scale plus haptic) matches Button. Mirrors the
 * mockup's selectable `.card`.
 */
export function PathCard({ emoji, icon, title, description, selected, onPress }: Props) {
  const { colors } = useTheme();
  const styles = useThemedStyles(makeStyles);
  const scale = useSharedValue(1);
  const aStyle = useAnimatedStyle(() => ({ transform: [{ scale: scale.value }] }));

  const handlePress = () => {
    Haptics.selectionAsync().catch(() => {});
    onPress();
  };

  return (
    <AnimatedPressable
      onPress={handlePress}
      onPressIn={() => {
        scale.value = withSpring(0.97, motion.spring.snappy);
      }}
      onPressOut={() => {
        scale.value = withSpring(1, motion.spring.gentle);
      }}
      style={[styles.card, selected && styles.cardSelected, aStyle]}
    >
      <View style={[styles.iconChip, selected && styles.iconChipSelected]}>
        {icon ?? <Text style={styles.emoji}>{emoji}</Text>}
      </View>
      <View style={styles.textCol}>
        <Text style={styles.title}>{title}</Text>
        <Text style={styles.description}>{description}</Text>
      </View>
      <View style={[styles.check, selected ? styles.checkOn : styles.checkOff]}>
        {selected ? <Icon name="checkmark" size={14} color={colors.onPrimary} /> : null}
      </View>
    </AnimatedPressable>
  );
}

const makeStyles = (t: ThemedTokens) =>
  StyleSheet.create({
    card: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: spacing.md,
      backgroundColor: t.colors.surface,
      borderRadius: radius.lg,
      borderWidth: 1.5,
      borderColor: t.colors.border,
      padding: spacing.md,
      ...t.elevation.sm,
    },
    cardSelected: {
      borderColor: t.colors.primary,
      backgroundColor: t.colors.surface,
      ...t.elevation.md,
    },
    iconChip: {
      width: 44,
      height: 44,
      borderRadius: radius.md,
      backgroundColor: t.colors.surfaceAlt,
      alignItems: 'center',
      justifyContent: 'center',
    },
    iconChipSelected: { backgroundColor: t.colors.primarySoft },
    emoji: { fontSize: 22 },
    textCol: { flex: 1, gap: 3 },
    title: { color: t.colors.text, fontSize: 16, fontFamily: fonts.serifSemi },
    description: { color: t.colors.textMuted, fontSize: 13, lineHeight: 18, fontFamily: fonts.body },
    check: {
      width: 22,
      height: 22,
      borderRadius: radius.pill,
      alignItems: 'center',
      justifyContent: 'center',
    },
    checkOn: { backgroundColor: t.colors.primary },
    checkOff: { borderWidth: 1.5, borderColor: t.colors.border },
  });
