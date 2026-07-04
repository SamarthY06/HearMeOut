import { useLocalSearchParams, useRouter } from 'expo-router';
import { useEffect, useState } from 'react';
import { ScrollView, StyleSheet, View } from 'react-native';
import { appAlert } from '@/components/AppAlert';
import { Avatar } from '@/components/Avatar';
import { Rating, VerifiedBadge } from '@/components/Badges';
import { Button } from '@/components/Button';
import { Screen } from '@/components/Screen';
import { TextField } from '@/components/TextField';
import { Txt } from '@/components/Text';
import { ApiRequestError, api } from '@/lib/api';
import { genderLabel } from '@/lib/options';
import type { ListenerCard, SessionMode } from '@/lib/types';
import { colors, radius, spacing } from '@/theme';

export default function ListenerProfile() {
  const router = useRouter();
  const { id } = useLocalSearchParams<{ id: string }>();
  const [listener, setListener] = useState<ListenerCard | null>(null);
  const [loading, setLoading] = useState(true);
  const [notFound, setNotFound] = useState(false);
  const [intent, setIntent] = useState('');
  const [connecting, setConnecting] = useState<SessionMode | null>(null);

  useEffect(() => {
    if (!id) return;
    (async () => {
      try {
        const card = await api.getListener(id);
        setListener(card);
      } catch (e) {
        if (e instanceof ApiRequestError && e.status === 404) setNotFound(true);
      } finally {
        setLoading(false);
      }
    })();
  }, [id]);

  const connect = async (mode: SessionMode) => {
    if (!listener) return;
    setConnecting(mode);
    try {
      const res = await api.requestSession(mode, {
        preferredListenerId: listener.id,
        intent: intent.trim() || undefined,
      });
      router.replace({
        pathname: '/(app)/searching',
        params: { requestId: res.request_id, mode },
      });
    } catch (e) {
      if (e instanceof ApiRequestError && e.code === 'no_listeners') {
        appAlert(`${listener.alias} just got busy`, 'They are talking to someone else right now. Try another listener.');
      } else {
        appAlert('Could not connect', e instanceof Error ? e.message : 'Try again');
      }
    } finally {
      setConnecting(null);
    }
  };

  if (loading) {
    return (
      <Screen>
        <Txt variant="muted">Loading profile...</Txt>
      </Screen>
    );
  }

  if (notFound || !listener) {
    return (
      <Screen>
        <View style={styles.header}>
          <Txt variant="heading">Profile</Txt>
          <Button label="Back" variant="ghost" onPress={() => router.back()} />
        </View>
        <Txt variant="muted">This listener is no longer available.</Txt>
      </Screen>
    );
  }

  return (
    <Screen>
      <View style={styles.header}>
        <Txt variant="heading">Profile</Txt>
        <Button label="Back" variant="ghost" onPress={() => router.back()} />
      </View>

      <ScrollView contentContainerStyle={styles.content} showsVerticalScrollIndicator={false}>
        <View style={styles.hero}>
          <Avatar name={listener.alias} size={84} />
          <Txt variant="title" style={styles.name}>
            {listener.alias}
          </Txt>
          <View style={styles.metaRow}>
            {listener.verified ? <VerifiedBadge /> : null}
            <Rating rating={listener.rating} sessions={listener.total_sessions} />
            {listener.available ? (
              <View style={styles.availRow}>
                <View style={styles.dot} />
                <Txt variant="muted">Active now</Txt>
              </View>
            ) : null}
          </View>
          <Txt variant="muted">{genderLabel(listener.gender)}</Txt>
        </View>

        {listener.about ? (
          <View style={styles.section}>
            <Txt variant="body" style={styles.sectionTitle}>
              About
            </Txt>
            <Txt variant="muted" style={styles.body}>
              {listener.about}
            </Txt>
          </View>
        ) : null}

        {listener.bio ? (
          <View style={styles.section}>
            <Txt variant="body" style={styles.sectionTitle}>
              As a listener
            </Txt>
            <Txt variant="muted" style={styles.body}>
              {listener.bio}
            </Txt>
          </View>
        ) : null}

        {listener.prompts.length > 0 ? (
          <View style={styles.section}>
            {listener.prompts.map((p) => (
              <View key={p.q} style={styles.prompt}>
                <Txt variant="muted" style={styles.promptQ}>
                  {p.q}
                </Txt>
                <Txt variant="body" style={styles.promptA}>
                  {p.a}
                </Txt>
              </View>
            ))}
          </View>
        ) : null}

        {listener.topics.length > 0 ? (
          <View style={styles.section}>
            <Txt variant="body" style={styles.sectionTitle}>
              Comfortable with
            </Txt>
            <View style={styles.pills}>
              {listener.topics.map((t) => (
                <View key={t} style={styles.pill}>
                  <Txt variant="muted" style={styles.pillText}>
                    {t}
                  </Txt>
                </View>
              ))}
            </View>
          </View>
        ) : null}

        {listener.languages.length > 0 ? (
          <View style={styles.section}>
            <Txt variant="body" style={styles.sectionTitle}>
              Speaks
            </Txt>
            <Txt variant="muted">{listener.languages.join(', ')}</Txt>
          </View>
        ) : null}

        <View style={styles.section}>
          <TextField
            label="What's on your mind? (optional)"
            value={intent}
            onChangeText={setIntent}
            placeholder="A few words help them understand"
            maxLength={280}
            multiline
          />
        </View>
      </ScrollView>

      <View style={styles.footer}>
        <Button
          label="Hear me, please."
          onPress={() => connect('chat')}
          loading={connecting === 'chat'}
          style={styles.flex}
        />
        <Button
          label="Call"
          variant="secondary"
          onPress={() => connect('call')}
          loading={connecting === 'call'}
          style={styles.flex}
        />
      </View>
    </Screen>
  );
}

const styles = StyleSheet.create({
  header: {
    flexDirection: 'row',
    justifyContent: 'space-between',
    alignItems: 'center',
    paddingVertical: spacing.md,
  },
  content: { gap: spacing.lg, paddingBottom: spacing.lg },
  hero: { alignItems: 'center', gap: spacing.xs },
  name: { marginTop: spacing.sm },
  metaRow: { flexDirection: 'row', alignItems: 'center', gap: spacing.sm, flexWrap: 'wrap', justifyContent: 'center' },
  availRow: { flexDirection: 'row', alignItems: 'center', gap: spacing.xs },
  dot: { width: 8, height: 8, borderRadius: radius.pill, backgroundColor: colors.success },
  section: { gap: spacing.sm },
  sectionTitle: { fontWeight: '700' },
  body: { lineHeight: 22 },
  prompt: {
    backgroundColor: colors.surface,
    borderRadius: radius.md,
    borderWidth: 1,
    borderColor: colors.border,
    padding: spacing.md,
    gap: 2,
  },
  promptQ: { fontSize: 13 },
  promptA: { fontWeight: '600' },
  pills: { flexDirection: 'row', flexWrap: 'wrap', gap: spacing.xs },
  pill: {
    backgroundColor: colors.surfaceAlt,
    borderRadius: radius.pill,
    paddingHorizontal: spacing.sm,
    paddingVertical: 4,
  },
  pillText: { fontSize: 13 },
  footer: { flexDirection: 'row', gap: spacing.md, paddingVertical: spacing.md },
  flex: { flex: 1 },
});
