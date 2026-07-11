import { Redirect } from 'expo-router';
import { ActivityIndicator, View } from 'react-native';
import { useAuth } from '@/store/auth';
import { useTheme } from '@/theme/ThemeProvider';

export default function Index() {
  const { hydrated, tokens, account } = useAuth();
  const { colors } = useTheme();

  if (!hydrated) {
    return (
      <View style={{ flex: 1, alignItems: 'center', justifyContent: 'center', backgroundColor: colors.bg }}>
        <ActivityIndicator color={colors.primary} size="large" />
      </View>
    );
  }
  if (!tokens) return <Redirect href="/(auth)/welcome" />;
  if (account && !account.onboarded) return <Redirect href="/(onboard)/path" />;
  // The seeker agreement is the last onboarding gate; enforce it on restart too.
  if (account && account.onboarded && !account.seeker_agreement_accepted) {
    return <Redirect href="/(onboard)/agreement" />;
  }
  return <Redirect href="/(app)/home" />;
}
