import { useRouter } from 'expo-router';
import { useCallback, useEffect, useState } from 'react';
import { StyleSheet, View } from 'react-native';
import { Button } from '@/components/Button';
import { BreathingOrb } from '@/components/BreathingOrb';
import { Screen } from '@/components/Screen';
import { Txt } from '@/components/Text';
import { api } from '@/lib/api';
import { colors, spacing, typography } from '@/theme';

export default function WaitlistScreen() {
  const router = useRouter();
  const [position, setPosition] = useState<number | null>(null);
  const [admitted, setAdmitted] = useState(false);

  const load = useCallback(async () => {
    try {
      const s = await api.waitlistStatus();
      setPosition(s.position);
      setAdmitted(s.admitted);
    } catch {
      /* surfaced as — */
    }
  }, []);
  useEffect(() => {
    void load();
  }, [load]);

  // Poll while waiting so admission appears without a manual refresh.
  useEffect(() => {
    if (admitted) return;
    const t = setInterval(load, 5000);
    return () => clearInterval(t);
  }, [admitted, load]);

  return (
    <Screen gradient>
      <View style={styles.center}>
        <BreathingOrb size={130} />
        {admitted ? (
          <>
            <Txt style={styles.title}>You&apos;re in</Txt>
            <Txt variant="muted" style={styles.lead}>
              Thanks for waiting. You can start a session now.
            </Txt>
            <Button label="Enter Hear Me Out" onPress={() => router.replace('/(app)/home')} />
          </>
        ) : (
          <>
            <Txt variant="muted">You&apos;re on the waitlist</Txt>
            <Txt style={styles.position}>#{position ?? '…'}</Txt>
            <Txt variant="muted" style={styles.lead}>
              We open seats in small batches so every seeker gets a kind listener quickly. We&apos;ll
              let you in soon.
            </Txt>
            <View style={styles.actions}>
              <Button
                label="Skip the line — become a listener"
                onPress={() => router.replace('/(app)/home')}
              />
              <Button label="Back" variant="ghost" onPress={() => router.replace('/(app)/home')} />
            </View>
          </>
        )}
      </View>
    </Screen>
  );
}

const styles = StyleSheet.create({
  center: { flex: 1, alignItems: 'center', justifyContent: 'center', gap: spacing.md },
  title: { ...typography.display, color: colors.text, marginTop: spacing.lg },
  position: { ...typography.display, fontSize: 56, lineHeight: 64, color: colors.primary },
  lead: { textAlign: 'center', lineHeight: 22, paddingHorizontal: spacing.lg },
  actions: { alignSelf: 'stretch', gap: spacing.sm, marginTop: spacing.lg },
});
