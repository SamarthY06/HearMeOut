import { useLocalSearchParams, useRouter } from 'expo-router';
import { useCallback, useEffect, useRef, useState } from 'react';
import { ActivityIndicator, StyleSheet, View } from 'react-native';
import { Button } from '@/components/Button';
import { Screen } from '@/components/Screen';
import { Txt } from '@/components/Text';
import { api } from '@/lib/api';
import { realtime } from '@/lib/realtime';
import { isMatchFailed, isSessionMatched, type SessionMode } from '@/lib/types';
import { useAuth } from '@/store/auth';
import { colors, spacing } from '@/theme';

// After a seeker starts a search we land here and wait for a listener to accept
// the offer (session.matched) or for the search to come up empty (match.failed).
export default function SearchingScreen() {
  const router = useRouter();
  const params = useLocalSearchParams<{ requestId: string; mode: SessionMode }>();
  const requestId = params.requestId;
  const mode = (params.mode as SessionMode) ?? 'chat';
  const myId = useAuth((s) => s.account?.id);
  const [failed, setFailed] = useState(false);
  const done = useRef(false);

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
    const channel = `user:${myId}`;
    (async () => {
      try {
        await realtime.connect();
        if (!cancelled) realtime.subscribe(channel, onEvent);
      } catch {
        /* centrifuge retries; polling covers us */
      }
    })();
    return () => {
      cancelled = true;
      realtime.unsubscribe(channel);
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

  const cancel = async () => {
    done.current = true;
    try {
      if (requestId) await api.cancelRequest(requestId);
    } catch {
      /* best-effort */
    }
    router.replace('/(app)/home');
  };

  if (failed) {
    return (
      <Screen>
        <View style={styles.center}>
          <Txt variant="title" style={styles.title}>
            No one is free right now
          </Txt>
          <Txt variant="muted" style={styles.lead}>
            Everyone available is in a conversation. Please try again in a little while - someone will
            be here for you.
          </Txt>
          <View style={styles.actions}>
            <Button label="Back home" onPress={() => router.replace('/(app)/home')} />
          </View>
        </View>
      </Screen>
    );
  }

  return (
    <Screen>
      <View style={styles.center}>
        <ActivityIndicator size="large" color={colors.primary} />
        <Txt variant="title" style={styles.title}>
          Finding someone for you
        </Txt>
        <Txt variant="muted" style={styles.lead}>
          We&apos;re reaching out to a kind listener for a {mode === 'call' ? 'call' : 'chat'}. This
          usually takes a moment.
        </Txt>
        <View style={styles.actions}>
          <Button label="Cancel" variant="ghost" onPress={cancel} />
        </View>
      </View>
    </Screen>
  );
}

const styles = StyleSheet.create({
  center: { flex: 1, justifyContent: 'center', alignItems: 'center', gap: spacing.md },
  title: { textAlign: 'center', marginTop: spacing.md },
  lead: { textAlign: 'center', lineHeight: 22, paddingHorizontal: spacing.lg },
  actions: { marginTop: spacing.lg, alignSelf: 'stretch', paddingHorizontal: spacing.lg },
});
