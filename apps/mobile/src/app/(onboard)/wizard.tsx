import { useFocusEffect, useRouter } from 'expo-router';
import { useCallback, useState } from 'react';
import { BackHandler, Image, Platform, Pressable, StyleSheet, View } from 'react-native';
import * as ImagePicker from 'expo-image-picker';
import { appAlert } from '@/components/AppAlert';
import { Avatar } from '@/components/Avatar';
import { Button } from '@/components/Button';
import { Chip } from '@/components/Chip';
import { KeyboardAwareScrollView } from '@/components/KeyboardAwareScrollView';
import { ProgressBar } from '@/components/ProgressBar';
import { Screen } from '@/components/Screen';
import { TextField } from '@/components/TextField';
import { ThemeSwatchCard } from '@/components/ThemeSwatchCard';
import { Txt } from '@/components/Text';
import { ApiRequestError, api } from '@/lib/api';
import { AVATARS } from '@/lib/avatars';
import { tGender, tLanguage, tPrompt, tTopic, useT } from '@/lib/i18n';
import { GENDERS, LANGUAGES, PROMPT_QUESTIONS, TOPICS } from '@/lib/options';
import { isPlausiblePhone, normalizePhone } from '@/lib/phone';
import type { Gender, Prompt } from '@/lib/types';
import { useAuth } from '@/store/auth';
import { palettes, radius, spacing } from '@/theme';
import { THEME_LIST, useTheme, useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';

// look, gender, languages, on-your-mind, about, phone, choose-your-colour.
const STEPS = 7;
const COLOUR_STEP = 6;
// Three prompts are offered during onboarding; users may answer any of them.
const WIZARD_PROMPTS = PROMPT_QUESTIONS.slice(0, 3);

function toggle(list: string[], item: string): string[] {
  return list.includes(item) ? list.filter((x) => x !== item) : [...list, item];
}

export default function OnboardWizard() {
  const { t } = useT();
  const { name: themeName, setTheme } = useTheme();
  const styles = useThemedStyles(makeStyles);
  const router = useRouter();
  const account = useAuth((s) => s.account);
  const refreshAccount = useAuth((s) => s.refreshAccount);
  const avatar = useAuth((s) => s.avatar);
  const setAvatar = useAuth((s) => s.setAvatar);

  const uploadAvatar = async () => {
    const perm = await ImagePicker.requestMediaLibraryPermissionsAsync();
    if (!perm.granted) {
      appAlert(t('ob.photosNeeded'), t('ob.photosNeededBody'));
      return;
    }
    try {
      const res = await ImagePicker.launchImageLibraryAsync({
        mediaTypes: ['images'],
        allowsEditing: true,
        aspect: [1, 1],
        quality: 0.7,
      });
      if (!res.canceled && res.assets[0]) setAvatar(res.assets[0].uri);
    } catch {
      /* picker failed to open: keep the wizard stable, user can retry */
    }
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

  // Android hardware back should step back through the wizard, not pop the whole
  // route (which would discard name/gender/languages/about/phone/theme). While
  // step > 0 we consume the event and go back one step; at step 0 we let the
  // default pop happen. Leak-free via useFocusEffect (mirrors useExitConfirm);
  // re-registered per step so the handler always sees the current step.
  useFocusEffect(
    useCallback(() => {
      if (Platform.OS !== 'android') return;
      const onBack = () => {
        if (step > 0) {
          setStep((s) => s - 1);
          return true; // handled; stay in the wizard
        }
        return false; // allow the default back (pop the route)
      };
      const sub = BackHandler.addEventListener('hardwareBackPress', onBack);
      return () => sub.remove();
    }, [step]),
  );

  const canNext =
    (step === 0 && name.trim().length >= 2) ||
    (step === 1 && gender !== null) ||
    (step === 2 && languages.length > 0) ||
    step === 3 ||
    (step === 4 && about.trim().length > 0) ||
    (step === 5 && isPlausiblePhone(normalizePhone(phone))) ||
    step === COLOUR_STEP;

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
        appAlert(t('ob.checkNumber'), e instanceof ApiRequestError ? e.message : t('ob.checkNumberBody'));
        return;
      }
      await refreshAccount();
      // The seeker agreement is the final onboarding gate before Home.
      router.replace('/(onboard)/agreement');
    } catch (e) {
      appAlert(t('ob.couldNotFinish'), e instanceof ApiRequestError ? e.message : 'Please try again');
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
        <ProgressBar progress={(step + 1) / STEPS} />
      </View>

      <KeyboardAwareScrollView
        contentContainerStyle={styles.content}
        footer={
          <View style={styles.footer}>
            {step > 0 && (
              <Button
                label={t('common.back')}
                variant="ghost"
                onPress={() => setStep((s) => s - 1)}
                style={styles.back}
              />
            )}
            <Button
              label={step === STEPS - 1 ? t('common.finish') : t('common.continue')}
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
            <Txt variant="title">{t('ob.look')}</Txt>
            <Txt variant="muted" style={styles.lead}>
              {t('ob.lookLead')}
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
                  {t('common.upload')}
                </Txt>
              </Pressable>
            </View>
            <TextField label={t('ob.displayName')} value={name} onChangeText={setName} maxLength={40} />
          </View>
        )}

        {step === 1 && (
          <View style={styles.step}>
            <Txt variant="title">{t('ob.gender')}</Txt>
            <Txt variant="muted" style={styles.lead}>
              {t('ob.genderLead')}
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
          </View>
        )}

        {step === 2 && (
          <View style={styles.step}>
            <Txt variant="title">{t('ob.languages')}</Txt>
            <Txt variant="muted" style={styles.lead}>
              {t('ob.languagesLead')}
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
          </View>
        )}

        {step === 3 && (
          <View style={styles.step}>
            <Txt variant="title">{t('ob.mind')}</Txt>
            <Txt variant="muted" style={styles.lead}>
              {t('ob.mindLead')}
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
          </View>
        )}

        {step === 4 && (
          <View style={styles.step}>
            <Txt variant="title">{t('ob.about')}</Txt>
            <Txt variant="muted" style={styles.lead}>
              {t('ob.aboutLead')}
            </Txt>
            <TextField
              label={t('ob.aboutMe')}
              value={about}
              onChangeText={setAbout}
              placeholder={t('ob.aboutPlaceholder')}
              maxLength={600}
              multiline
            />
            {WIZARD_PROMPTS.map((q, index) => (
              <TextField
                key={q}
                label={tPrompt(q, index)}
                value={answers[q] ?? ''}
                onChangeText={(text) => setAnswers((cur) => ({ ...cur, [q]: text }))}
                placeholder={t('ob.answerPlaceholder')}
                maxLength={280}
              />
            ))}
          </View>
        )}

        {step === 5 && (
          <View style={styles.step}>
            <Txt variant="title">{t('ob.phone')}</Txt>
            <Txt variant="muted" style={styles.lead}>
              {t('ob.phoneLead')}
            </Txt>
            <TextField
              label={t('ob.phoneLabel')}
              value={phone}
              onChangeText={setPhone}
              placeholder={t('ob.phonePlaceholder')}
              keyboardType="phone-pad"
            />
          </View>
        )}

        {step === COLOUR_STEP && (
          <View style={styles.step}>
            <Txt variant="title">{t('colour.title')}</Txt>
            <Txt variant="muted" style={styles.lead}>
              {t('colour.lead')}
            </Txt>
            <View style={styles.themeGrid}>
              {THEME_LIST.map((p) => (
                <View key={p.name} style={styles.themeCell}>
                  <ThemeSwatchCard
                    name={p.label}
                    primary={p.swatch}
                    ground={palettes[p.name].colors.bg}
                    selected={themeName === p.name}
                    onPress={() => setTheme(p.name)}
                  />
                </View>
              ))}
            </View>
          </View>
        )}
      </KeyboardAwareScrollView>
    </Screen>
  );
}

const makeStyles = (t: ThemedTokens) => StyleSheet.create({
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
    backgroundColor: t.colors.surfaceAlt,
    borderWidth: 2,
    borderColor: 'transparent',
  },
  avatarCellSel: { borderColor: t.colors.primary },
  avatarCellImg: { width: '100%', height: '100%' },
  avatarUpload: {
    backgroundColor: t.colors.primarySoft,
    alignItems: 'center',
    justifyContent: 'center',
  },
  avatarUploadPlus: { color: t.colors.primary, fontSize: 22, fontWeight: '800', lineHeight: 24 },
  avatarUploadTxt: { fontSize: 10 },
  chips: { flexDirection: 'row', flexWrap: 'wrap', gap: spacing.sm },
  themeGrid: { flexDirection: 'row', flexWrap: 'wrap', justifyContent: 'space-between', rowGap: spacing.md },
  themeCell: { width: '48%' },
  footer: { flexDirection: 'row', gap: spacing.md, paddingVertical: spacing.md },
  back: { flex: 1 },
  cont: { flex: 2 },
});
