import * as Notifications from 'expo-notifications';
import { Platform } from 'react-native';
import { api } from './api';

/**
 * Registers this device's push token with the backend so the listener can be
 * woken for incoming sessions. On Android this is an FCM token; on iOS it is
 * the APNs device token (also sent via FCM if Firebase is configured, but the
 * raw APNs token works for direct push via our backend).
 *
 * No-ops gracefully when push credentials are not yet configured (dev builds,
 * Expo Go, or Simulator which has no push token).
 */
export async function registerForPush(): Promise<void> {
  try {
    const { status: existing } = await Notifications.getPermissionsAsync();
    let status = existing;
    if (status !== 'granted') {
      const { status: asked } = await Notifications.requestPermissionsAsync({
        ios: {
          allowAlert: true,
          allowBadge: true,
          allowSound: true,
        },
      });
      status = asked;
    }
    if (status !== 'granted') return;

    const token = await Notifications.getDevicePushTokenAsync();
    if (typeof token.data !== 'string' || token.data.length === 0) return;

    const platform = Platform.OS === 'ios' ? 'ios' : 'android';
    await api.registerDevice(platform, token.data);
  } catch {
    // Push not configured yet (no APNs key / google-services.json) or running
    // in Expo Go / Simulator - safe to ignore.
  }
}
