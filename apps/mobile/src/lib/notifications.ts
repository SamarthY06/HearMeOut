import * as Notifications from 'expo-notifications';
import { Platform } from 'react-native';
import type { useRouter } from 'expo-router';
import { t } from './i18n';

type Router = ReturnType<typeof useRouter>;

/**
 * Notification display layer. Registration (device token -> backend) lives in
 * push.ts; this module makes DELIVERED pushes actually appear and be tappable.
 *
 * The backend sends the incoming-call wake as a DATA-ONLY FCM message (no
 * notification block, see services/server/internal/push/fcm.go), so nothing is
 * shown by the OS on its own. We surface it ourselves: a foreground data
 * message is caught by the received-listener and re-presented as a local,
 * heads-up notification on the high-importance "calls" channel.
 *
 * Everything is wrapped so Expo Go / Simulator / a missing native module can
 * never crash the app (mirrors the swallow-error style in push.ts).
 */

// Android channel ids. "default" for generic pings, "calls" for the heads-up,
// full-importance incoming-call ring.
export const DEFAULT_CHANNEL = 'default';
export const CALLS_CHANNEL = 'calls';

// Marker we stamp on the local notification WE present, so re-catching it in the
// received-listener does not cause an infinite re-present loop.
const LOCAL_MARK = '__hmoLocal';

// The incoming-call payload as it arrives over FCM data (all values are strings
// on the wire; see buildFCMMessage in push.go). Fields are optional/defensive.
type CallData = {
  type?: string;
  sessionId?: string;
  callerAlias?: string;
  expiresInSec?: string;
  [key: string]: unknown;
};

let handlerSet = false;

/**
 * Install the foreground-presentation handler ONCE. Without this, notifications
 * delivered while the app is foregrounded are silently swallowed by the OS.
 * Safe to call multiple times (guarded) and at module-load time.
 */
export function setNotificationHandler(): void {
  if (handlerSet) return;
  handlerSet = true;
  try {
    Notifications.setNotificationHandler({
      handleNotification: async () => ({
        shouldShowBanner: true,
        shouldShowList: true,
        shouldPlaySound: true,
        shouldSetBadge: false,
      }),
    });
  } catch {
    // Module unavailable (Expo Go / bare) - safe to ignore.
  }
}

/**
 * Create the Android notification channels. A channel MUST exist before any
 * notification can display on Android 8+; the "calls" channel uses MAX
 * importance so an incoming call pops as a heads-up. No-op on iOS.
 */
export async function setupNotificationChannels(): Promise<void> {
  if (Platform.OS !== 'android') return;
  try {
    await Notifications.setNotificationChannelAsync(DEFAULT_CHANNEL, {
      name: t('notif.channel.default'),
      importance: Notifications.AndroidImportance.MAX,
      lockscreenVisibility: Notifications.AndroidNotificationVisibility.PUBLIC,
    });
    await Notifications.setNotificationChannelAsync(CALLS_CHANNEL, {
      name: t('notif.channel.calls'),
      importance: Notifications.AndroidImportance.MAX,
      lockscreenVisibility: Notifications.AndroidNotificationVisibility.PUBLIC,
      enableVibrate: true,
      vibrationPattern: [0, 250, 250, 250],
      bypassDnd: false,
    });
  } catch {
    // Channels unavailable (Expo Go / non-Android) - safe to ignore.
  }
}

function isIncomingCall(data: CallData | undefined): data is CallData {
  return !!data && data.type === 'incoming_call';
}

// Present a visible, heads-up incoming-call notification from a data-only push.
async function presentIncomingCall(data: CallData): Promise<void> {
  try {
    const caller = (typeof data.callerAlias === 'string' && data.callerAlias) || t('common.anonymous');
    await Notifications.scheduleNotificationAsync({
      content: {
        title: t('notif.call.title'),
        body: t('notif.call.body', { name: caller }),
        sound: true,
        priority: Notifications.AndroidNotificationPriority.MAX,
        data: { ...data, [LOCAL_MARK]: true },
      },
      trigger: Platform.OS === 'android' ? { channelId: CALLS_CHANNEL } : null,
    });
  } catch {
    // Presenting failed (module missing) - safe to ignore.
  }
}

// Route the app in response to a tapped notification.
function routeForData(router: Router, data: CallData | undefined): void {
  try {
    const type = data?.type;
    // incoming_call wakes the listener onto Home where the pending-offer poll
    // surfaces the accept/pass card; the offer pushes (session.offered and its
    // aliases) are the match-offer, and the global ListenerOfferHost surfaces its
    // card on any screen (its on-active pendingOffer fetch shows it after a cold
    // start). All just need the app brought forward onto a valid screen; the host
    // then fetches the pending offer and shows the accept card.
    if (
      type === 'incoming_call' ||
      type === 'session.offered' ||
      type === 'session.offer' ||
      type === 'offer'
    ) {
      router.push('/(app)/home');
      return;
    }
    // Unknown notification type: ignore (do not navigate).
  } catch {
    // Router not ready - safe to ignore.
  }
}

/**
 * Register the received/response listeners. Returns a cleanup function that
 * removes both subscriptions. Call from a top-level effect and dispose on
 * unmount so listeners are never double-registered.
 */
export function registerNotificationListeners(router: Router): () => void {
  let receivedSub: Notifications.EventSubscription | undefined;
  let responseSub: Notifications.EventSubscription | undefined;
  try {
    // Foreground / data messages: if this is our incoming-call data push (and
    // not the local notification we already presented), surface it ourselves.
    receivedSub = Notifications.addNotificationReceivedListener((notification) => {
      try {
        const content = notification.request.content;
        const data = content.data as CallData | undefined;
        if (data && data[LOCAL_MARK]) return; // our own local notification
        if (isIncomingCall(data)) {
          // A data-only push has no OS-rendered title/body; re-present it so it
          // is actually visible. If it already carries content (future
          // notification-block pushes), the OS shows it and we skip.
          if (!content.title && !content.body) void presentIncomingCall(data);
        }
      } catch {
        /* ignore malformed payloads */
      }
    });

    // Tap handling: route into the app based on the data payload.
    responseSub = Notifications.addNotificationResponseReceivedListener((response) => {
      try {
        const data = response.notification.request.content.data as CallData | undefined;
        routeForData(router, data);
      } catch {
        /* ignore malformed payloads */
      }
    });
  } catch {
    // Listeners unavailable (Expo Go / bare) - safe to ignore.
  }

  return () => {
    try {
      receivedSub?.remove();
      responseSub?.remove();
    } catch {
      /* already removed */
    }
  };
}
