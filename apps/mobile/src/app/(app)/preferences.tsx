import { useRouter } from 'expo-router';
import { useEffect, useState } from 'react';
import { Pressable, StyleSheet, View } from 'react-native';
import { appAlert } from '@/components/AppAlert';
import { Button } from '@/components/Button';
import { Chip } from '@/components/Chip';
import { KeyboardAwareScrollView } from '@/components/KeyboardAwareScrollView';
import { Screen } from '@/components/Screen';
import { useT, tGender, tLanguage, tPrompt, tTopic } from '@/lib/i18n';
import { TextField } from '@/components/TextField';
import { Txt } from '@/components/Text';
import { api } from '@/lib/api';
import { GENDERS, LANGUAGES, PROMPT_QUESTIONS, TOPICS } from '@/lib/options';
import type { Gender, Prompt } from '@/lib/types';
import { useAuth } from '@/store/auth';
import { spacing } from '@/theme';
import { useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';

function toggle(list: string[], item: string): string[] {
  return list.includes(item) ? list.filter((x) => x !== item) : [...list, item];
}

export default function PreferencesScreen() {
  const router = useRouter();
  const { t } = useT();
  const styles = useThemedStyles(makeStyles);
  const refreshAccount = useAuth((s) => s.refreshAccount);
  const [name, setName] = useState('');
  const [gender, setGender] = useState<Gender | null>(null);
  const [languages, setLanguages] = useState<string[]>([]);
  const [topics, setTopics] = useState<string[]>([]);
  const [about, setAbout] = useState('');
  const [answers, setAnswers] = useState<Record<string, string>>({});
  const logout = useAuth((s) => s.logout);
  const [loading, setLoading] = useState(true);
  const [saving, setSaving] = useState(false);
  const [deleting, setDeleting] = useState(false);

  useEffect(() => {
    (async () => {
      try {
        const p = await api.getProfile();
        setName(p.alias ?? '');
        setGender(p.gender ?? null);
        setLanguages(p.languages ?? []);
        setTopics(p.topics ?? []);
        setAbout(p.about ?? '');
        const initial: Record<string, string> = {};
        (p.prompts ?? []).forEach((pr) => {
          initial[pr.q] = pr.a;
        });
        setAnswers(initial);
      } catch {
        /* keep empty defaults */
      } finally {
        setLoading(false);
      }
    })();
  }, []);

  const promptList = (): Prompt[] =>
    PROMPT_QUESTIONS.map((q) => ({ q, a: (answers[q] ?? '').trim() })).filter((p) => p.a.length > 0);

  const deleteAccount = () => {
    appAlert(
      t('pref.deleteTitle'),
      t('pref.deleteBody'),
      [
        { text: t('common.cancel'), style: 'cancel' },
        {
          text: t('pref.deleteAccount'),
          style: 'destructive',
          onPress: () => {
            appAlert(
              t('pref.deleteSure'),
              t('pref.deleteConfirm'),
              [
                { text: t('pref.noGoBack'), style: 'cancel' },
                {
                  text: t('pref.yesDelete'),
                  style: 'destructive',
                  onPress: async () => {
                    setDeleting(true);
                    try {
                      await api.deleteAccount();
                      await logout();
                      router.replace('/(auth)/sign-in');
                    } catch (e) {
                      appAlert(t('pref.couldNotDelete'), e instanceof Error ? e.message : t('common.retry'));
                    } finally {
                      setDeleting(false);
                    }
                  },
                },
              ],
            );
          },
        },
      ],
    );
  };

  const save = async () => {
    if (name.trim().length < 2) {
      appAlert(t('pref.enterName'));
      return;
    }
    setSaving(true);
    try {
      await api.updateProfile({
        alias: name.trim(),
        gender: gender ?? undefined,
        languages,
        topics,
        about: about.trim() || null,
        prompts: promptList(),
      });
      await refreshAccount();
      router.back();
    } catch (e) {
      appAlert(t('pref.couldNotSave'), e instanceof Error ? e.message : t('common.retry'));
    } finally {
      setSaving(false);
    }
  };

  if (loading)
    return (
      <Screen>
        <Txt variant="muted">{t('common.loading')}</Txt>
      </Screen>
    );

  return (
    <Screen>
      <KeyboardAwareScrollView contentContainerStyle={styles.content}>
        <Txt variant="heading">{t('pref.title')}</Txt>
        <Txt variant="muted">
          {t('pref.lead')}
        </Txt>

        <TextField label={t('pref.displayName')} value={name} onChangeText={setName} maxLength={40} />

        <Txt variant="body" style={styles.section}>
          {t('pref.gender')}
        </Txt>
        <View style={styles.chips}>
          {GENDERS.map((g) => (
            <Chip
              key={g.value}
              label={tGender(g.value)}
              selected={gender === g.value}
              onPress={() => setGender(g.value)}
            />
          ))}
        </View>

        <Txt variant="body" style={styles.section}>
          {t('pref.languages')}
        </Txt>
        <View style={styles.chips}>
          {LANGUAGES.map((l) => (
            <Chip
              key={l}
              label={tLanguage(l)}
              selected={languages.includes(l)}
              onPress={() => setLanguages((cur) => toggle(cur, l))}
            />
          ))}
        </View>

        <Txt variant="body" style={styles.section}>
          {t('pref.mind')}
        </Txt>
        <View style={styles.chips}>
          {TOPICS.map((topic) => (
            <Chip
              key={topic}
              label={tTopic(topic)}
              selected={topics.includes(topic)}
              onPress={() => setTopics((cur) => toggle(cur, topic))}
            />
          ))}
        </View>

        <Txt variant="body" style={styles.section}>
          {t('pref.about')}
        </Txt>
        <TextField
          value={about}
          onChangeText={setAbout}
          placeholder={t('pref.aboutPlaceholder')}
          maxLength={600}
          multiline
        />

        <Txt variant="body" style={styles.section}>
          {t('pref.starters')}
        </Txt>
        {PROMPT_QUESTIONS.map((q, i) => (
          <TextField
            key={q}
            label={tPrompt(q, i)}
            value={answers[q] ?? ''}
            onChangeText={(text) => setAnswers((cur) => ({ ...cur, [q]: text }))}
            placeholder={t('pref.answerPlaceholder')}
            maxLength={280}
          />
        ))}

        <Button label={t('common.save')} onPress={save} loading={saving} style={styles.save} />

        <View style={styles.dangerZone}>
          <Txt variant="muted" style={styles.dangerLabel}>{t('pref.dangerZone')}</Txt>
          <Pressable
            style={[styles.deleteBtn, deleting && styles.deleteBtnDisabled]}
            onPress={deleteAccount}
            disabled={deleting}
          >
            <Txt style={styles.deleteBtnLabel}>{deleting ? t('pref.deleting') : t('pref.deleteAccount')}</Txt>
          </Pressable>
        </View>
      </KeyboardAwareScrollView>
    </Screen>
  );
}

const makeStyles = (t: ThemedTokens) => StyleSheet.create({
  content: { gap: spacing.md, paddingVertical: spacing.lg },
  section: { fontWeight: '700', marginTop: spacing.md },
  chips: { flexDirection: 'row', flexWrap: 'wrap', gap: spacing.sm },
  save: { marginTop: spacing.xl },
  dangerZone: { marginTop: spacing.xl, paddingTop: spacing.lg, borderTopWidth: 1, borderTopColor: t.colors.border, gap: spacing.sm },
  dangerLabel: { fontSize: 12, textTransform: 'uppercase', letterSpacing: 0.8 },
  deleteBtn: {
    borderWidth: 1,
    borderColor: t.colors.danger,
    borderRadius: 12,
    paddingVertical: spacing.md,
    alignItems: 'center',
  },
  deleteBtnDisabled: { opacity: 0.5 },
  deleteBtnLabel: { color: t.colors.danger, fontWeight: '700' },
});
