import { registerGlobals } from '@livekit/react-native';
import { registerCallForegroundService } from './foregroundCall';

// Installs WebRTC globals required by LiveKit. Must run once before any call.
registerGlobals();

// Register the Android call foreground-service task at app load, before any call
// can start it (notifee requires the task to be registered up front).
registerCallForegroundService();
