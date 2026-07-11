import { useCallback } from 'react';
import { BackHandler, Platform } from 'react-native';
import { useFocusEffect } from 'expo-router';
import { appAlert } from '@/components/AppAlert';
import { useT } from '@/lib/i18n';

/**
 * Intercepts the Android hardware back button on a top-level screen and asks for
 * confirmation before leaving the app, instead of silently exiting. iOS has no
 * hardware back, so this is a no-op there. Only active while the screen is
 * focused, so nested screens keep normal back behaviour.
 *
 * Note: intentionally separate from QuickExit, which must exit instantly with NO
 * prompt (a safety escape hatch).
 */
export function useExitConfirm() {
  const { t } = useT();
  useFocusEffect(
    useCallback(() => {
      if (Platform.OS !== 'android') return;
      const onBack = () => {
        appAlert(t('exit.title'), t('exit.body'), [
          { text: t('exit.stay'), style: 'cancel' },
          { text: t('exit.confirm'), style: 'destructive', onPress: () => BackHandler.exitApp() },
        ]);
        return true; // handled; prevent the default exit
      };
      const sub = BackHandler.addEventListener('hardwareBackPress', onBack);
      return () => sub.remove();
    }, [t]),
  );
}
