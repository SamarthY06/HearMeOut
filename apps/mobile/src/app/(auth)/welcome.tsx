import { useRouter } from 'expo-router';
import { StyleSheet, Text, View } from 'react-native';
import { BrandMark, Wordmark } from '@/components/BrandMark';
import { Button } from '@/components/Button';
import { Screen } from '@/components/Screen';
import { useT } from '@/lib/i18n';
import { fonts, spacing } from '@/theme';
import { useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';

// Journey 1, screen 1: Welcome. The mockup's first-run screen: the brand mark +
// wordmark, a serif italic reassurance, and a single Get started CTA into the
// How it works intro.
export default function Welcome() {
  const { t } = useT();
  const styles = useThemedStyles(makeStyles);
  const router = useRouter();
  return (
    <Screen>
      <View style={styles.container}>
        <View style={styles.brand}>
          <BrandMark size={72} />
          <Wordmark size={30} />
          <Text style={styles.tagline}>{t('ob.welcomeTagline')}</Text>
        </View>
        <Button label={t('ob.getStarted')} onPress={() => router.push('/(auth)/how-it-works')} />
      </View>
    </Screen>
  );
}

const makeStyles = (t: ThemedTokens) =>
  StyleSheet.create({
    container: { flex: 1, justifyContent: 'space-between', paddingVertical: spacing.xxl },
    brand: { flex: 1, alignItems: 'center', justifyContent: 'center', gap: spacing.md },
    tagline: {
      fontFamily: fonts.serifItalic,
      fontSize: 19,
      lineHeight: 26,
      color: t.colors.textMuted,
      textAlign: 'center',
      maxWidth: 260,
      marginTop: spacing.xs,
    },
  });
