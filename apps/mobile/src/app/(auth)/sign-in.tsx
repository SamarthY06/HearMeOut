import { useRouter } from 'expo-router';
import { useEffect, useState } from 'react';
import { Platform, StyleSheet, View } from 'react-native';
import * as AppleAuthentication from 'expo-apple-authentication';
import {
  GoogleSignin,
  statusCodes,
} from '@react-native-google-signin/google-signin';
import { appAlert } from '@/components/AppAlert';
import { BreathingOrb } from '@/components/BreathingOrb';
import { Button } from '@/components/Button';
import { KeyboardAwareScrollView } from '@/components/KeyboardAwareScrollView';
import { Screen } from '@/components/Screen';
import { TextField } from '@/components/TextField';
import { Txt } from '@/components/Text';
import { ApiRequestError } from '@/lib/api';
import { config } from '@/lib/config';
import { useAuth } from '@/store/auth';
import { spacing } from '@/theme';

// Sign-in: Google (both platforms) + Sign in with Apple (iOS). Identity is the
// social account; a phone number is collected later in onboarding as a contact
// detail, not a login. A gated dev button covers QA before real Google creds.
export default function SignInScreen() {
  const router = useRouter();
  const loginWithGoogle = useAuth((s) => s.loginWithGoogle);
  const loginWithApple = useAuth((s) => s.loginWithApple);
  const loginDev = useAuth((s) => s.loginDev);
  const [busy, setBusy] = useState<null | 'google' | 'apple' | 'dev'>(null);
  const [devEmail, setDevEmail] = useState('');
  const [appleAvailable, setAppleAvailable] = useState(false);

  useEffect(() => {
    GoogleSignin.configure({
      webClientId: config.googleWebClientId,
      iosClientId: config.googleIosClientId || undefined,
    });
    if (Platform.OS === 'ios') {
      AppleAuthentication.isAvailableAsync().then(setAppleAvailable).catch(() => {});
    }
  }, []);

  const afterLogin = () => router.replace('/');

  const onGoogle = async () => {
    setBusy('google');
    try {
      await GoogleSignin.hasPlayServices();
      const res = await GoogleSignin.signIn();
      const idToken = res.data?.idToken ?? null;
      if (!idToken) throw new Error('No Google token returned');
      await loginWithGoogle(idToken);
      afterLogin();
    } catch (e: unknown) {
      const code = (e as { code?: string })?.code;
      if (code === statusCodes.SIGN_IN_CANCELLED) return; // user backed out
      appAlert('Could not sign in', errMsg(e));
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
      appAlert('Could not sign in', errMsg(e));
    } finally {
      setBusy(null);
    }
  };

  const onDev = async () => {
    if (!devEmail.trim()) {
      appAlert('Enter a test email');
      return;
    }
    setBusy('dev');
    try {
      await loginDev(devEmail.trim());
      afterLogin();
    } catch (e: unknown) {
      appAlert('Could not sign in', errMsg(e));
    } finally {
      setBusy(null);
    }
  };

  return (
    <Screen>
      <KeyboardAwareScrollView contentContainerStyle={styles.container}>
        <View style={styles.brand}>
          <BreathingOrb size={44} />
        </View>
        <View style={styles.header}>
          <Txt variant="title">Hear Me Out</Txt>
          <Txt variant="muted" style={styles.subtitle}>
            A safe, anonymous space to talk, or to listen. Sign in to begin, your
            name and details are never shown to anyone.
          </Txt>
        </View>

        <View style={styles.actions}>
          <Button
            label="Continue with Google"
            onPress={onGoogle}
            loading={busy === 'google'}
            disabled={busy !== null && busy !== 'google'}
          />
          {Platform.OS === 'ios' && appleAvailable && (
            <Button
              label="Continue with Apple"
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
              Test build sign-in
            </Txt>
            <TextField
              label="Email"
              value={devEmail}
              onChangeText={setDevEmail}
              placeholder="tester@example.com"
              autoCapitalize="none"
              keyboardType="email-address"
            />
            <Button
              label="Continue (test)"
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
  return 'Please try again.';
}

const styles = StyleSheet.create({
  container: { flexGrow: 1, justifyContent: 'center', gap: spacing.xl },
  brand: { alignItems: 'center', marginBottom: spacing.md },
  header: { gap: spacing.md },
  subtitle: { lineHeight: 22 },
  actions: { gap: spacing.md },
  devBox: {
    marginTop: spacing.xl,
    paddingTop: spacing.lg,
    borderTopWidth: 1,
    borderTopColor: 'rgba(255,255,255,0.1)',
    gap: spacing.sm,
  },
  devLabel: { fontSize: 12, textTransform: 'uppercase', letterSpacing: 0.8 },
});
