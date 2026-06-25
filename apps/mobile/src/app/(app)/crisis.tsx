import { useRouter } from 'expo-router';
import { Linking, Pressable, StyleSheet, View } from 'react-native';
import { Button } from '@/components/Button';
import { Screen } from '@/components/Screen';
import { Txt } from '@/components/Text';
import { colors, radius, spacing } from '@/theme';

// Helplines shown when the safety bot detects a seeker in distress. These are
// supportive, never punitive. India-focused for the first release.
const HELPLINES = [
  { name: 'KIRAN (Govt. of India)', detail: '24x7, 13 languages', number: '18005990019' },
  { name: 'iCall (TISS)', detail: 'Mon-Sat, 8am-10pm', number: '9152987821' },
  { name: 'AASRA', detail: '24x7 emotional support', number: '9820466726' },
];

export default function CrisisScreen() {
  const router = useRouter();
  return (
    <Screen>
      <View style={styles.body}>
        <Txt variant="title">You&apos;re not alone</Txt>
        <Txt variant="muted" style={styles.lead}>
          It sounds like you&apos;re going through something really painful right now. You matter,
          and people are ready to help you this moment - free and confidential.
        </Txt>

        <View style={styles.list}>
          {HELPLINES.map((h) => (
            <Pressable
              key={h.number}
              style={styles.card}
              onPress={() => Linking.openURL(`tel:${h.number}`)}
            >
              <Txt variant="body" style={styles.name}>
                {h.name}
              </Txt>
              <Txt variant="muted" style={styles.detail}>
                {h.detail}
              </Txt>
              <Txt style={styles.number}>{formatNumber(h.number)}</Txt>
            </Pressable>
          ))}
        </View>

        <Txt variant="muted" style={styles.note}>
          If you are in immediate danger, call your local emergency number.
        </Txt>
      </View>

      <Button label="Back to safety" variant="ghost" onPress={() => router.replace('/(app)/home')} />
    </Screen>
  );
}

function formatNumber(n: string): string {
  if (n.length === 11 && n.startsWith('1800')) return `${n.slice(0, 4)}-${n.slice(4, 7)}-${n.slice(7)}`;
  return n;
}

const styles = StyleSheet.create({
  body: { flex: 1, justifyContent: 'center', gap: spacing.md },
  lead: { lineHeight: 22 },
  list: { gap: spacing.md, marginTop: spacing.md },
  card: {
    padding: spacing.md,
    borderRadius: radius.md,
    backgroundColor: colors.surface,
    borderWidth: 1,
    borderColor: colors.primary,
  },
  name: { fontWeight: '700' },
  detail: { marginTop: spacing.xs },
  number: { color: colors.primary, fontWeight: '700', fontSize: 20, marginTop: spacing.sm },
  note: { marginTop: spacing.lg, textAlign: 'center' },
});
