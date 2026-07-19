import { useLocalSearchParams, useRouter } from 'expo-router';
import { useEffect, useRef, useState } from 'react';
import { Image, Pressable, ScrollView, StyleSheet, Text, View } from 'react-native';
import { LinearGradient } from 'expo-linear-gradient';
import { appAlert } from '@/components/AppAlert';
import { AudioWaveform } from '@/components/AudioWaveform';
import { Button } from '@/components/Button';
import { Screen } from '@/components/Screen';
import { Txt } from '@/components/Text';
import { api, ApiRequestError } from '@/lib/api';
import { callManager } from '@/lib/call';
import { useT } from '@/lib/i18n';
import { PERSONAS, personaById, personaCopy, type PersonaId } from '@/lib/personas';
import { font, fonts, radius, spacing } from '@/theme';
import { useTheme, useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';

const rupees = (paise: number) => `₹${(paise / 100).toFixed(0)}`;

// Elapsed seconds -> "MM:SS".
const mmss = (sec: number) =>
  `${String(Math.floor(sec / 60)).padStart(2, '0')}:${String(sec % 60).padStart(2, '0')}`;

function isPersonaId(v: unknown): v is PersonaId {
  return v === 'ava' || v === 'arjun';
}

// AI companion session (Journey 3). A persistent banner discloses it's an AI; a
// live meter shows the running cost. The client ticks the backend each minute
// (which winds the call down when the wallet can't cover the next minute). The
// metered billing flow (aiStart -> per-minute aiTick -> aiStop, idempotent minute
// indexing) is preserved exactly; this is a restyle to the cream+green mockups.
export default function AISessionScreen() {
  const router = useRouter();
  const { t, lang } = useT();
  const { gradients } = useTheme();
  const styles = useThemedStyles(makeStyles);
  const params = useLocalSearchParams<{ persona?: string; conversation_id?: string }>();
  // A persona deep-linked from "People" (Resume) shows the memory pre-call card
  // before starting. Absent -> the chooser.
  const resumePersona = isPersonaId(params.persona) ? params.persona : null;
  // A conversation_id param means we are returning from a top-up to RESUME the
  // SAME thread (round-trip from insufficient-balance). We hand it to aiStart so
  // the backend reloads the transcript and the agent continues where it paused.
  const resumeConvId =
    typeof params.conversation_id === 'string' && params.conversation_id
      ? params.conversation_id
      : null;

  const [sessionId, setSessionId] = useState<string | null>(null);
  const [ratePerMin, setRatePerMin] = useState(0);
  // Cost so far, accumulated from each tick's charged_paise (source of truth for
  // the live meter's rupees). Elapsed seconds drives the MM:SS readout.
  const [spentPaise, setSpentPaise] = useState(0);
  const [elapsedSec, setElapsedSec] = useState(0);
  const [status, setStatus] = useState<'connecting' | 'live' | 'ended'>('connecting');
  const [muted, setMuted] = useState(false);
  // AI globally off (config disabled or a 503 on start): a calm, safe state.
  const [aiOff, setAiOff] = useState(false);
  // The companion whose live session is starting/running. Null = pre-call. When
  // we arrive to resume (persona + conversation_id params), skip the pre-call
  // card and go straight back into the same thread.
  const [active, setActive] = useState<PersonaId | null>(
    resumeConvId && resumePersona ? resumePersona : null,
  );
  // Ran out of credit mid-call: the LiveKit room is closed but the thread is
  // retained (conversationIdRef). Shows the calm "top up to continue" overlay.
  const [paused, setPaused] = useState(false);
  // Backend conversation thread id. Seeded from the resume param (so the first
  // aiStart resumes), then overwritten with each start/pause response. Source of
  // truth for the top-up round-trip.
  const conversationIdRef = useRef<string | null>(resumeConvId);
  // Guards a second aiStart for the same chosen persona (idempotent resume).
  const startedRef = useRef(false);
  const minuteRef = useRef(0);
  // Latest session id, readable from the empty-dep unmount cleanup (which can't
  // see the newest sessionId state). Guards a single teardown so hardware back
  // (unmount) and the on-screen X can't double-stop / double-charge.
  const sessionIdRef = useRef<string | null>(null);
  const endedRef = useRef(false);

  // Know up front whether the companion is available so we can show a calm
  // "not available" state instead of letting a tap fail. Best-effort: if the
  // config call itself fails we let aiStart surface the real error.
  useEffect(() => {
    let alive = true;
    api
      .aiConfig()
      .then((c) => {
        if (!alive) return;
        if (c.rate_paise_per_min) setRatePerMin(c.rate_paise_per_min);
        if (!c.enabled) setAiOff(true);
      })
      .catch(() => {});
    return () => {
      alive = false;
    };
  }, []);

  // Send the paywall the numbers from the 402 (falls back to the known rate /
  // zero balance) and remember to return here after top-up.
  const goInsufficient = (personaName: string, err: ApiRequestError) => {
    router.push({
      pathname: '/(app)/insufficient-balance',
      params: {
        context: 'companion',
        name: personaName,
        required_paise: String(err.requiredPaise ?? ratePerMin),
        balance_paise: String(err.balancePaise ?? 0),
        return_to: 'ai',
        ...(active ? { persona: active } : {}),
      },
    });
  };

  // Send the user to top up, then RESUME this same thread. Unlike goInsufficient
  // (a start-time 402, no thread yet), this carries the conversation_id so
  // insufficient-balance replaces back into ai-session with it after a confirmed
  // credit and the agent picks up the paused conversation.
  const goResumeTopUp = () => {
    if (!active) return;
    router.push({
      pathname: '/(app)/insufficient-balance',
      params: {
        context: 'ai',
        name: personaById(active).name,
        required_paise: String(ratePerMin || 0),
        balance_paise: '0',
        return_to: 'ai',
        persona: active,
        ...(conversationIdRef.current ? { conversation_id: conversationIdRef.current } : {}),
      },
    });
  };

  // Start the AI session + join the LiveKit room (the agent is the AI
  // participant). Runs once a companion has been chosen (active set).
  useEffect(() => {
    if (!active) return;
    if (startedRef.current) return; // idempotent: one aiStart per chosen persona
    startedRef.current = true;
    let alive = true;
    setStatus('connecting');
    setSpentPaise(0);
    setElapsedSec(0);
    minuteRef.current = 0;
    (async () => {
      try {
        // conversationIdRef seeded from the resume param -> backend resumes that
        // thread; null -> a fresh conversation. Either way we keep the id it
        // returns for a later top-up round-trip.
        const s = await api.aiStart(active, lang, conversationIdRef.current ?? undefined);
        if (!alive) return;
        sessionIdRef.current = s.session_id;
        conversationIdRef.current = s.conversation_id;
        setSessionId(s.session_id);
        setRatePerMin(s.rate_paise_per_min);
        const token = await api.callToken(s.session_id);
        await callManager.start(token, {
          onConnected: () => setStatus('live'),
          onDisconnected: () => setStatus('ended'),
        });
        if (!alive) return;
        setStatus('live');
      } catch (e) {
        if (!alive) return;
        // A failed start clears the guard so re-picking a persona can start again.
        startedRef.current = false;
        if (e instanceof ApiRequestError && e.code === 'seeker_agreement_required') {
          setActive(null);
          router.push('/(onboard)/agreement');
          return;
        }
        if (e instanceof ApiRequestError && e.code === 'insufficient_balance') {
          setActive(null);
          goInsufficient(personaById(active).name, e);
          return;
        }
        if (e instanceof ApiRequestError && e.code === 'ai_disabled') {
          setActive(null);
          setAiOff(true);
          return;
        }
        appAlert(t('ai.couldNotStart'), e instanceof Error ? e.message : t('common.retry'), [
          { text: t('common.ok'), onPress: () => setActive(null) },
        ]);
      }
    })();
    return () => {
      alive = false;
    };
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [active, lang]);

  // Elapsed-time ticker (drives the MM:SS meter) while the call is live.
  useEffect(() => {
    if (status !== 'live') return;
    const id = setInterval(() => setElapsedSec((s) => s + 1), 1000);
    return () => clearInterval(id);
  }, [status]);

  // Per-minute billing meter: tick the backend, accumulate the charged paise,
  // and wind the call down when the wallet can't cover the next minute. Minute
  // indexing stays idempotent via minuteRef.
  useEffect(() => {
    if (status !== 'live' || !sessionId) return;
    const tick = async () => {
      try {
        const r = await api.aiTick(sessionId, minuteRef.current);
        minuteRef.current += 1;
        setSpentPaise((p) => p + r.charged_paise);
        // Ran out of credit: the backend ended the session with a resume marker
        // and handed back the thread id. PAUSE (don't summarise-and-forget) so
        // the user can top up and continue the same conversation.
        if (r.paused) {
          if (r.conversation_id) conversationIdRef.current = r.conversation_id;
          await pauseCall();
          return;
        }
        if (!r.continue) appAlert(t('ai.lowBalance'), t('ai.lowBalanceBody'));
      } catch (e) {
        // A minute we cannot afford may 402 instead of returning paused; treat it
        // the same and resume with the conversation_id we already hold.
        if (e instanceof ApiRequestError && e.code === 'insufficient_balance') {
          await pauseCall();
        }
      }
    };
    const id = setInterval(tick, 60_000);
    return () => clearInterval(id);
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, [status, sessionId, ratePerMin]);

  // Ran out of credit mid-call: close the LiveKit room/mic cleanly but KEEP the
  // conversation thread (conversationIdRef) for resume. The server already ended
  // the session with a resume marker, so we do NOT aiStop here; endedRef is set
  // so the unmount cleanup / Leave path won't tear the session down again.
  const pauseCall = async () => {
    if (endedRef.current) return;
    endedRef.current = true;
    setStatus('ended');
    try {
      await callManager.stop();
    } catch {
      /* best-effort */
    }
    setPaused(true);
  };

  const stopCall = async () => {
    if (endedRef.current) return; // already torn down (e.g. by unmount cleanup)
    endedRef.current = true;
    setStatus('ended');
    try {
      await callManager.stop();
      if (sessionIdRef.current) await api.aiStop(sessionIdRef.current);
    } catch {
      /* best-effort */
    }
  };

  // Guaranteed teardown when the screen unmounts for ANY reason, including the
  // Android hardware back button (which never runs end()/stopCall). Without
  // this, the LiveKit room stays connected (mic hot in the background) and
  // aiStop is never sent (server session + billing stay open). Mirrors the call
  // effect in session/[id].tsx. endedRef guards against double-stop/charge if
  // the on-screen X already tore down.
  useEffect(() => {
    return () => {
      if (endedRef.current) return;
      endedRef.current = true;
      void callManager.stop();
      if (sessionIdRef.current) void api.aiStop(sessionIdRef.current);
    };
  }, []);

  const end = async () => {
    await stopCall();
    router.replace('/(app)/home');
  };

  const toggleMute = () => {
    const next = !muted;
    setMuted(next);
    callManager.setMuted(next).catch(() => {});
  };

  // --- AI unavailable: a calm, themed safe state (never a redbox). ------------
  if (aiOff) {
    return (
      <Screen gradient>
        <View style={styles.stateWrap}>
          <View style={styles.stateBadge}>
            <Text style={styles.stateEmoji}>🌙</Text>
          </View>
          <Txt variant="title" style={styles.stateTitle}>
            {t('ai.notAvailable')}
          </Txt>
          <Txt variant="muted" style={styles.stateBody}>
            {t('ai.notAvailableBody')}
          </Txt>
          <Button
            label={t('common.back')}
            variant="ghost"
            onPress={() => router.back()}
            style={styles.stateBtn}
          />
        </View>
      </Screen>
    );
  }

  // --- Resume with memory (frame 6): pre-call state when deep-linked from -----
  // People. The client has no memory quote, so we show the generic resume line
  // rather than fabricating a recalled sentence.
  if (!active && resumePersona) {
    const p = personaById(resumePersona);
    return (
      <Screen padded gradient={false}>
        <LinearGradient colors={gradients.card} style={StyleSheet.absoluteFill} />
        <View style={styles.callWrap}>
          <View style={styles.center}>
            <View style={styles.portraitRing}>
              <Image source={p.image} style={styles.portrait} />
            </View>
            <Txt variant="title" style={styles.callName}>
              {t('ai.remembers', { name: p.name })}
            </Txt>
            <Txt variant="muted" style={styles.resumeLine}>
              {t('ai.resumeLine')}
            </Txt>
          </View>
          <View style={styles.callActions}>
            <Button label={t('ai.continueTalking')} onPress={() => setActive(resumePersona)} />
            <Button label={t('common.back')} variant="ghost" onPress={() => router.back()} />
          </View>
        </View>
      </Screen>
    );
  }

  // --- Companion chooser (frame 3): a card per persona. ----------------------
  if (!active) {
    return (
      <Screen gradient>
        <Txt variant="heading" style={styles.chooseTitle}>
          {t('ai.meet')}
        </Txt>
        <Txt variant="muted" style={styles.chooseSub}>
          {t('ai.meetLead')}
        </Txt>
        <ScrollView contentContainerStyle={styles.chooser} showsVerticalScrollIndicator={false}>
          {PERSONAS.map((p) => {
            const c = personaCopy(p, lang);
            return (
              <View key={p.id} style={styles.pcard}>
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
                  <Txt style={styles.ptag}>{c.tagline}</Txt>
                  <Txt variant="muted" style={styles.pabout}>
                    {c.about}
                  </Txt>
                  <View style={styles.pmeta}>
                    <Txt style={styles.pmetaLabel}>{t('ai.bestFor')}</Txt>
                    <Txt variant="muted" style={styles.pmetaVal}>
                      {c.bestFor}
                    </Txt>
                  </View>
                  <View style={styles.pmeta}>
                    <Txt style={styles.pmetaLabel}>{t('ai.feelsLike')}</Txt>
                    <Txt variant="muted" style={styles.pmetaVal}>
                      {c.vibe}
                    </Txt>
                  </View>
                  <View style={styles.pricePill}>
                    <Txt style={styles.pricePillText}>{`🎙️  ${t('ai.voicePerMin')}`}</Txt>
                  </View>
                  <Button
                    label={t('ai.startWith', { name: p.name })}
                    onPress={() => setActive(p.id)}
                    style={styles.pcta}
                  />
                </View>
              </View>
            );
          })}
          <Button
            label={t('common.back')}
            variant="ghost"
            onPress={() => router.back()}
            style={styles.pback}
          />
        </ScrollView>
      </Screen>
    );
  }

  // --- Live voice conversation (frame 5), metered. ----------------------------
  const p = personaById(active);
  return (
    <Screen padded gradient={false}>
      <LinearGradient colors={gradients.card} style={StyleSheet.absoluteFill} />
      {/* Persistent AI disclosure, always visible during the call. */}
      <View style={styles.banner}>
        <Txt style={styles.bannerText}>{t('ai.disclosureBanner')}</Txt>
      </View>

      <View style={styles.callWrap}>
        <View style={styles.center}>
          <View style={styles.portraitRing}>
            <Image source={p.image} style={styles.portrait} />
          </View>
          <Txt variant="title" style={styles.callName}>
            {p.name}
          </Txt>
          <View style={styles.livePill}>
            <Txt style={styles.livePillText}>
              {`${status === 'connecting' ? t('ai.connecting') : t('ai.listening')} · ${t('price.companionPerMin')}`}
            </Txt>
          </View>

          <View style={styles.wave}>
            <AudioWaveform active={status === 'live' && !muted} />
          </View>

          {/* Live cost meter: elapsed MM:SS + rupees so far (charged paise / 100). */}
          <View style={styles.meter}>
            <Txt style={styles.meterTime}>{mmss(elapsedSec)}</Txt>
            <Txt variant="muted" style={styles.meterCost}>
              {`${rupees(spentPaise)} · ${t('ai.spent')}`}
            </Txt>
          </View>
        </View>

        <View style={styles.controls}>
          <Pressable
            onPress={toggleMute}
            style={[styles.ctrl, muted && styles.ctrlOn]}
            hitSlop={8}
          >
            <Text style={styles.ctrlGlyph}>{muted ? '🔇' : '🔈'}</Text>
          </Pressable>
          <Pressable onPress={() => void end()} style={[styles.ctrl, styles.ctrlEnd]} hitSlop={8}>
            <Text style={styles.ctrlEndGlyph}>✕</Text>
          </Pressable>
        </View>
      </View>

      {/* Paused (out of credit): a calm card, not a hard exit. Resume routes to
          top-up and comes back to this same thread; Leave tears down + goes home. */}
      {paused && (
        <View style={styles.pauseOverlay}>
          <View style={styles.pauseCard}>
            <View style={styles.pauseBadge}>
              <Text style={styles.pauseEmoji}>🪙</Text>
            </View>
            <Txt variant="title" style={styles.pauseTitle}>
              {t('ai.pausedTitle')}
            </Txt>
            <Txt variant="muted" style={styles.pauseBody}>
              {t('ai.pausedBody')}
            </Txt>
            <View style={styles.pauseActions}>
              <Button label={t('ai.resume')} onPress={goResumeTopUp} />
              <Button label={t('ai.leave')} variant="ghost" onPress={() => void end()} />
            </View>
          </View>
        </View>
      )}
    </Screen>
  );
}

const makeStyles = (t: ThemedTokens) =>
  StyleSheet.create({
    // Disclosure banner: warm honey wash (matches the mockup's cream/amber note).
    banner: {
      backgroundColor: t.colors.honeySoft,
      borderRadius: radius.md,
      paddingVertical: spacing.sm,
      paddingHorizontal: spacing.md,
      marginTop: spacing.sm,
    },
    bannerText: {
      color: t.colors.honey,
      textAlign: 'center',
      fontSize: font.small,
      fontFamily: fonts.bodySemi,
    },

    // Shared call/resume layout.
    callWrap: { flex: 1, justifyContent: 'space-between', paddingVertical: spacing.lg },
    center: { flex: 1, alignItems: 'center', justifyContent: 'center', gap: spacing.md },
    portraitRing: {
      padding: 8,
      borderRadius: 40,
      backgroundColor: t.colors.primarySoft,
    },
    portrait: { width: 132, height: 132, borderRadius: 32, resizeMode: 'cover' },
    callName: { textAlign: 'center' },
    resumeLine: { textAlign: 'center', lineHeight: 22, maxWidth: 300 },

    // Pills.
    livePill: {
      backgroundColor: t.colors.surface,
      borderRadius: radius.pill,
      paddingVertical: spacing.xs + 2,
      paddingHorizontal: spacing.md,
      borderWidth: 1,
      borderColor: t.colors.border,
    },
    livePillText: { color: t.colors.text, fontSize: font.small, fontFamily: fonts.bodyMedium },
    pricePill: {
      alignSelf: 'flex-start',
      backgroundColor: t.colors.primarySoft,
      borderRadius: radius.pill,
      paddingVertical: spacing.xs + 2,
      paddingHorizontal: spacing.md,
      marginTop: spacing.sm,
    },
    pricePillText: {
      color: t.colors.primaryDark,
      fontSize: font.small,
      fontFamily: fonts.bodySemi,
    },

    wave: { marginTop: spacing.xs },

    // Live cost meter.
    meter: { alignItems: 'center', gap: spacing.xs, marginTop: spacing.sm },
    meterTime: {
      color: t.colors.text,
      fontSize: font.title,
      fontFamily: fonts.serifSemi,
      letterSpacing: 1,
    },
    meterCost: { fontSize: font.small },

    // Round call controls.
    controls: { flexDirection: 'row', justifyContent: 'center', gap: spacing.xl },
    ctrl: {
      width: 62,
      height: 62,
      borderRadius: radius.pill,
      backgroundColor: t.colors.surface,
      alignItems: 'center',
      justifyContent: 'center',
      borderWidth: 1,
      borderColor: t.colors.border,
      ...t.elevation.sm,
    },
    ctrlOn: { backgroundColor: t.colors.primarySoft },
    ctrlGlyph: { fontSize: 24 },
    ctrlEnd: { backgroundColor: t.colors.danger, borderColor: t.colors.danger },
    ctrlEndGlyph: { fontSize: 24, color: '#FFFFFF', fontWeight: '800' },

    callActions: { gap: spacing.sm, paddingBottom: spacing.sm },

    // Paused (out of credit) overlay: a calm centered card over the call.
    pauseOverlay: {
      position: 'absolute',
      top: 0,
      left: 0,
      right: 0,
      bottom: 0,
      backgroundColor: t.colors.overlay,
      alignItems: 'center',
      justifyContent: 'center',
      padding: spacing.lg,
    },
    pauseCard: {
      width: '100%',
      maxWidth: 360,
      backgroundColor: t.colors.surface,
      borderRadius: radius.xl,
      borderWidth: 1,
      borderColor: t.colors.border,
      padding: spacing.xl,
      alignItems: 'center',
      gap: spacing.sm,
      ...t.elevation.md,
    },
    pauseBadge: {
      width: 72,
      height: 72,
      borderRadius: radius.pill,
      backgroundColor: t.colors.honeySoft,
      alignItems: 'center',
      justifyContent: 'center',
    },
    pauseEmoji: { fontSize: 34 },
    pauseTitle: { textAlign: 'center' },
    pauseBody: { textAlign: 'center', lineHeight: 22, maxWidth: 300 },
    pauseActions: { alignSelf: 'stretch', gap: spacing.sm, marginTop: spacing.sm },

    // Graceful "AI unavailable" state.
    stateWrap: { flex: 1, alignItems: 'center', justifyContent: 'center', gap: spacing.md },
    stateBadge: {
      width: 84,
      height: 84,
      borderRadius: radius.pill,
      backgroundColor: t.colors.primarySoft,
      alignItems: 'center',
      justifyContent: 'center',
    },
    stateEmoji: { fontSize: 40 },
    stateTitle: { textAlign: 'center' },
    stateBody: { textAlign: 'center', lineHeight: 23, maxWidth: 320 },
    stateBtn: { marginTop: spacing.sm, alignSelf: 'stretch' },

    // Chooser.
    chooseTitle: { marginTop: spacing.md },
    chooseSub: { marginTop: spacing.xs, marginBottom: spacing.md },
    chooser: { gap: spacing.lg, paddingBottom: spacing.xl },
    pcard: {
      backgroundColor: t.colors.surface,
      borderRadius: radius.xl,
      borderWidth: 1,
      borderColor: t.colors.border,
      overflow: 'hidden',
      ...t.elevation.md,
    },
    // The persona art is square (560x560). A short landscape frame + cover
    // cropped ~23% off the top, chopping their heads. Match the source aspect
    // (square) so the full portrait shows with no crop.
    pimg: { width: '100%', aspectRatio: 1, resizeMode: 'cover' },
    pinfo: { padding: spacing.lg, gap: spacing.xs },
    pnameRow: { flexDirection: 'row', alignItems: 'baseline', gap: spacing.sm },
    pname: {},
    page: { fontSize: font.body },
    ptag: { color: t.colors.primary, fontFamily: fonts.bodySemi, marginTop: -2 },
    pabout: { lineHeight: 21, marginTop: spacing.xs },
    pmeta: { flexDirection: 'row', gap: spacing.sm, marginTop: spacing.xs },
    pmetaLabel: { color: t.colors.text, fontFamily: fonts.bodySemi, width: 74, fontSize: font.small },
    pmetaVal: { flex: 1, fontSize: font.small, lineHeight: 18 },
    pcta: { marginTop: spacing.md },
    pback: { marginTop: spacing.sm },
  });
