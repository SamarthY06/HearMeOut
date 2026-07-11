import { useLocalSearchParams, useRouter } from 'expo-router';
import { Pressable, ScrollView, StyleSheet, Text } from 'react-native';
import { LinearGradient } from 'expo-linear-gradient';
import { Icon } from '@/components/Icon';
import { NumberedItem } from '@/components/NumberedItem';
import { Screen } from '@/components/Screen';
import { useT } from '@/lib/i18n';
import { fonts, spacing } from '@/theme';
import { useTheme, useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';

// Journey 8: the full guideline / agreement text, read-only. Reached from the
// "Read the full guidelines" links in onboarding and from Profile > Guidelines.
// Acceptance itself happens on the dedicated agreement / responsibilities steps;
// this screen is for reading and re-reading anytime.
type GuideType = 'community' | 'seeker' | 'listener';

const CONFIG: Record<GuideType, { emoji: string; prefix: string; count: number; titleKey: string; subKey: string }> = {
  community: { emoji: '🤝', prefix: 'guide.comm', count: 6, titleKey: 'guide.commTitle', subKey: 'guide.commSub' },
  seeker: { emoji: '💚', prefix: 'guide.seeker', count: 5, titleKey: 'guide.seekerTitle', subKey: 'guide.seekerSub' },
  listener: { emoji: '🕊️', prefix: 'guide.listener', count: 6, titleKey: 'guide.listenerTitle', subKey: 'guide.listenerSub' },
};

export default function Guidelines() {
  const { t } = useT();
  const { gradients } = useTheme();
  const styles = useThemedStyles(makeStyles);
  const router = useRouter();
  const { type } = useLocalSearchParams<{ type: string }>();
  const cfg = CONFIG[(type as GuideType) in CONFIG ? (type as GuideType) : 'community'];

  return (
    <Screen padded={false}>
      <LinearGradient colors={gradients.primary} start={{ x: 0, y: 0 }} end={{ x: 1, y: 1 }} style={styles.header}>
        <Pressable onPress={() => router.back()} hitSlop={12} style={styles.back}>
          <Icon name="chevron-back" size={26} color="#fff" />
        </Pressable>
        <Text style={styles.emoji}>{cfg.emoji}</Text>
        <Text style={styles.headerTitle}>{t(cfg.titleKey)}</Text>
        <Text style={styles.headerSub}>{t(cfg.subKey)}</Text>
      </LinearGradient>
      <ScrollView contentContainerStyle={styles.list}>
        {Array.from({ length: cfg.count }, (_, i) => i + 1).map((n) => (
          <NumberedItem key={n} n={n} title={t(`${cfg.prefix}${n}Title`)} body={t(`${cfg.prefix}${n}Body`)} />
        ))}
      </ScrollView>
    </Screen>
  );
}

const makeStyles = (t: ThemedTokens) =>
  StyleSheet.create({
    header: {
      paddingTop: spacing.xxl,
      paddingBottom: spacing.lg,
      paddingHorizontal: spacing.lg,
      gap: spacing.xs,
    },
    back: { alignSelf: 'flex-start' },
    emoji: { fontSize: 34, marginTop: spacing.sm },
    headerTitle: { fontFamily: fonts.serifSemi, fontSize: 26, color: '#fff' },
    headerSub: { fontFamily: fonts.body, fontSize: 14, color: 'rgba(255,255,255,0.85)' },
    list: { padding: spacing.lg, gap: spacing.lg },
  });
