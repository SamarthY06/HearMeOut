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
  // Seeker agreement is on-demand now (prompted on first "Talk"), not a restart
  // gate, so a listener-only user lands straight on Home.
  return <Redirect href="/(app)/home" />;
}
