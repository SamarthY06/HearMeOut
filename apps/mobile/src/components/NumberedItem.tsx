import { StyleSheet, Text, View } from 'react-native';
import { fonts, radius, spacing } from '@/theme';
import { useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';

interface Props {
  /** The item's number, shown in the badge. */
  n: number;
  /** The bold lead sentence. */
  title: string;
  /** The muted body text that follows the lead. */
  body: string;
}

/**
 * A numbered guideline or agreement item: a small circular number badge next to
 * a bold lead sentence followed by muted body text. Used for community and
 * listener guideline lists. Mirrors the mockup's numbered rows.
 */
export function NumberedItem({ n, title, body }: Props) {
  const styles = useThemedStyles(makeStyles);
  return (
    <View style={styles.row}>
      <View style={styles.badge}>
        <Text style={styles.badgeText}>{n}</Text>
      </View>
      <Text style={styles.body}>
        <Text style={styles.lead}>{title} </Text>
        {body}
      </Text>
    </View>
  );
}

const makeStyles = (t: ThemedTokens) =>
  StyleSheet.create({
    row: {
      flexDirection: 'row',
      alignItems: 'flex-start',
      gap: spacing.md,
    },
    badge: {
      width: 24,
      height: 24,
      borderRadius: radius.pill,
      backgroundColor: t.colors.primarySoft,
      alignItems: 'center',
      justifyContent: 'center',
    },
    badgeText: { color: t.colors.primaryDark, fontSize: 12, fontFamily: fonts.displayBold },
    body: { flex: 1, color: t.colors.textMuted, fontSize: 14, lineHeight: 21, fontFamily: fonts.body },
    lead: { color: t.colors.text, fontFamily: fonts.bodySemi },
  });
