import { useRouter } from 'expo-router';
import { Linking, Pressable, StyleSheet, View } from 'react-native';
import { Button } from '@/components/Button';
import { Icon } from '@/components/Icon';
import { Screen } from '@/components/Screen';
import { Txt } from '@/components/Text';
import { useT } from '@/lib/i18n';
import { fonts, radius, spacing } from '@/theme';
import { useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';

// Helplines shown when the safety bot detects a seeker in distress, and reachable
// any time from Profile > Help & safety. Supportive, never punitive. India-first.
// KIRAN + iCall carry localized labels; AASRA keeps its literal name/detail.
type Helpline = { number: string; name: string; sub: string };

export default function CrisisScreen() {
  const router = useRouter();
  const { t } = useT();
  const styles = useThemedStyles(makeStyles);

  const helplines: Helpline[] = [
    { number: '18005990019', name: t('help.kiran'), sub: t('help.kiranSub') },
    { number: '9152987821', name: t('help.icall'), sub: t('help.icallSub') },
    { number: '9820466726', name: 'AASRA', sub: '24x7 emotional support' },
  ];

  const goBack = () => {
    if (router.canGoBack()) router.back();
    else router.replace('/(app)/home');
  };

  return (
    <Screen gradient>
      <View style={styles.body}>
        <View style={styles.crumb}>
          <Txt style={styles.crumbText}>
            {t('profile.title')} <Txt style={styles.crumbSep}>{'›'}</Txt> {t('profile.helpSafety')}
          </Txt>
        </View>

        <View style={styles.hero}>
          <Txt style={styles.heroEmoji}>{'🫂'}</Txt>
          <Txt variant="title" style={styles.heroTitle}>
            {t('profile.helpSafety')}
          </Txt>
        </View>

        <Txt variant="muted" style={styles.lead}>
          {t('help.lead')}
        </Txt>

        <View style={styles.list}>
          {helplines.map((h) => (
            <Pressable
              key={h.number}
              style={styles.row}
              onPress={() => Linking.openURL(`tel:${h.number}`)}
            >
              <View style={styles.iconChip}>
                <Icon name="call" size={20} color={styles.iconTint.color} />
              </View>
              <View style={styles.rowText}>
                <Txt style={styles.name}>{h.name}</Txt>
                <Txt variant="muted" style={styles.sub}>
                  {h.sub}
                </Txt>
              </View>
              <View style={styles.callPill}>
                <Txt style={styles.callPillText}>{t('help.callAction')}</Txt>
              </View>
            </Pressable>
          ))}
        </View>

        <Txt variant="muted" style={styles.note}>
          {t('crisis.emergency')}
        </Txt>
      </View>

      <Button label={t('help.back')} variant="ghost" onPress={goBack} />
    </Screen>
  );
}

const makeStyles = (t: ThemedTokens) =>
  StyleSheet.create({
    body: { flex: 1, justifyContent: 'center', gap: spacing.md },
    crumb: {
      alignSelf: 'flex-start',
      backgroundColor: t.colors.primarySoft,
      paddingVertical: spacing.xs,
      paddingHorizontal: spacing.md,
      borderRadius: radius.pill,
    },
    crumbText: { color: t.colors.primaryDark, fontFamily: fonts.bodySemi, fontSize: 13 },
    crumbSep: { color: t.colors.textMuted },
    hero: { alignItems: 'center', gap: spacing.sm, marginTop: spacing.md },
    heroEmoji: { fontSize: 44, lineHeight: 52 },
    heroTitle: { textAlign: 'center' },
    lead: { lineHeight: 22, textAlign: 'center' },
    list: { gap: spacing.sm, marginTop: spacing.sm },
    row: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: spacing.md,
      padding: spacing.md,
      borderRadius: radius.lg,
      backgroundColor: t.colors.surface,
      borderWidth: 1,
      borderColor: t.colors.borderSoft,
      ...t.elevation.sm,
    },
    iconChip: {
      width: 44,
      height: 44,
      borderRadius: radius.md,
      backgroundColor: t.colors.primarySoft,
      alignItems: 'center',
      justifyContent: 'center',
    },
    iconTint: { color: t.colors.primary },
    rowText: { flex: 1, gap: 2 },
    name: { color: t.colors.text, fontFamily: fonts.bodySemi, fontSize: 16 },
    sub: { fontSize: 13 },
    callPill: {
      backgroundColor: t.colors.primary,
      paddingVertical: spacing.sm,
      paddingHorizontal: spacing.md,
      borderRadius: radius.pill,
    },
    callPillText: { color: t.colors.onPrimary, fontFamily: fonts.bodySemi, fontSize: 14 },
    note: { marginTop: spacing.lg, textAlign: 'center' },
  });
