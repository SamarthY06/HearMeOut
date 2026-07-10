import { Pressable, StyleSheet, Text } from 'react-native';
import { font, fonts, radius, spacing } from '@/theme';
import { useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';

interface Props {
  label: string;
  selected: boolean;
  onPress: () => void;
}

export function Chip({ label, selected, onPress }: Props) {
  const styles = useThemedStyles(makeStyles);
  return (
    <Pressable
      onPress={onPress}
      style={[styles.chip, selected ? styles.selected : styles.unselected]}
    >
      <Text style={[styles.label, selected && styles.labelSelected]}>{label}</Text>
    </Pressable>
  );
}

const makeStyles = (t: ThemedTokens) =>
  StyleSheet.create({
    chip: {
      paddingVertical: spacing.sm,
      paddingHorizontal: spacing.md,
      borderRadius: radius.pill,
      borderWidth: 1,
    },
    selected: { backgroundColor: t.colors.primary, borderColor: t.colors.primary },
    unselected: { backgroundColor: 'transparent', borderColor: t.colors.border },
    label: { color: t.colors.textMuted, fontSize: font.small, fontFamily: fonts.bodySemi },
    labelSelected: { color: t.colors.bg },
  });
