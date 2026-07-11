import { Pressable, StyleSheet, View } from 'react-native';
import { Ionicons } from '@expo/vector-icons';
import * as Haptics from 'expo-haptics';
import { spacing } from '@/theme';
import { useTheme } from '@/theme/ThemeProvider';

interface Props {
  /** Current rating, 0..5. */
  value: number;
  /** Called with the tapped star value (1..5). Omit for a display-only row. */
  onChange?: (v: number) => void;
  size?: number;
  /** When true, the row is not tappable (display only). */
  readOnly?: boolean;
}

/**
 * A 5-star rating input. Filled stars use the honey accent, empty stars use the
 * border color. Tap a star to set the value. Used for post-session feedback.
 */
export function Stars({ value, onChange, size = 32, readOnly = false }: Props) {
  const { colors } = useTheme();
  const interactive = !readOnly && !!onChange;

  const handlePress = (v: number) => {
    Haptics.selectionAsync().catch(() => {});
    onChange?.(v);
  };

  return (
    <View style={styles.row}>
      {[1, 2, 3, 4, 5].map((star) => {
        const filled = star <= value;
        const icon = (
          <Ionicons
            name={filled ? 'star' : 'star-outline'}
            size={size}
            color={filled ? colors.honey : colors.border}
          />
        );
        if (!interactive) {
          return (
            <View key={star} accessibilityRole="image">
              {icon}
            </View>
          );
        }
        return (
          <Pressable
            key={star}
            onPress={() => handlePress(star)}
            hitSlop={6}
            accessibilityRole="button"
          >
            {icon}
          </Pressable>
        );
      })}
    </View>
  );
}

const styles = StyleSheet.create({
  row: { flexDirection: 'row', gap: spacing.sm, alignItems: 'center' },
});
