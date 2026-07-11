import { useLocalSearchParams, useRouter } from 'expo-router';
import { useCallback, useEffect, useRef, useState } from 'react';
import { BackHandler, StyleSheet, View } from 'react-native';
import { LinearGradient } from 'expo-linear-gradient';
import * as Haptics from 'expo-haptics';
import Animated, { FadeIn } from 'react-native-reanimated';
import { BreathingOrb } from '@/components/BreathingOrb';
import { Button } from '@/components/Button';
import { Txt } from '@/components/Text';
import { api } from '@/lib/api';
import { useT } from '@/lib/i18n';
import { realtime } from '@/lib/realtime';
import { isMatchFailed, isSessionMatched, type SessionMode } from '@/lib/types';
import { useAuth } from '@/store/auth';
import { spacing, typography } from '@/theme';
import { useTheme, useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';

// After a seeker starts a search we land here and wait for a listener to accept
// the offer (session.matched) or for the search to come up empty (match.failed).
export default function SearchingScreen() {
  const router = useRouter();
  const { t } = useT();
  const params = useLocalSearchParams<{ requestId: string; mode: SessionMode }>();
  const requestId = params.requestId;
  const mode = (params.mode as SessionMode) ?? 'chat';
  const myId = useAuth((s) => s.account?.id);
  const styles = useThemedStyles(makeStyles);
  const { gradients } = useTheme();
  const [failed, setFailed] = useState(false);
  const done = useRef(false);

  useEffect(() => {
    Haptics.impactAsync(Haptics.ImpactFeedbackStyle.Soft).catch(() => {});
  }, []);

  const goToSession = useCallback(
    (sessionId: string, peer: string) => {
      if (done.current) return;
      done.current = true;
      router.replace({
        pathname: '/(app)/session/[id]',
        params: { id: sessionId, mode, peer: peer || 'Someone' },
      });
    },
    [router, mode],
  );

  const onEvent = useCallback(
    (data: unknown) => {
      if (done.current) return;
      if (isSessionMatched(data)) {
        goToSession(data.sessionId, data.listenerAlias);
      } else if (isMatchFailed(data)) {
        done.current = true;
        setFailed(true);
      }
    },
    [goToSession],
  );

  // Realtime is the fast path; polling is the reliable fallback (a fast accept
  // can land before our subscription is established, and user channels don't
  // replay history).
  useEffect(() => {
    if (!myId) return;
    let cancelled = false;
    let dispose: (() => void) | null = null;
    const channel = `user:${myId}`;
    (async () => {
      try {
        await realtime.connect();
        if (!cancelled) dispose = realtime.subscribe(channel, onEvent);
      } catch {
        /* centrifuge retries; polling covers us */
      }
    })();
    return () => {
      cancelled = true;
      dispose?.();
    };
  }, [myId, onEvent]);

  useEffect(() => {
    if (!requestId) return;
    let stop = false;
    const tick = async () => {
      if (stop || done.current) return;
      try {
        const v = await api.getRequest(requestId);
        if (v.status === 'matched' && v.session_id) {
          goToSession(v.session_id, v.listener_alias ?? 'Someone');
        } else if (v.status === 'failed' || v.status === 'cancelled') {
          if (!done.current) {
            done.current = true;
            setFailed(true);
          }
        }
      } catch {
        /* transient; keep polling */
      }
    };
    const id = setInterval(tick, 1500);
    void tick();
    return () => {
      stop = true;
      clearInterval(id);
    };
  }, [requestId, goToSession]);

  const cancel = useCallback(async () => {
    done.current = true;
    try {
      if (requestId) await api.cancelRequest(requestId);
    } catch {
      /* best-effort */
    }
    router.replace('/(app)/home');
  }, [requestId, router]);

  // Android hardware back must cancel the pending request (same as the Cancel
  // button), otherwise the request stays live server-side and a listener can
  // accept it into a session the seeker has already walked away from.
  useEffect(() => {
    const sub = BackHandler.addEventListener('hardwareBackPress', () => {
      void cancel();
      return true;
    });
    return () => sub.remove();
  }, [cancel]);

  if (failed) {
    return (
      <View style={styles.fill}>
        <LinearGradient colors={gradients.bg} style={StyleSheet.absoluteFill} />
        <View style={styles.center}>
          <BreathingOrb size={120} />
          <Animated.View entering={FadeIn.duration(500)} style={styles.copy}>
            <Txt style={styles.title}>{t('match.noneTitle')}</Txt>
            <Txt style={styles.lead}>
              {t('search.failedLead')}
            </Txt>
          </Animated.View>
        </View>
        <View style={styles.footer}>
          <Button label={t('search.backHome')} onPress={() => router.replace('/(app)/home')} />
        </View>
      </View>
    );
  }

  return (
    <View style={styles.fill}>
      <LinearGradient colors={gradients.bg} style={StyleSheet.absoluteFill} />
      <View style={styles.center}>
        <BreathingOrb size={150} />
        <Animated.View entering={FadeIn.duration(600)} style={styles.copy}>
          <Txt style={styles.title}>{t('search.finding')}</Txt>
          <Txt style={styles.lead}>
            {t('search.findingLead', { mode: mode === 'call' ? t('search.callWord') : t('search.chat') })}
          </Txt>
        </Animated.View>
      </View>
      <View style={styles.footer}>
        <Button label={t('common.cancel')} variant="ghost" onPress={cancel} />
      </View>
    </View>
  );
}

const makeStyles = (t: ThemedTokens) => StyleSheet.create({
  fill: { flex: 1, backgroundColor: t.colors.bg },
  center: { flex: 1, justifyContent: 'center', alignItems: 'center' },
  copy: { alignItems: 'center', marginTop: spacing.xl, paddingHorizontal: spacing.xl },
  title: {
    ...typography.display,
    color: t.colors.text,
    textAlign: 'center',
  },
  lead: {
    ...typography.body,
    color: t.colors.textMuted,
    textAlign: 'center',
    marginTop: spacing.md,
  },
  footer: { paddingHorizontal: spacing.xl, paddingBottom: spacing.xxl },
});
