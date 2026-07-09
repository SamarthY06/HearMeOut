import { useRouter } from 'expo-router';
import { useEffect, useState } from 'react';
import { Pressable, StyleSheet, View } from 'react-native';
import { appAlert } from '@/components/AppAlert';
import { Button } from '@/components/Button';
import { Chip } from '@/components/Chip';
import { KeyboardAwareScrollView } from '@/components/KeyboardAwareScrollView';
import { Screen } from '@/components/Screen';
import { SegmentedControl } from '@/components/SegmentedControl';
import { useT, type Lang } from '@/lib/i18n';
import { TextField } from '@/components/TextField';
import { Txt } from '@/components/Text';
import { api } from '@/lib/api';
import { GENDERS, LANGUAGES, PROMPT_QUESTIONS, TOPICS } from '@/lib/options';
import type { Gender, Prompt } from '@/lib/types';
import { useAuth } from '@/store/auth';
import { colors, spacing } from '@/theme';

function toggle(list: string[], item: string): string[] {
  return list.includes(item) ? list.filter((x) => x !== item) : [...list, item];
}

export default function PreferencesScreen() {
  const router = useRouter();
  const { lang, setLang } = useT();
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
      'Delete your account',
      'This permanently deletes your account and removes all your data. Sessions you participated in are kept for safety records only. This cannot be undone.',
      [
        { text: 'Cancel', style: 'cancel' },
        {
          text: 'Delete my account',
          style: 'destructive',
          onPress: () => {
            appAlert(
              'Are you absolutely sure?',
              'Type DELETE to confirm. Your wallet balance will be lost.',
              [
                { text: 'No, go back', style: 'cancel' },
                {
                  text: 'Yes, permanently delete',
                  style: 'destructive',
                  onPress: async () => {
                    setDeleting(true);
                    try {
                      await api.deleteAccount();
                      await logout();
                      router.replace('/(auth)/sign-in');
                    } catch (e) {
                      appAlert('Could not delete account', e instanceof Error ? e.message : 'Try again');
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
      appAlert('Please enter a display name');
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
      appAlert('Could not save', e instanceof Error ? e.message : 'Try again');
    } finally {
      setSaving(false);
    }
  };

  if (loading)
    return (
      <Screen>
        <Txt variant="muted">Loading...</Txt>
      </Screen>
    );

  return (
    <Screen>
      <KeyboardAwareScrollView contentContainerStyle={styles.content}>
        <Txt variant="heading">Your profile</Txt>
        <Txt variant="muted">
          We use these to match you with the right person. Nothing here identifies you.
        </Txt>

        <TextField label="Display name (pseudonym)" value={name} onChangeText={setName} maxLength={40} />

        <Txt variant="body" style={styles.section}>
          Gender
        </Txt>
        <View style={styles.chips}>
          {GENDERS.map((g) => (
            <Chip
              key={g.value}
              label={g.label}
              selected={gender === g.value}
              onPress={() => setGender(g.value)}
            />
          ))}
        </View>

        <Txt variant="body" style={styles.section}>
          Languages
        </Txt>
        <View style={styles.chips}>
          {LANGUAGES.map((l) => (
            <Chip
              key={l}
              label={l}
              selected={languages.includes(l)}
              onPress={() => setLanguages((cur) => toggle(cur, l))}
            />
          ))}
        </View>

        <Txt variant="body" style={styles.section}>
          What&apos;s on your mind?
        </Txt>
        <View style={styles.chips}>
          {TOPICS.map((t) => (
            <Chip
              key={t}
              label={t}
              selected={topics.includes(t)}
              onPress={() => setTopics((cur) => toggle(cur, t))}
            />
          ))}
        </View>

        <Txt variant="body" style={styles.section}>
          About me
        </Txt>
        <TextField
          value={about}
          onChangeText={setAbout}
          placeholder="A few warm words about you"
          maxLength={600}
          multiline
        />

        <Txt variant="body" style={styles.section}>
          Conversation starters
        </Txt>
        {PROMPT_QUESTIONS.map((q) => (
          <TextField
            key={q}
            label={q}
            value={answers[q] ?? ''}
            onChangeText={(t) => setAnswers((cur) => ({ ...cur, [q]: t }))}
            placeholder="Your answer (optional)"
            maxLength={280}
          />
        ))}

        <Txt variant="heading" style={styles.langHeading}>Language / भाषा</Txt>
        <SegmentedControl<Lang>
          segments={[
            { value: 'en', label: 'English' },
            { value: 'hi', label: 'हिन्दी' },
          ]}
          value={lang}
          onChange={setLang}
        />

        <Button label="Save" onPress={save} loading={saving} style={styles.save} />

        <View style={styles.dangerZone}>
          <Txt variant="muted" style={styles.dangerLabel}>Danger zone</Txt>
          <Pressable
            style={[styles.deleteBtn, deleting && styles.deleteBtnDisabled]}
            onPress={deleteAccount}
            disabled={deleting}
          >
            <Txt style={styles.deleteBtnLabel}>{deleting ? 'Deleting...' : 'Delete my account'}</Txt>
          </Pressable>
        </View>
      </KeyboardAwareScrollView>
    </Screen>
  );
}

const styles = StyleSheet.create({
  content: { gap: spacing.md, paddingVertical: spacing.lg },
  section: { fontWeight: '700', marginTop: spacing.md },
  langHeading: { marginTop: spacing.lg },
  chips: { flexDirection: 'row', flexWrap: 'wrap', gap: spacing.sm },
  save: { marginTop: spacing.xl },
  dangerZone: { marginTop: spacing.xl, paddingTop: spacing.lg, borderTopWidth: 1, borderTopColor: colors.border, gap: spacing.sm },
  dangerLabel: { fontSize: 12, textTransform: 'uppercase', letterSpacing: 0.8 },
  deleteBtn: {
    borderWidth: 1,
    borderColor: colors.danger,
    borderRadius: 12,
    paddingVertical: spacing.md,
    alignItems: 'center',
  },
  deleteBtnDisabled: { opacity: 0.5 },
  deleteBtnLabel: { color: colors.danger, fontWeight: '700' },
});
