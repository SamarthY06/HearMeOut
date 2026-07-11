import { Pressable, StyleSheet, Text, View } from 'react-native';
import * as Haptics from 'expo-haptics';
import { fonts, radius, spacing } from '@/theme';
import { useTheme, useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';
import { Icon } from './Icon';

interface Props {
  /** Display label for the palette (for example "Cream Green"). */
  name: string;
  /** The palette's primary accent color (used for the dot and bar). */
  primary: string;
  /** The palette's ground color (the swatch background). */
  ground: string;
  selected: boolean;
  onPress: () => void;
}

/**
 * A theme picker card showing a two-tone swatch (a colored dot plus a colored
 * bar over the palette's ground), the palette name, and a check badge when
 * selected. Sized to sit nicely in a 2-column grid (about half screen width).
 * Used in the "Choose your colour" onboarding step and Profile > Appearance.
 * Mirrors the mockup's `.tcard` / `.tcard.sel`.
 */
export function ThemeSwatchCard({ name, primary, ground, selected, onPress }: Props) {
  const { colors } = useTheme();
  const styles = useThemedStyles(makeStyles);

  const handlePress = () => {
    Haptics.selectionAsync().catch(() => {});
    onPress();
  };

  return (
    <Pressable
      onPress={handlePress}
      style={[styles.card, selected && styles.cardSelected]}
    >
      <View style={[styles.swatch, { backgroundColor: ground }]}>
        <View style={[styles.dot, { backgroundColor: primary }]} />
        <View style={[styles.bar, { backgroundColor: primary }]} />
        {selected ? (
          <View style={[styles.badge, { backgroundColor: primary }]}>
            <Icon name="checkmark" size={11} color={colors.onPrimary} />
          </View>
        ) : null}
      </View>
      <Text style={styles.name} numberOfLines={1}>
        {name}
      </Text>
    </Pressable>
  );
}

const makeStyles = (t: ThemedTokens) =>
  StyleSheet.create({
    card: {
      borderRadius: radius.md,
      overflow: 'hidden',
      borderWidth: 2,
      borderColor: 'transparent',
      backgroundColor: t.colors.surface,
      ...t.elevation.sm,
    },
    cardSelected: { borderColor: t.colors.primary },
    swatch: {
      height: 64,
      flexDirection: 'row',
      alignItems: 'center',
      justifyContent: 'center',
      gap: spacing.sm,
      position: 'relative',
    },
    dot: { width: 20, height: 20, borderRadius: radius.pill },
    bar: { width: 30, height: 12, borderRadius: radius.pill },
    badge: {
      position: 'absolute',
      top: 6,
      right: 6,
      width: 18,
      height: 18,
      borderRadius: radius.pill,
      alignItems: 'center',
      justifyContent: 'center',
    },
    name: {
      paddingVertical: spacing.sm,
      paddingHorizontal: spacing.md,
      backgroundColor: t.colors.surfaceRaised,
      color: t.colors.text,
      fontSize: 13,
      fontFamily: fonts.bodySemi,
    },
  });
