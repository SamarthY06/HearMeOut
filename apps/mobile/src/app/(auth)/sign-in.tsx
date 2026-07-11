import { useRouter } from 'expo-router';
import { useEffect, useState } from 'react';
import { Platform, StyleSheet, View } from 'react-native';
import * as AppleAuthentication from 'expo-apple-authentication';
import {
  GoogleSignin,
  statusCodes,
} from '@react-native-google-signin/google-signin';
import { appAlert } from '@/components/AppAlert';
import { BrandMark, Wordmark } from '@/components/BrandMark';
import { Button } from '@/components/Button';
import { KeyboardAwareScrollView } from '@/components/KeyboardAwareScrollView';
import { Screen } from '@/components/Screen';
import { TextField } from '@/components/TextField';
import { Txt } from '@/components/Text';
import { ApiRequestError } from '@/lib/api';
import { config } from '@/lib/config';
import { t, useT } from '@/lib/i18n';
import { useAuth } from '@/store/auth';
import { spacing } from '@/theme';
import { useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';

// Sign-in: Google (both platforms) + Sign in with Apple (iOS). Identity is the
// social account; a phone number is collected later in onboarding as a contact
// detail, not a login. A gated dev button covers QA before real Google creds.
export default function SignInScreen() {
  const { t } = useT();
  const styles = useThemedStyles(makeStyles);
  const router = useRouter();
  const loginWithGoogle = useAuth((s) => s.loginWithGoogle);
  const loginWithApple = useAuth((s) => s.loginWithApple);
  const loginDev = useAuth((s) => s.loginDev);
  const [busy, setBusy] = useState<null | 'google' | 'apple' | 'dev'>(null);
  const [devEmail, setDevEmail] = useState('');
  const [appleAvailable, setAppleAvailable] = useState(false);

  useEffect(() => {
    // Google Sign-In on iOS needs an iosClientId (or a GoogleService-Info.plist).
    // Until the real creds exist, calling configure() there throws and redboxes
    // the whole screen, so skip it on iOS when no iosClientId is set. The dev/test
    // login and Apple sign-in still work. Android configures fine with webClientId.
    try {
      // Without a real OAuth Web client id, Android's native sign-in returns a
      // cryptic DEVELOPER_ERROR. Skip configure() when it's unset so we can show
      // a clear message on tap instead (see onGoogle). iOS additionally needs an
      // iosClientId, so gate on that there too.
      if (config.googleWebClientId && (Platform.OS !== 'ios' || config.googleIosClientId)) {
        GoogleSignin.configure({
          webClientId: config.googleWebClientId,
          iosClientId: config.googleIosClientId || undefined,
        });
      }
    } catch {
      /* Google unavailable (missing creds); dev + Apple login still work */
    }
    if (Platform.OS === 'ios') {
      AppleAuthentication.isAvailableAsync().then(setAppleAvailable).catch(() => {});
    }
  }, []);

  const afterLogin = () => router.replace('/');

  const onGoogle = async () => {
    // Guard the not-yet-configured build: a real OAuth Web client id (and its
    // matching SHA-1 in Google Cloud) is required, else signIn() throws
    // DEVELOPER_ERROR. Point testers at the dev login until creds land.
    if (!config.googleWebClientId) {
      appAlert(t('auth.failTitle'), t('auth.googleUnconfigured'));
      return;
    }
    setBusy('google');
    try {
      await GoogleSignin.hasPlayServices();
      // Clear any cached Google session first so the account chooser ALWAYS
      // appears. Without this the SDK silently reuses the last-used account (no
      // picker): a user with several Google accounts can't switch, and signing
      // in again after logout or account deletion silently reuses the same
      // identity. signOut() only clears the local session, it does not revoke.
      try {
        await GoogleSignin.signOut();
      } catch {
        /* no prior Google session to clear */
      }
      const res = await GoogleSignin.signIn();
      const idToken = res.data?.idToken ?? null;
      if (!idToken) throw new Error('No Google token returned');
      await loginWithGoogle(idToken);
      afterLogin();
    } catch (e: unknown) {
      const code = (e as { code?: string })?.code;
      if (code === statusCodes.SIGN_IN_CANCELLED) return; // user backed out
      appAlert(t('auth.failTitle'), errMsg(e));
    } finally {
      setBusy(null);
    }
  };

  const onApple = async () => {
    setBusy('apple');
    try {
      const cred = await AppleAuthentication.signInAsync({
        requestedScopes: [
          AppleAuthentication.AppleAuthenticationScope.FULL_NAME,
          AppleAuthentication.AppleAuthenticationScope.EMAIL,
        ],
      });
      if (!cred.identityToken) throw new Error('No Apple token returned');
      await loginWithApple(cred.identityToken);
      afterLogin();
    } catch (e: unknown) {
      if ((e as { code?: string })?.code === 'ERR_REQUEST_CANCELED') return;
      appAlert(t('auth.failTitle'), errMsg(e));
    } finally {
      setBusy(null);
    }
  };

  const onDev = async () => {
    if (!devEmail.trim()) {
      appAlert(t('auth.enterEmail'));
      return;
    }
    setBusy('dev');
    try {
      await loginDev(devEmail.trim());
      afterLogin();
    } catch (e: unknown) {
      appAlert(t('auth.failTitle'), errMsg(e));
    } finally {
      setBusy(null);
    }
  };

  return (
    <Screen>
      <KeyboardAwareScrollView contentContainerStyle={styles.container}>
        <View style={styles.brand}>
          <BrandMark size={64} />
          <Wordmark size={26} />
          <Txt variant="muted" style={styles.subtitle}>
            {t('auth.subtitle')}
          </Txt>
        </View>

        <View style={styles.actions}>
          <Button
            label={t('auth.google')}
            onPress={onGoogle}
            loading={busy === 'google'}
            disabled={busy !== null && busy !== 'google'}
          />
          {Platform.OS === 'ios' && appleAvailable && (
            <Button
              label={t('auth.apple')}
              variant="secondary"
              onPress={onApple}
              loading={busy === 'apple'}
              disabled={busy !== null && busy !== 'apple'}
            />
          )}
        </View>

        {config.allowDevLogin && (
          <View style={styles.devBox}>
            <Txt variant="muted" style={styles.devLabel}>
              {t('auth.testSignIn')}
            </Txt>
            <TextField
              label={t('auth.email')}
              value={devEmail}
              onChangeText={setDevEmail}
              placeholder={t('auth.emailPlaceholder')}
              autoCapitalize="none"
              keyboardType="email-address"
            />
            <Button
              label={t('auth.testContinue')}
              variant="ghost"
              onPress={onDev}
              loading={busy === 'dev'}
              disabled={busy !== null && busy !== 'dev'}
            />
          </View>
        )}
      </KeyboardAwareScrollView>
    </Screen>
  );
}

function errMsg(e: unknown): string {
  if (e instanceof ApiRequestError) return e.message;
  if (e instanceof Error) return e.message;
  return t('auth.tryAgain');
}

const makeStyles = (t: ThemedTokens) => StyleSheet.create({
  container: { flexGrow: 1, justifyContent: 'center', gap: spacing.xl },
  brand: { alignItems: 'center', gap: spacing.md },
  subtitle: { lineHeight: 22, textAlign: 'center', maxWidth: 320 },
  actions: { gap: spacing.md },
  devBox: {
    marginTop: spacing.xl,
    paddingTop: spacing.lg,
    borderTopWidth: 1,
    borderTopColor: t.colors.border,
    gap: spacing.sm,
  },
  devLabel: { fontSize: 12, textTransform: 'uppercase', letterSpacing: 0.8 },
});
