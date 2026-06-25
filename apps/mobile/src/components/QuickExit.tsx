import { BackHandler, Platform, Pressable, StyleSheet, Text } from 'react-native';
import { colors, font, radius, spacing } from '@/theme';

/**
 * Safety control: instantly leaves the app. On Android this backgrounds/exits
 * the app so a passer-by sees nothing sensitive.
 */
export function QuickExit() {
  const onPress = () => {
    if (Platform.OS === 'android') {
      BackHandler.exitApp();
    }
  };
  return (
    <Pressable onPress={onPress} style={styles.btn} hitSlop={8}>
      <Text style={styles.label}>Quick exit</Text>
    </Pressable>
  );
}

const styles = StyleSheet.create({
  btn: {
    position: 'absolute',
    top: spacing.sm,
    right: spacing.lg,
    backgroundColor: colors.danger,
    paddingVertical: spacing.xs,
    paddingHorizontal: spacing.md,
    borderRadius: radius.pill,
    zIndex: 100,
  },
  label: { color: colors.text, fontSize: font.small, fontWeight: '700' },
});
