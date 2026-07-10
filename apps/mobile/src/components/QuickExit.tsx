import { BackHandler, Platform, Pressable, StyleSheet, Text } from 'react-native';
import { font, radius, spacing } from '@/theme';
import { useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';

/**
 * Safety control: instantly leaves the app. On Android this backgrounds/exits
 * the app so a passer-by sees nothing sensitive.
 */
export function QuickExit() {
  const styles = useThemedStyles(makeStyles);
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

const makeStyles = (t: ThemedTokens) => StyleSheet.create({
  btn: {
    position: 'absolute',
    top: spacing.sm,
    right: spacing.lg,
    backgroundColor: t.colors.danger,
    paddingVertical: spacing.xs,
    paddingHorizontal: spacing.md,
    borderRadius: radius.pill,
    zIndex: 100,
  },
  label: { color: t.colors.text, fontSize: font.small, fontWeight: '700' },
});
