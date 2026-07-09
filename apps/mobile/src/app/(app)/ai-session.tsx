import { useRouter } from 'expo-router';
import { useEffect, useRef, useState } from 'react';
import { Image, Pressable, ScrollView, StyleSheet, View } from 'react-native';
import { appAlert } from '@/components/AppAlert';
import { BreathingOrb } from '@/components/BreathingOrb';
import { Button } from '@/components/Button';
import { QuickExit } from '@/components/QuickExit';
import { Screen } from '@/components/Screen';
import { Txt } from '@/components/Text';
import { api, ApiRequestError } from '@/lib/api';
import { callManager } from '@/lib/call';
import { useT } from '@/lib/i18n';
import { PERSONAS, type PersonaId } from '@/lib/personas';
import { colors, elevation, font, radius, spacing } from '@/theme';

const rupees = (paise: number) => `₹${(paise / 100).toFixed(0)}`;

// AI companion session: the seeker "calls" the AI on the same call infra. A
// persistent banner discloses it's an AI; a live meter shows the running cost
// and the client ticks the backend each minute (which winds the call down when
// the wallet can't cover the next minute).
export default function AISessionScreen() {
  const router = useRouter();
  const { t } = useT();
  const [sessionId, setSessionId] = useState<string | null>(null);
  const [ratePerMin, setRatePerMin] = useState(0);
  const [minutes, setMinutes] = useState(0);
  const [spent, setSpent] = useState(0);
  const [status, setStatus] = useState<'connecting' | 'live' | 'ended'>('connecting');
  // Chosen companion. Null = show the chooser first (don't auto-start).
  const [persona, setPersona] = useState<PersonaId | null>(null);
  const minuteRef = useRef(0);

  // Start the AI session + join the LiveKit room (the agent is the AI participant).
  // Waits until the user has chosen a companion.
  useEffect(() => {
    if (!persona) return;
    let active = true;
    (async () => {
      try {
        const s = await api.aiStart(persona);
        if (!active) return;
        setSessionId(s.session_id);
        setRatePerMin(s.rate_paise_per_min);
        const token = await api.callToken(s.session_id);
        await callManager.start(token, {
          onConnected: () => setStatus('live'),
          onDisconnected: () => setStatus('ended'),
        });
        setStatus('live');
      } catch (e) {
        if (e instanceof ApiRequestError && e.code === 'insufficient_balance') {
          appAlert('Top up to talk', 'Add a little credit to talk with the AI companion.', [
            { text: 'OK', onPress: () => router.replace({ pathname: '/(app)/wallet', params: { returnTo: 'ai' } }) },
          ]);
          return;
        }
        if (e instanceof ApiRequestError && e.code === 'ai_disabled') {
          appAlert('Not available', 'The AI companion is unavailable right now.', [
            { text: 'OK', onPress: () => router.back() },
          ]);
          return;
        }
        appAlert('Could not start', e instanceof Error ? e.message : 'Try again', [
          { text: 'OK', onPress: () => router.back() },
        ]);
      }
    })();
    return () => {
      active = false;
    };
  }, [router, persona]);

  // Per-minute meter: tick the backend; wind down on insufficient balance.
  useEffect(() => {
    if (status !== 'live' || !sessionId) return;
    const tick = async () => {
      try {
        const r = await api.aiTick(sessionId, minuteRef.current);
        setMinutes(minuteRef.current + 1);
        setSpent((minuteRef.current + 1) * ratePerMin);
        minuteRef.current += 1;
        if (!r.continue) {
          appAlert('Low balance', "You're low on credit, top up to keep talking.");
        }
      } catch (e) {
        if (e instanceof ApiRequestError && e.code === 'insufficient_balance') {
          await end('Out of credit. Top up to talk again.');
        }
      }
    };
    const id = setInterval(tick, 60_000);
    return () => clearInterval(id);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [status, sessionId, ratePerMin]);

  const end = async (msg?: string) => {
    setStatus('ended');
    try {
      await callManager.stop();
      if (sessionId) await api.aiStop(sessionId);
    } catch {
      /* best-effort */
    }
    if (msg) appAlert('Session ended', msg);
    router.replace('/(app)/home');
  };

  // Companion chooser: shown before the session starts.
  if (!persona) {
    return (
      <Screen gradient>
        <QuickExit />
        <Txt variant="heading" style={styles.chooseTitle}>
          Meet your companion
        </Txt>
        <Txt variant="muted" style={styles.chooseSub}>
          An AI who listens any time, and remembers your past talks.
        </Txt>
        <ScrollView
          contentContainerStyle={styles.chooser}
          showsVerticalScrollIndicator={false}
        >
          {PERSONAS.map((p) => (
            <Pressable key={p.id} style={styles.pcard} onPress={() => setPersona(p.id)}>
              <Image source={p.image} style={styles.pimg} />
              <View style={styles.pinfo}>
                <View style={styles.pnameRow}>
                  <Txt variant="heading" style={styles.pname}>
                    {p.name}
                  </Txt>
                  <Txt variant="muted" style={styles.page}>
                    {p.age}
                  </Txt>
                </View>
                <Txt style={styles.ptag}>{p.tagline}</Txt>
                <Txt variant="muted" style={styles.pabout}>
                  {p.about}
                </Txt>
                <View style={styles.pmeta}>
                  <Txt style={styles.pmetaLabel}>Best for</Txt>
                  <Txt variant="muted" style={styles.pmetaVal}>
                    {p.bestFor}
                  </Txt>
                </View>
                <View style={styles.pmeta}>
                  <Txt style={styles.pmetaLabel}>Feels like</Txt>
                  <Txt variant="muted" style={styles.pmetaVal}>
                    {p.vibe}
                  </Txt>
                </View>
                <Button label={`Start talking with ${p.name}`} onPress={() => setPersona(p.id)} style={styles.pcta} />
              </View>
            </Pressable>
          ))}
          <Button label="Back" variant="ghost" onPress={() => router.back()} style={styles.pback} />
        </ScrollView>
      </Screen>
    );
  }

  return (
    <Screen gradient>
      <QuickExit />
      <View style={styles.banner}>
        <Txt style={styles.bannerText}>{t('ai.disclosure')}</Txt>
      </View>

      <View style={styles.center}>
        <BreathingOrb />
        <Txt variant="heading" style={styles.title}>
          {status === 'connecting' ? 'Connecting…' : status === 'live' ? t('ai.title') : 'Ended'}
        </Txt>
        <Txt variant="muted" style={styles.sub}>
          {t('ai.sub')}
        </Txt>

        <View style={styles.meter}>
          <Txt variant="muted">Time</Txt>
          <Txt style={styles.meterValue}>{minutes} min</Txt>
          <Txt variant="muted">Spent</Txt>
          <Txt style={styles.meterValue}>{rupees(spent)}</Txt>
          <Txt variant="muted">{rupees(ratePerMin)}/min</Txt>
        </View>
      </View>

      <View style={styles.actions}>
        <Button label={t('ai.findHuman')} variant="secondary" onPress={() => router.replace('/(app)/home')} />
        <Button label={t('common.end')} variant="danger" onPress={() => end()} />
      </View>
    </Screen>
  );
}

const styles = StyleSheet.create({
  banner: {
    backgroundColor: colors.primarySoft,
    borderRadius: radius.md,
    padding: spacing.sm,
    marginTop: spacing.sm,
  },
  bannerText: { color: colors.primary, textAlign: 'center', fontSize: font.small, fontWeight: '700' },
  center: { flex: 1, alignItems: 'center', justifyContent: 'center', gap: spacing.sm },
  title: { marginTop: spacing.lg },
  sub: { textAlign: 'center' },
  meter: {
    flexDirection: 'row',
    flexWrap: 'wrap',
    alignItems: 'center',
    justifyContent: 'center',
    gap: spacing.sm,
    marginTop: spacing.lg,
  },
  meterValue: { fontWeight: '800', fontSize: font.body },
  actions: { gap: spacing.sm, paddingBottom: spacing.lg },
  chooseTitle: { marginTop: spacing.md },
  chooseSub: { marginTop: spacing.xs, marginBottom: spacing.md },
  chooser: { gap: spacing.lg, paddingBottom: spacing.xl },
  pcard: {
    backgroundColor: colors.surface,
    borderRadius: radius.xl,
    borderWidth: 1,
    borderColor: colors.border,
    overflow: 'hidden',
    ...elevation.md,
  },
  pimg: { width: '100%', height: 190, resizeMode: 'cover' },
  pinfo: { padding: spacing.lg, gap: spacing.xs },
  pnameRow: { flexDirection: 'row', alignItems: 'baseline', gap: spacing.sm },
  pname: {},
  page: { fontSize: font.body },
  ptag: { color: colors.primary, fontFamily: 'Inter_600SemiBold', marginTop: -2 },
  pabout: { lineHeight: 21, marginTop: spacing.xs },
  pmeta: { flexDirection: 'row', gap: spacing.sm, marginTop: spacing.xs },
  pmetaLabel: { color: colors.text, fontFamily: 'Inter_600SemiBold', width: 74, fontSize: font.small },
  pmetaVal: { flex: 1, fontSize: font.small, lineHeight: 18 },
  pcta: { marginTop: spacing.md },
  pback: { marginTop: spacing.sm },
});
