import * as Notifications from 'expo-notifications';
import { Platform } from 'react-native';
import { api } from './api';

/**
 * Registers this device's FCM token with the backend so the listener can be
 * woken for incoming calls (M5 push-to-wake). No-ops gracefully until a
 * Firebase/FCM build is in place (requires google-services.json + EAS build).
 */
export async function registerForPush(): Promise<void> {
  if (Platform.OS !== 'android') return;
  try {
    const { status: existing } = await Notifications.getPermissionsAsync();
    let status = existing;
    if (status !== 'granted') {
      status = (await Notifications.requestPermissionsAsync()).status;
    }
    if (status !== 'granted') return;

    const token = await Notifications.getDevicePushTokenAsync();
    if (typeof token.data === 'string' && token.data.length > 0) {
      await api.registerDevice('android', token.data);
    }
  } catch {
    // FCM not configured yet, or running in Expo Go - safe to ignore.
  }
}
