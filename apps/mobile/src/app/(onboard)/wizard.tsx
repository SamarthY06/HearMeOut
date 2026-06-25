import { useRouter } from 'expo-router';
import * as ImagePicker from 'expo-image-picker';
import { useState } from 'react';
import { Alert, Image, Pressable, ScrollView, StyleSheet, View } from 'react-native';
import { Avatar } from '@/components/Avatar';
import { Button } from '@/components/Button';
import { Chip } from '@/components/Chip';
import { ProgressDots } from '@/components/ProgressDots';
import { Screen } from '@/components/Screen';
import { TextField } from '@/components/TextField';
import { Txt } from '@/components/Text';
import { ApiRequestError, api } from '@/lib/api';
import { GENDERS, LANGUAGES, PROMPT_QUESTIONS, TOPICS } from '@/lib/options';
import type { Gender, Prompt } from '@/lib/types';
import { useAuth } from '@/store/auth';
import { colors, radius, spacing } from '@/theme';

const STEPS = 6;
// Three prompts are offered during onboarding; users may answer any of them.
const WIZARD_PROMPTS = PROMPT_QUESTIONS.slice(0, 3);

interface Selfie {
  uri: string;
  mime: 'image/jpeg' | 'image/png';
}

function toggle(list: string[], item: string): string[] {
  return list.includes(item) ? list.filter((x) => x !== item) : [...list, item];
}

function mimeFor(uri: string): 'image/jpeg' | 'image/png' {
  return uri.toLowerCase().endsWith('.png') ? 'image/png' : 'image/jpeg';
}

export default function OnboardWizard() {
  const router = useRouter();
  const account = useAuth((s) => s.account);
  const refreshAccount = useAuth((s) => s.refreshAccount);

  const [step, setStep] = useState(0);
  const [name, setName] = useState(account?.alias ?? '');
  const [gender, setGender] = useState<Gender | null>(null);
  const [languages, setLanguages] = useState<string[]>([]);
  const [topics, setTopics] = useState<string[]>([]);
  const [about, setAbout] = useState('');
  const [answers, setAnswers] = useState<Record<string, string>>({});
  const [selfie, setSelfie] = useState<Selfie | null>(null);
  const [saving, setSaving] = useState(false);

  const canNext =
    (step === 0 && name.trim().length >= 2) ||
    (step === 1 && gender !== null) ||
    (step === 2 && languages.length > 0) ||
    step === 3 ||
    step === 4 ||
    (step === 5 && selfie !== null);

  const promptList = (): Prompt[] =>
    WIZARD_PROMPTS.map((q) => ({ q, a: (answers[q] ?? '').trim() })).filter((p) => p.a.length > 0);

  const pickFrom = async (source: 'camera' | 'library') => {
    try {
      if (source === 'camera') {
        const perm = await ImagePicker.requestCameraPermissionsAsync();
        if (!perm.granted) {
          Alert.alert('Camera needed', 'Allow camera access to take your verification selfie.');
          return;
        }
      }
      const result =
        source === 'camera'
          ? await ImagePicker.launchCameraAsync({
              cameraType: ImagePicker.CameraType.front,
              allowsEditing: true,
              aspect: [1, 1],
              quality: 0.7,
            })
          : await ImagePicker.launchImageLibraryAsync({
              mediaTypes: ['images'],
              allowsEditing: true,
              aspect: [1, 1],
              quality: 0.7,
            });
      if (!result.canceled && result.assets[0]) {
        const asset = result.assets[0];
        const mime =
          asset.mimeType === 'image/png' || asset.mimeType === 'image/jpeg'
            ? asset.mimeType
            : mimeFor(asset.uri);
        setSelfie({ uri: asset.uri, mime });
      }
    } catch (e) {
      Alert.alert('Could not open camera', e instanceof Error ? e.message : 'Try again');
    }
  };

  const finish = async () => {
    if (!selfie) return;
    setSaving(true);
    try {
      await api.updateProfile({
        alias: name.trim(),
        gender: gender ?? undefined,
        languages,
        topics,
        about: about.trim() || null,
        prompts: promptList(),
        onboarded: true,
      });
      const { status } = await api.submitSelfie(selfie.uri, selfie.mime);
      await refreshAccount();
      if (status === 'verified') {
        router.replace('/(app)/home');
      } else {
        router.replace('/(onboard)/pending');
      }
    } catch (e) {
      const msg = e instanceof ApiRequestError ? e.message : 'Something went wrong';
      Alert.alert('Could not finish', msg);
    } finally {
      setSaving(false);
    }
  };

  const next = () => {
    if (step < STEPS - 1) setStep((s) => s + 1);
    else void finish();
  };

  return (
    <Screen>
      <View style={styles.top}>
        <ProgressDots total={STEPS} current={step} />
      </View>

      <ScrollView contentContainerStyle={styles.content} showsVerticalScrollIndicator={false}>
        {step === 0 && (
          <View style={styles.step}>
            <View style={styles.avatarWrap}>
              <Avatar name={name || '?'} size={72} />
            </View>
            <Txt variant="title">Pick a name</Txt>
            <Txt variant="muted" style={styles.lead}>
              This is the pseudonym others will see. It is not your real name and never reveals who
              you are. We picked one for you - keep it or change it.
            </Txt>
            <TextField label="Display name" value={name} onChangeText={setName} maxLength={40} />
          </View>
        )}

        {step === 1 && (
          <View style={styles.step}>
            <Txt variant="title">How do you identify?</Txt>
            <Txt variant="muted" style={styles.lead}>
              This helps people find someone they feel comfortable with. You can choose not to say.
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
          </View>
        )}

        {step === 2 && (
          <View style={styles.step}>
            <Txt variant="title">Languages</Txt>
            <Txt variant="muted" style={styles.lead}>
              Which languages are you comfortable talking in?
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
          </View>
        )}

        {step === 3 && (
          <View style={styles.step}>
            <Txt variant="title">What&apos;s on your mind?</Txt>
            <Txt variant="muted" style={styles.lead}>
              Pick anything that fits. We use this to connect you with the right person. Optional.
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
          </View>
        )}

        {step === 4 && (
          <View style={styles.step}>
            <Txt variant="title">Tell people about you</Txt>
            <Txt variant="muted" style={styles.lead}>
              A few warm words help others feel at ease. Skip anything you like - never share details
              that identify you.
            </Txt>
            <TextField
              label="About me"
              value={about}
              onChangeText={setAbout}
              placeholder="I'm a calm listener who loves quiet mornings..."
              maxLength={600}
              multiline
            />
            {WIZARD_PROMPTS.map((q) => (
              <TextField
                key={q}
                label={q}
                value={answers[q] ?? ''}
                onChangeText={(t) => setAnswers((cur) => ({ ...cur, [q]: t }))}
                placeholder="Your answer (optional)"
                maxLength={280}
              />
            ))}
          </View>
        )}

        {step === 5 && (
          <View style={styles.step}>
            <Txt variant="title">Verify it&apos;s you</Txt>
            <Txt variant="muted" style={styles.lead}>
              A quick selfie keeps Hear Me Out safe and real for everyone. It is private - only our
              trust &amp; safety team can see it, never other members.
            </Txt>
            <View style={styles.selfieWrap}>
              {selfie ? (
                <Image source={{ uri: selfie.uri }} style={styles.selfie} />
              ) : (
                <View style={[styles.selfie, styles.selfiePlaceholder]}>
                  <Txt variant="muted">No selfie yet</Txt>
                </View>
              )}
            </View>
            <Button
              label={selfie ? 'Retake selfie' : 'Take selfie'}
              variant={selfie ? 'ghost' : 'primary'}
              onPress={() => pickFrom('camera')}
            />
            <Pressable onPress={() => pickFrom('library')} style={styles.libraryLink}>
              <Txt variant="muted">Choose from library instead</Txt>
            </Pressable>
          </View>
        )}
      </ScrollView>

      <View style={styles.footer}>
        {step > 0 && (
          <Button label="Back" variant="ghost" onPress={() => setStep((s) => s - 1)} style={styles.back} />
        )}
        <Button
          label={step === STEPS - 1 ? 'Finish' : 'Continue'}
          onPress={next}
          loading={saving}
          disabled={!canNext}
          style={styles.cont}
        />
      </View>
    </Screen>
  );
}

const styles = StyleSheet.create({
  top: { paddingVertical: spacing.md },
  content: { flexGrow: 1, justifyContent: 'center', paddingVertical: spacing.lg },
  step: { gap: spacing.md },
  avatarWrap: { alignItems: 'center', marginBottom: spacing.sm },
  lead: { lineHeight: 22 },
  chips: { flexDirection: 'row', flexWrap: 'wrap', gap: spacing.sm },
  selfieWrap: { alignItems: 'center', marginVertical: spacing.sm },
  selfie: { width: 200, height: 200, borderRadius: radius.lg, backgroundColor: colors.surface },
  selfiePlaceholder: {
    alignItems: 'center',
    justifyContent: 'center',
    borderWidth: 1,
    borderColor: colors.border,
  },
  libraryLink: { alignItems: 'center', paddingVertical: spacing.sm },
  footer: { flexDirection: 'row', gap: spacing.md, paddingVertical: spacing.md },
  back: { flex: 1 },
  cont: { flex: 2 },
});
