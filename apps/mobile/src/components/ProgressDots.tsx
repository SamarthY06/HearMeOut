import { StyleSheet, View } from 'react-native';
import { colors, radius, spacing } from '@/theme';

interface Props {
  total: number;
  current: number; // 0-indexed
}

/** Step indicator for the onboarding wizard. */
export function ProgressDots({ total, current }: Props) {
  return (
    <View style={styles.row}>
      {Array.from({ length: total }).map((_, i) => (
        <View
          key={i}
          style={[styles.dot, i === current ? styles.active : i < current ? styles.done : null]}
        />
      ))}
    </View>
  );
}

const styles = StyleSheet.create({
  row: { flexDirection: 'row', gap: spacing.sm, justifyContent: 'center' },
  dot: {
    width: 8,
    height: 8,
    borderRadius: radius.pill,
    backgroundColor: colors.border,
  },
  active: { width: 24, backgroundColor: colors.primary },
  done: { backgroundColor: colors.primaryDark },
});
