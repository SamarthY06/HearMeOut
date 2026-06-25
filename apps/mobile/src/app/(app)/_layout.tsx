import { Redirect, Stack, useSegments } from 'expo-router';
import { useEffect } from 'react';
import { registerForPush } from '@/lib/push';
import { useAuth } from '@/store/auth';
import { colors } from '@/theme';

export default function AppLayout() {
  const { hydrated, tokens, account } = useAuth();
  const segments = useSegments();
  // The crisis screen is a safety lifeline; it stays reachable even before
  // identity verification is complete.
  const onCrisis = segments[segments.length - 1] === 'crisis';

  useEffect(() => {
    if (tokens) void registerForPush();
  }, [tokens]);

  if (hydrated && !tokens) {
    return <Redirect href="/(auth)/phone" />;
  }
  if (hydrated && tokens && account && !account.onboarded) {
    return <Redirect href="/(onboard)/wizard" />;
  }
  // Everyone must pass identity verification before browsing or connecting.
  if (
    hydrated &&
    tokens &&
    account &&
    account.onboarded &&
    account.verification_status !== 'verified' &&
    !onCrisis
  ) {
    return <Redirect href="/(onboard)/pending" />;
  }
  return (
    <Stack screenOptions={{ headerShown: false, contentStyle: { backgroundColor: colors.bg } }} />
  );
}
