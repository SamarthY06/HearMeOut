import type { ReactNode } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import { fonts, radius, spacing } from '@/theme';
import { useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';

interface Props {
  /** An emoji string (rendered in the icon chip) or a ready-made node. */
  icon: string | ReactNode;
  title: string;
  subtitle?: string;
}

/**
 * A row with a rounded-square icon chip plus a title and an optional muted
 * subtitle beneath it. Used in "How it works" and agreement summaries. Mirrors
 * the mockup's `.vrow` class. Pass an emoji string or any node for the icon.
 */
export function ValueRow({ icon, title, subtitle }: Props) {
  const styles = useThemedStyles(makeStyles);
  return (
    <View style={styles.row}>
      <View style={styles.iconChip}>
        {typeof icon === 'string' ? <Text style={styles.emoji}>{icon}</Text> : icon}
      </View>
      <View style={styles.textCol}>
        <Text style={styles.title}>{title}</Text>
        {subtitle ? <Text style={styles.subtitle}>{subtitle}</Text> : null}
      </View>
    </View>
  );
}

const makeStyles = (t: ThemedTokens) =>
  StyleSheet.create({
    row: {
      flexDirection: 'row',
      alignItems: 'flex-start',
      gap: spacing.md,
      backgroundColor: t.colors.surface,
      borderWidth: 1,
      borderColor: t.colors.border,
      borderRadius: radius.md,
      padding: spacing.md,
      ...t.elevation.sm,
    },
    iconChip: {
      width: 40,
      height: 40,
      borderRadius: radius.sm,
      backgroundColor: t.colors.primarySoft,
      alignItems: 'center',
      justifyContent: 'center',
    },
    emoji: { fontSize: 18 },
    textCol: { flex: 1, gap: 2 },
    title: { color: t.colors.text, fontSize: 15, fontFamily: fonts.bodySemi },
    subtitle: { color: t.colors.textMuted, fontSize: 13, lineHeight: 18, fontFamily: fonts.body },
  });
