import notifee, {
  AndroidForegroundServiceType,
  AndroidImportance,
  AndroidVisibility,
} from '@notifee/react-native';
import { Platform } from 'react-native';

/**
 * Android foreground service for live voice calls.
 *
 * Without a running foreground service Android suspends the app process shortly
 * after it is backgrounded, which drops the LiveKit connection and kills the
 * call. A `microphone`-typed foreground service (see plugins/withCallForegroundService)
 * keeps the process, mic, and socket alive until the call ends.
 *
 * The ongoing notification is mandatory (Android shows it for any foreground
 * service). We keep the copy generic and purpose-free for discretion, and cancel
 * it the instant the call ends. No-op on iOS, which keeps calls alive via the
 * `audio` UIBackgroundMode + the LiveKit audio session.
 */
const CHANNEL_ID = 'ongoing';
const NOTIF_ID = 'active-call';

let registered = false;
let channelReady = false;

// Register the long-lived foreground-service task exactly once, at module load
// (before any call can start). The task promise is intentionally never resolved:
// notifee keeps the service running until stopForegroundService() is called.
export function registerCallForegroundService(): void {
  if (Platform.OS !== 'android' || registered) return;
  registered = true;
  notifee.registerForegroundService(() => new Promise<void>(() => {}));
}

async function ensureChannel(): Promise<void> {
  if (channelReady) return;
  await notifee.createChannel({
    id: CHANNEL_ID,
    name: 'Ongoing',
    // LOW = no sound, no heads-up pop; SECRET hides it from the lock screen.
    importance: AndroidImportance.LOW,
    visibility: AndroidVisibility.SECRET,
  });
  channelReady = true;
}

// Start the microphone foreground service for an active call. Safe to call more
// than once (notifee updates the existing notification).
export async function startCallForegroundService(): Promise<void> {
  if (Platform.OS !== 'android') return;
  try {
    await ensureChannel();
    await notifee.displayNotification({
      id: NOTIF_ID,
      // Generic, purpose-free copy: reveals nothing about the app beyond its name
      // (which Android attaches to every notification regardless).
      title: 'Hear Me Out',
      body: 'Ongoing',
      android: {
        channelId: CHANNEL_ID,
        asForegroundService: true,
        foregroundServiceTypes: [
          AndroidForegroundServiceType.FOREGROUND_SERVICE_TYPE_MICROPHONE,
        ],
        ongoing: true,
        onlyAlertOnce: true,
        // The monochrome icon the expo-notifications plugin installs as a drawable.
        smallIcon: 'notification_icon',
        pressAction: { id: 'default' },
      },
    });
  } catch {
    // Best-effort: a failure to hold the service must never break the call
    // itself (the call still works while foregrounded).
  }
}

// Stop the service and remove the ongoing notification (auto-dismiss on call end).
export async function stopCallForegroundService(): Promise<void> {
  if (Platform.OS !== 'android') return;
  try {
    await notifee.stopForegroundService();
  } catch {
    /* best-effort */
  }
  try {
    await notifee.cancelNotification(NOTIF_ID);
  } catch {
    /* best-effort */
  }
}
