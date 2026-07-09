import { useRouter } from 'expo-router';
import { useState } from 'react';
import { Image, Pressable, StyleSheet, View } from 'react-native';
import * as ImagePicker from 'expo-image-picker';
import { appAlert } from '@/components/AppAlert';
import { Avatar } from '@/components/Avatar';
import { Button } from '@/components/Button';
import { Chip } from '@/components/Chip';
import { KeyboardAwareScrollView } from '@/components/KeyboardAwareScrollView';
import { ProgressDots } from '@/components/ProgressDots';
import { Screen } from '@/components/Screen';
import { TextField } from '@/components/TextField';
import { Txt } from '@/components/Text';
import { ApiRequestError, api } from '@/lib/api';
import { AVATARS } from '@/lib/avatars';
import { GENDERS, LANGUAGES, PROMPT_QUESTIONS, TOPICS } from '@/lib/options';
import { isPlausiblePhone, normalizePhone } from '@/lib/phone';
import type { Gender, Prompt } from '@/lib/types';
import { useAuth } from '@/store/auth';
import { colors, radius, spacing } from '@/theme';

const STEPS = 6;
// Three prompts are offered during onboarding; users may answer any of them.
const WIZARD_PROMPTS = PROMPT_QUESTIONS.slice(0, 3);

function toggle(list: string[], item: string): string[] {
  return list.includes(item) ? list.filter((x) => x !== item) : [...list, item];
}

export default function OnboardWizard() {
  const router = useRouter();
  const account = useAuth((s) => s.account);
  const refreshAccount = useAuth((s) => s.refreshAccount);
  const avatar = useAuth((s) => s.avatar);
  const setAvatar = useAuth((s) => s.setAvatar);

  const uploadAvatar = async () => {
    const perm = await ImagePicker.requestMediaLibraryPermissionsAsync();
    if (!perm.granted) {
      appAlert('Photos needed', 'Allow photo access to upload an avatar.');
      return;
    }
    const res = await ImagePicker.launchImageLibraryAsync({
      mediaTypes: ['images'],
      allowsEditing: true,
      aspect: [1, 1],
      quality: 0.7,
    });
    if (!res.canceled && res.assets[0]) setAvatar(res.assets[0].uri);
  };

  const [step, setStep] = useState(0);
  const [name, setName] = useState(account?.alias ?? '');
  const [gender, setGender] = useState<Gender | null>(null);
  const [languages, setLanguages] = useState<string[]>([]);
  const [topics, setTopics] = useState<string[]>([]);
  const [about, setAbout] = useState('');
  const [answers, setAnswers] = useState<Record<string, string>>({});
  // Email is already verified by the social sign-in provider, so onboarding just
  // collects a phone number as a contact detail (validated server-side, no OTP).
  const [phone, setPhone] = useState('');
  const [saving, setSaving] = useState(false);

  const canNext =
    (step === 0 && name.trim().length >= 2) ||
    (step === 1 && gender !== null) ||
    (step === 2 && languages.length > 0) ||
    step === 3 ||
    (step === 4 && about.trim().length > 0) ||
    (step === 5 && isPlausiblePhone(normalizePhone(phone)));

  const promptList = (): Prompt[] =>
    WIZARD_PROMPTS.map((q) => ({ q, a: (answers[q] ?? '').trim() })).filter((p) => p.a.length > 0);

  const finish = async () => {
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
      // Store the phone (validated + canonicalised server-side). Not a login,
      // just a contact detail; a rejection here shouldn't trap the user.
      try {
        await api.submitPhone(normalizePhone(phone));
      } catch (e) {
        setSaving(false);
        appAlert('Check your number', e instanceof ApiRequestError ? e.message : 'Enter a valid phone number');
        return;
      }
      await refreshAccount();
      router.replace('/(app)/home');
    } catch (e) {
      appAlert('Could not finish', e instanceof ApiRequestError ? e.message : 'Please try again');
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

      <KeyboardAwareScrollView
        contentContainerStyle={styles.content}
        footer={
          <View style={styles.footer}>
            {step > 0 && (
              <Button
                label="Back"
                variant="ghost"
                onPress={() => setStep((s) => s - 1)}
                style={styles.back}
              />
            )}
            <Button
              label={step === STEPS - 1 ? 'Finish' : 'Continue'}
              onPress={next}
              loading={saving}
              disabled={!canNext}
              style={styles.cont}
            />
          </View>
        }
      >
        {step === 0 && (
          <View style={styles.step}>
            <View style={styles.avatarWrap}>
              <Avatar name={name || '?'} size={84} avatar={avatar} />
            </View>
            <Txt variant="title">Pick your look</Txt>
            <Txt variant="muted" style={styles.lead}>
              Choose a character, or upload your own. No real photo needed, it&apos;s how others see
              you.
            </Txt>
            <View style={styles.avatarGrid}>
              {AVATARS.map((a) => (
                <Pressable
                  key={a.id}
                  onPress={() => setAvatar(a.id)}
                  style={[styles.avatarCell, avatar === a.id && styles.avatarCellSel]}
                >
                  <Image source={a.image} style={styles.avatarCellImg} />
                </Pressable>
              ))}
              <Pressable onPress={uploadAvatar} style={[styles.avatarCell, styles.avatarUpload]}>
                <Txt style={styles.avatarUploadPlus}>＋</Txt>
                <Txt variant="muted" style={styles.avatarUploadTxt}>
                  Upload
                </Txt>
              </Pressable>
            </View>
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
              A few warm words help others feel at ease. This one is required, never share details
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
            <Txt variant="title">Your phone number</Txt>
            <Txt variant="muted" style={styles.lead}>
              We use it only to keep the space genuine and to reach you about your account. It stays
              private, never shown to other members. You stay anonymous.
            </Txt>
            <TextField
              label="Phone number"
              value={phone}
              onChangeText={setPhone}
              placeholder="+91 98xxxxxxxx"
              keyboardType="phone-pad"
            />
          </View>
        )}
      </KeyboardAwareScrollView>
    </Screen>
  );
}

const styles = StyleSheet.create({
  top: { paddingVertical: spacing.md },
  content: { flexGrow: 1, justifyContent: 'center', paddingVertical: spacing.lg },
  step: { gap: spacing.md },
  avatarWrap: { alignItems: 'center', marginBottom: spacing.sm },
  lead: { lineHeight: 22 },
  avatarGrid: { flexDirection: 'row', flexWrap: 'wrap', gap: spacing.sm, justifyContent: 'space-between' },
  avatarCell: {
    width: '22%',
    aspectRatio: 1,
    borderRadius: radius.md,
    overflow: 'hidden',
    backgroundColor: colors.surfaceAlt,
    borderWidth: 2,
    borderColor: 'transparent',
  },
  avatarCellSel: { borderColor: colors.primary },
  avatarCellImg: { width: '100%', height: '100%' },
  avatarUpload: {
    backgroundColor: colors.primarySoft,
    alignItems: 'center',
    justifyContent: 'center',
  },
  avatarUploadPlus: { color: colors.primary, fontSize: 22, fontWeight: '800', lineHeight: 24 },
  avatarUploadTxt: { fontSize: 10 },
  chips: { flexDirection: 'row', flexWrap: 'wrap', gap: spacing.sm },
  footer: { flexDirection: 'row', gap: spacing.md, paddingVertical: spacing.md },
  back: { flex: 1 },
  cont: { flex: 2 },
});
