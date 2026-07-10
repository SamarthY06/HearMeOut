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
import { tLanguage, tTopic, tGender, useT } from '@/lib/i18n';
import type { ListenerCard, SessionMode } from '@/lib/types';
import { radius, spacing } from '@/theme';
import { useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';

export default function ListenerProfile() {
  const router = useRouter();
  const { t } = useT();
  const styles = useThemedStyles(makeStyles);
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
        appAlert(t('profile.gotBusy', { name: listener.alias }), t('profile.gotBusyBody'));
      } else {
        appAlert(t('profile.couldNotConnect'), e instanceof Error ? e.message : t('common.retry'));
      }
    } finally {
      setConnecting(null);
    }
  };

  if (loading) {
    return (
      <Screen>
        <Txt variant="muted">{t('profile.loading')}</Txt>
      </Screen>
    );
  }

  if (notFound || !listener) {
    return (
      <Screen>
        <View style={styles.header}>
          <Txt variant="heading">{t('profile.title')}</Txt>
          <Button label={t('common.back')} variant="ghost" onPress={() => router.back()} />
        </View>
        <Txt variant="muted">{t('profile.unavailable')}</Txt>
      </Screen>
    );
  }

  return (
    <Screen>
      <View style={styles.header}>
        <Txt variant="heading">{t('profile.title')}</Txt>
        <Button label={t('common.back')} variant="ghost" onPress={() => router.back()} />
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
                <Txt variant="muted">{t('profile.activeNow')}</Txt>
              </View>
            ) : null}
          </View>
          <Txt variant="muted">{tGender(listener.gender)}</Txt>
        </View>

        {listener.about ? (
          <View style={styles.section}>
            <Txt variant="body" style={styles.sectionTitle}>
              {t('profile.about')}
            </Txt>
            <Txt variant="muted" style={styles.body}>
              {listener.about}
            </Txt>
          </View>
        ) : null}

        {listener.bio ? (
          <View style={styles.section}>
            <Txt variant="body" style={styles.sectionTitle}>
              {t('profile.asListener')}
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
              {t('profile.comfortableWith')}
            </Txt>
            <View style={styles.pills}>
              {listener.topics.map((tp) => (
                <View key={tp} style={styles.pill}>
                  <Txt variant="muted" style={styles.pillText}>
                    {tTopic(tp)}
                  </Txt>
                </View>
              ))}
            </View>
          </View>
        ) : null}

        {listener.languages.length > 0 ? (
          <View style={styles.section}>
            <Txt variant="body" style={styles.sectionTitle}>
              {t('profile.speaks')}
            </Txt>
            <Txt variant="muted">{listener.languages.map(tLanguage).join(', ')}</Txt>
          </View>
        ) : null}

        <View style={styles.section}>
          <TextField
            label={t('profile.noteLabel')}
            value={intent}
            onChangeText={setIntent}
            placeholder={t('profile.notePlaceholder')}
            maxLength={280}
            multiline
          />
        </View>
      </ScrollView>

      <View style={styles.footer}>
        <Button
          label={t('profile.hearMe')}
          onPress={() => connect('chat')}
          loading={connecting === 'chat'}
          style={styles.flex}
        />
        <Button
          label={t('profile.call')}
          variant="secondary"
          onPress={() => connect('call')}
          loading={connecting === 'call'}
          style={styles.flex}
        />
      </View>
    </Screen>
  );
}

const makeStyles = (t: ThemedTokens) => StyleSheet.create({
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
  dot: { width: 8, height: 8, borderRadius: radius.pill, backgroundColor: t.colors.success },
  section: { gap: spacing.sm },
  sectionTitle: { fontWeight: '700' },
  body: { lineHeight: 22 },
  prompt: {
    backgroundColor: t.colors.surface,
    borderRadius: radius.md,
    borderWidth: 1,
    borderColor: t.colors.border,
    padding: spacing.md,
    gap: 2,
  },
  promptQ: { fontSize: 13 },
  promptA: { fontWeight: '600' },
  pills: { flexDirection: 'row', flexWrap: 'wrap', gap: spacing.xs },
  pill: {
    backgroundColor: t.colors.surfaceAlt,
    borderRadius: radius.pill,
    paddingHorizontal: spacing.sm,
    paddingVertical: 4,
  },
  pillText: { fontSize: 13 },
  footer: { flexDirection: 'row', gap: spacing.md, paddingVertical: spacing.md },
  flex: { flex: 1 },
});
