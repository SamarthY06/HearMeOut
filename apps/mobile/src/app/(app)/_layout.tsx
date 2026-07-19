import { Redirect, Stack, useRouter, useSegments } from 'expo-router';
import { useEffect } from 'react';
import { ListenerOfferHost } from '@/components/ListenerOfferHost';
import {
  registerNotificationListeners,
  setupNotificationChannels,
} from '@/lib/notifications';
import { registerForPush } from '@/lib/push';
import { useAuth } from '@/store/auth';
import { useTheme } from '@/theme/ThemeProvider';

export default function AppLayout() {
  const { hydrated, tokens, account } = useAuth();
  const { colors } = useTheme();
  const router = useRouter();
  const segments = useSegments();
  // The crisis screen is a safety lifeline; it stays reachable even before
  // identity verification is complete.
  const onCrisis = segments[segments.length - 1] === 'crisis';

  useEffect(() => {
    if (tokens) void registerForPush();
  }, [tokens]);

  // Android channels + tap/received listeners. registerForPush already requests
  // POST_NOTIFICATIONS permission (Android 13+) via requestPermissionsAsync, so
  // by the time channels are created the user has been prompted.
  useEffect(() => {
    void setupNotificationChannels();
    const dispose = registerNotificationListeners(router);
    return dispose;
  }, [router]);

  if (hydrated && !tokens) {
    return <Redirect href="/(auth)/sign-in" />;
  }
  if (hydrated && tokens && account && !account.onboarded) {
    return <Redirect href="/(onboard)/path" />;
  }
  // The seeker agreement is now on-demand (prompted the first time someone taps
  // "Talk"), NOT a hard entry gate: a listener-only user should not have to accept
  // the seeker terms just to reach Home. Home routes to /(onboard)/agreement when
  // they choose to seek, and the backend enforces it too.
  // Seekers enter the app once onboarded (the wizard confirms their email, the
  // light "phone + email" gate). Strong identity verification (selfie/liveness +
  // social) is required only to BECOME A LISTENER and go online; that's enforced
  // server-side on the availability endpoint and surfaced in the listener flow.
  void onCrisis;
  return (
    <>
      <Stack screenOptions={{ headerShown: false, contentStyle: { backgroundColor: colors.bg } }} />
      {/* Global incoming-offer host: renders the accept/pass card on ANY screen
          while a verified listener is online (no-op for everyone else). */}
      <ListenerOfferHost />
    </>
  );
}
