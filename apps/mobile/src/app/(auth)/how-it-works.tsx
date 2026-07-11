import { useRouter } from 'expo-router';
import { StyleSheet, Text, View } from 'react-native';
import { Button } from '@/components/Button';
import { Screen } from '@/components/Screen';
import { Txt } from '@/components/Text';
import { ValueRow } from '@/components/ValueRow';
import { useT } from '@/lib/i18n';
import { fonts, radius, spacing } from '@/theme';
import { useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';

// Journey 1, screen 2: How it works. A calm three-point intro (human listeners,
// an instant companion, always anonymous) before sign in.
export default function HowItWorks() {
  const { t } = useT();
  const styles = useThemedStyles(makeStyles);
  const router = useRouter();
  return (
    <Screen>
      <View style={styles.container}>
        <View style={styles.body}>
          <View style={styles.pill}>
            <Text style={styles.pillText}>{t('ob.howEyebrow')}</Text>
          </View>
          <Txt variant="title" style={styles.title}>
            {t('ob.howTitle')}
          </Txt>
          <View style={styles.rows}>
            <ValueRow icon="🧑‍🤝‍🧑" title={t('ob.howRealTitle')} subtitle={t('ob.howRealBody')} />
            <ValueRow icon="✨" title={t('ob.howCompanionTitle')} subtitle={t('ob.howCompanionBody')} />
            <ValueRow icon="🕶️" title={t('ob.howAnonTitle')} subtitle={t('ob.howAnonBody')} />
          </View>
        </View>
        <Button label={t('common.continue')} onPress={() => router.push('/(auth)/sign-in')} />
      </View>
    </Screen>
  );
}

const makeStyles = (t: ThemedTokens) =>
  StyleSheet.create({
    container: { flex: 1, justifyContent: 'space-between', paddingVertical: spacing.xl },
    body: { flex: 1, justifyContent: 'center', gap: spacing.lg },
    pill: {
      alignSelf: 'flex-start',
      backgroundColor: t.colors.primarySoft,
      borderRadius: radius.pill,
      paddingHorizontal: spacing.md,
      paddingVertical: 6,
    },
    pillText: {
      color: t.colors.primaryDark,
      fontFamily: fonts.bodySemi,
      fontSize: 12,
      letterSpacing: 0.6,
      textTransform: 'uppercase',
    },
    title: { marginBottom: spacing.xs },
    rows: { gap: spacing.md },
  });
