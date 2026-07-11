import { Redirect, Stack } from 'expo-router';
import { useAuth } from '@/store/auth';
import { useTheme } from '@/theme/ThemeProvider';

export default function OnboardLayout() {
  const { hydrated, tokens, account } = useAuth();
  const { colors } = useTheme();

  if (hydrated && !tokens) return <Redirect href="/(auth)/sign-in" />;
  // Leave onboarding once the profile is complete AND the seeker agreement is
  // accepted, mirroring the (app)/_layout gate. Keying off verification_status
  // was dead for seekers (never 'verified') and could form an infinite redirect
  // loop with the app layout's agreement gate.
  if (hydrated && account?.onboarded && account.seeker_agreement_accepted) {
    return <Redirect href="/(app)/home" />;
  }
  return (
    <Stack screenOptions={{ headerShown: false, contentStyle: { backgroundColor: colors.bg } }} />
  );
}
