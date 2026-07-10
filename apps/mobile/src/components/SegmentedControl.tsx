import { Pressable, StyleSheet, Text, View } from 'react-native';
import { font, radius, spacing } from '@/theme';
import { useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';

export interface Segment<T extends string> {
  value: T;
  label: string;
}

interface Props<T extends string> {
  segments: Segment<T>[];
  value: T;
  onChange: (value: T) => void;
}

/** A pill-style two-or-more option switch (e.g. seeker / listener mode). */
export function SegmentedControl<T extends string>({ segments, value, onChange }: Props<T>) {
  const styles = useThemedStyles(makeStyles);
  return (
    <View style={styles.track}>
      {segments.map((s) => {
        const selected = s.value === value;
        return (
          <Pressable
            key={s.value}
            onPress={() => onChange(s.value)}
            style={[styles.segment, selected && styles.segmentSelected]}
          >
            <Text style={[styles.label, selected && styles.labelSelected]}>{s.label}</Text>
          </Pressable>
        );
      })}
    </View>
  );
}

const makeStyles = (t: ThemedTokens) =>
  StyleSheet.create({
    track: {
      flexDirection: 'row',
      backgroundColor: t.colors.surface,
      borderRadius: radius.pill,
      borderWidth: 1,
      borderColor: t.colors.border,
      padding: spacing.xs,
      gap: spacing.xs,
    },
    segment: {
      flex: 1,
      paddingVertical: spacing.sm + 2,
      alignItems: 'center',
      borderRadius: radius.pill,
    },
    segmentSelected: { backgroundColor: t.colors.primary },
    label: { color: t.colors.textMuted, fontSize: font.body, fontWeight: '700' },
    labelSelected: { color: t.colors.bg },
  });
