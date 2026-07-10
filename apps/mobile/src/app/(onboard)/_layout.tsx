import { Redirect, Stack } from 'expo-router';
import { useAuth } from '@/store/auth';
import { useTheme } from '@/theme/ThemeProvider';

export default function OnboardLayout() {
  const { hydrated, tokens, account } = useAuth();
  const { colors } = useTheme();

  if (hydrated && !tokens) return <Redirect href="/(auth)/sign-in" />;
  // Only leave onboarding once the profile is complete AND identity verified;
  // an onboarded-but-unverified account stays here on the pending screen.
  if (hydrated && account?.onboarded && account.verification_status === 'verified') {
    return <Redirect href="/(app)/home" />;
  }
  return (
    <Stack screenOptions={{ headerShown: false, contentStyle: { backgroundColor: colors.bg } }} />
  );
}
