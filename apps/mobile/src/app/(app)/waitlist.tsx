import { useRouter } from 'expo-router';
import { useCallback, useEffect, useState } from 'react';
import { StyleSheet, View } from 'react-native';
import { Button } from '@/components/Button';
import { BreathingOrb } from '@/components/BreathingOrb';
import { Screen } from '@/components/Screen';
import { Txt } from '@/components/Text';
import { api } from '@/lib/api';
import { useT } from '@/lib/i18n';
import { spacing, typography } from '@/theme';
import { useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';

export default function WaitlistScreen() {
  const router = useRouter();
  const { t } = useT();
  const styles = useThemedStyles(makeStyles);
  const [position, setPosition] = useState<number | null>(null);
  const [admitted, setAdmitted] = useState(false);

  const load = useCallback(async () => {
    try {
      const s = await api.waitlistStatus();
      setPosition(s.position);
      setAdmitted(s.admitted);
    } catch {
      /* surfaced as, */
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
            <Txt style={styles.title}>{t('wait.inTitle')}</Txt>
            <Txt variant="muted" style={styles.lead}>
              {t('wait.inLead')}
            </Txt>
            <Button label={t('wait.enter')} onPress={() => router.replace('/(app)/home')} />
          </>
        ) : (
          <>
            <Txt variant="muted">{t('wait.onList')}</Txt>
            <Txt style={styles.position}>#{position ?? '…'}</Txt>
            <Txt variant="muted" style={styles.lead}>
              {t('wait.onListLead')}
            </Txt>
            <View style={styles.actions}>
              <Button
                label={t('wait.skipLine')}
                onPress={() => router.replace('/(app)/home')}
              />
              <Button label={t('common.back')} variant="ghost" onPress={() => router.replace('/(app)/home')} />
            </View>
          </>
        )}
      </View>
    </Screen>
  );
}

const makeStyles = (t: ThemedTokens) => StyleSheet.create({
  center: { flex: 1, alignItems: 'center', justifyContent: 'center', gap: spacing.md },
  title: { ...typography.display, color: t.colors.text, marginTop: spacing.lg },
  position: { ...typography.display, fontSize: 56, lineHeight: 64, color: t.colors.primary },
  lead: { textAlign: 'center', lineHeight: 22, paddingHorizontal: spacing.lg },
  actions: { alignSelf: 'stretch', gap: spacing.sm, marginTop: spacing.lg },
});
