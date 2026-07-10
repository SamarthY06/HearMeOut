import type { ReactNode } from 'react';
import { Pressable, StyleSheet, View, type ViewStyle } from 'react-native';
import { radius, spacing } from '@/theme';
import { useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';

interface Props {
  children: ReactNode;
  onPress?: () => void;
  selected?: boolean;
  style?: ViewStyle;
}

/** A surface container used for listener cards and grouped content. */
export function Card({ children, onPress, selected, style }: Props) {
  const styles = useThemedStyles(makeStyles);
  if (onPress) {
    return (
      <Pressable
        onPress={onPress}
        style={({ pressed }) => [
          styles.card,
          selected && styles.selected,
          pressed && styles.pressed,
          style,
        ]}
      >
        {children}
      </Pressable>
    );
  }
  return <View style={[styles.card, selected && styles.selected, style]}>{children}</View>;
}

const makeStyles = (t: ThemedTokens) =>
  StyleSheet.create({
    card: {
      backgroundColor: t.colors.surface,
      borderRadius: radius.md,
      borderWidth: 1,
      borderColor: t.colors.border,
      padding: spacing.md,
      gap: spacing.sm,
    },
    selected: { borderColor: t.colors.primary, backgroundColor: t.colors.surfaceAlt },
    pressed: { opacity: 0.85 },
  });
