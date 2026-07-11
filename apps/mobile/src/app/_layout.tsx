import '@/lib/setup';

import { Stack } from 'expo-router';
import { useEffect } from 'react';
import { StatusBar } from 'expo-status-bar';
import { SafeAreaProvider } from 'react-native-safe-area-context';
import { GestureHandlerRootView } from 'react-native-gesture-handler';
import { KeyboardProvider } from 'react-native-keyboard-controller';
import * as SplashScreen from 'expo-splash-screen';
import {
  useFonts,
  PlusJakartaSans_600SemiBold,
  PlusJakartaSans_700Bold,
  PlusJakartaSans_800ExtraBold,
} from '@expo-google-fonts/plus-jakarta-sans';
import { Inter_400Regular, Inter_500Medium, Inter_600SemiBold } from '@expo-google-fonts/inter';
import {
  Newsreader_500Medium,
  Newsreader_600SemiBold,
  Newsreader_700Bold,
  Newsreader_500Medium_Italic,
} from '@expo-google-fonts/newsreader';
import { AppAlertHost } from '@/components/AppAlert';
import { hydrateLang } from '@/lib/i18n';
import { setNotificationHandler } from '@/lib/notifications';
import { useAuth } from '@/store/auth';
import { hydrateTheme, useTheme } from '@/theme/ThemeProvider';

void SplashScreen.preventAutoHideAsync();

// Install the foreground-presentation handler once, before any notification can
// arrive, so delivered pushes actually show while the app is open.
setNotificationHandler();

export default function RootLayout() {
  const hydrate = useAuth((s) => s.hydrate);
  const [fontsLoaded] = useFonts({
    PlusJakartaSans_600SemiBold,
    PlusJakartaSans_700Bold,
    PlusJakartaSans_800ExtraBold,
    Inter_400Regular,
    Inter_500Medium,
    Inter_600SemiBold,
    Newsreader_500Medium,
    Newsreader_600SemiBold,
    Newsreader_700Bold,
    Newsreader_500Medium_Italic,
  });

  useEffect(() => {
    void hydrate();
    void hydrateLang();
    void hydrateTheme();
  }, [hydrate]);

  useEffect(() => {
    // Keep the splash up until the branded fonts are ready, so the app never
    // flashes in the bare system font first.
    if (fontsLoaded) void SplashScreen.hideAsync();
  }, [fontsLoaded]);

  if (!fontsLoaded) return null;

  return <ThemedRoot />;
}

// ThemedRoot reads the active theme so a runtime theme switch re-renders the
// whole tree from the root down (backgrounds + status bar included).
function ThemedRoot() {
  const { colors } = useTheme();
  return (
    <GestureHandlerRootView style={{ flex: 1, backgroundColor: colors.bg }}>
      <KeyboardProvider>
        <SafeAreaProvider>
          <StatusBar style="dark" />
          <Stack screenOptions={{ headerShown: false, contentStyle: { backgroundColor: colors.bg } }} />
          <AppAlertHost />
        </SafeAreaProvider>
      </KeyboardProvider>
    </GestureHandlerRootView>
  );
}
