import { StyleSheet, View } from 'react-native';
import { radius, spacing } from '@/theme';
import { useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';

interface Props {
  total: number;
  current: number; // 0-indexed
}

/** Step indicator for the onboarding wizard. */
export function ProgressDots({ total, current }: Props) {
  const styles = useThemedStyles(makeStyles);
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

const makeStyles = (t: ThemedTokens) =>
  StyleSheet.create({
    row: { flexDirection: 'row', gap: spacing.sm, justifyContent: 'center' },
    dot: {
      width: 8,
      height: 8,
      borderRadius: radius.pill,
      backgroundColor: t.colors.border,
    },
    active: { width: 24, backgroundColor: t.colors.primary },
    done: { backgroundColor: t.colors.primaryDark },
  });
