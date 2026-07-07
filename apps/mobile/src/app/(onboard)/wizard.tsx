import { useRouter } from 'expo-router';
import { useState } from 'react';
import { Pressable, StyleSheet, View } from 'react-native';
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
import { GENDERS, LANGUAGES, PROMPT_QUESTIONS, TOPICS } from '@/lib/options';
import type { Gender, Prompt } from '@/lib/types';
import { useAuth } from '@/store/auth';
import { spacing } from '@/theme';

const STEPS = 6;
// Three prompts are offered during onboarding; users may answer any of them.
const WIZARD_PROMPTS = PROMPT_QUESTIONS.slice(0, 3);

const isEmail = (s: string) => /^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(s.trim());

function toggle(list: string[], item: string): string[] {
  return list.includes(item) ? list.filter((x) => x !== item) : [...list, item];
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
  // Seeker verification = email (light, keeps anonymity). Selfie/liveness is only
  // required later, when someone chooses to become a listener.
  const [email, setEmail] = useState('');
  const [emailCode, setEmailCode] = useState('');
  const [codeSent, setCodeSent] = useState(false);
  const [sending, setSending] = useState(false);
  const [saving, setSaving] = useState(false);

  const canNext =
    (step === 0 && name.trim().length >= 2) ||
    (step === 1 && gender !== null) ||
    (step === 2 && languages.length > 0) ||
    step === 3 ||
    step === 4 ||
    (step === 5 && codeSent && emailCode.trim().length >= 4);

  const promptList = (): Prompt[] =>
    WIZARD_PROMPTS.map((q) => ({ q, a: (answers[q] ?? '').trim() })).filter((p) => p.a.length > 0);

  const sendCode = async () => {
    if (!isEmail(email)) {
      appAlert('Enter a valid email', 'We send a short code to confirm it.');
      return;
    }
    setSending(true);
    try {
      await api.emailStart(email.trim());
      setCodeSent(true);
      appAlert('Code sent', `We sent a 6-digit code to ${email.trim()}.`);
    } catch (e) {
      appAlert('Could not send code', e instanceof ApiRequestError ? e.message : 'Try again');
    } finally {
      setSending(false);
    }
  };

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
      // Confirm the email, this is what unlocks searching/browsing for seekers.
      await api.emailVerify(emailCode.trim());
      await refreshAccount();
      router.replace('/(app)/home');
    } catch (e) {
      const msg = e instanceof ApiRequestError ? e.message : 'That code didn’t match, try again';
      appAlert('Could not finish', msg);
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
            <Txt variant="title">Confirm your email</Txt>
            <Txt variant="muted" style={styles.lead}>
              We use it only to keep the space genuine and to reach you about your account. It stays
              private, never shown to other members. You stay anonymous.
            </Txt>
            <TextField
              label="Email"
              value={email}
              onChangeText={setEmail}
              placeholder="you@example.com"
              autoCapitalize="none"
              keyboardType="email-address"
              editable={!codeSent}
            />
            {!codeSent ? (
              <Button label={sending ? 'Sending…' : 'Send code'} onPress={sendCode} loading={sending} />
            ) : (
              <>
                <TextField
                  label="6-digit code"
                  value={emailCode}
                  onChangeText={setEmailCode}
                  placeholder="123456"
                  keyboardType="number-pad"
                  maxLength={6}
                />
                <Pressable onPress={() => setCodeSent(false)}>
                  <Txt variant="muted" style={styles.resend}>
                    Wrong email? Change it
                  </Txt>
                </Pressable>
              </>
            )}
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
  chips: { flexDirection: 'row', flexWrap: 'wrap', gap: spacing.sm },
  resend: { textAlign: 'center', paddingVertical: spacing.sm },
  footer: { flexDirection: 'row', gap: spacing.md, paddingVertical: spacing.md },
  back: { flex: 1 },
  cont: { flex: 2 },
});
