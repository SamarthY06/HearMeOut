import { Pressable, StyleSheet, Text } from 'react-native';
import { colors, font, fonts, radius, spacing } from '@/theme';

interface Props {
  label: string;
  selected: boolean;
  onPress: () => void;
}

export function Chip({ label, selected, onPress }: Props) {
  return (
    <Pressable
      onPress={onPress}
      style={[styles.chip, selected ? styles.selected : styles.unselected]}
    >
      <Text style={[styles.label, selected && styles.labelSelected]}>{label}</Text>
    </Pressable>
  );
}

const styles = StyleSheet.create({
  chip: {
    paddingVertical: spacing.sm,
    paddingHorizontal: spacing.md,
    borderRadius: radius.pill,
    borderWidth: 1,
  },
  selected: { backgroundColor: colors.primary, borderColor: colors.primary },
  unselected: { backgroundColor: 'transparent', borderColor: colors.border },
  label: { color: colors.textMuted, fontSize: font.small, fontFamily: fonts.bodySemi },
  labelSelected: { color: colors.bg },
});
