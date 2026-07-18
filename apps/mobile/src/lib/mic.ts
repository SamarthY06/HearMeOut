// expo-camera exposes the mic permission helpers on the `Camera` object (they
// are not top-level named exports). This is the same module that owns the camera
// + mic prompts, so we use it for both up-front and in-call retry flows.
import { Camera } from 'expo-camera';

// Microphone permission lives in expo-camera (the same module that owns the
// camera + mic prompts). We use it up-front before a voice call and for the
// in-call "Allow microphone" retry, so the user is never dead-ended in Settings.
export interface MicPermission {
  granted: boolean;
  // Whether the OS will still show the in-app prompt. false = permanently
  // denied, so the only remaining path is the system Settings deep link.
  canAskAgain: boolean;
}

// Read the current mic permission without prompting.
export async function getMicPermission(): Promise<MicPermission> {
  try {
    const p = await Camera.getMicrophonePermissionsAsync();
    return { granted: p.granted, canAskAgain: p.canAskAgain };
  } catch {
    // Module unavailable (e.g. a simulator without the native module): don't
    // block the call, let the user continue and just listen.
    return { granted: false, canAskAgain: false };
  }
}

// Ask for the mic permission (only shows the OS prompt when canAskAgain).
export async function requestMicPermission(): Promise<MicPermission> {
  try {
    const p = await Camera.requestMicrophonePermissionsAsync();
    return { granted: p.granted, canAskAgain: p.canAskAgain };
  } catch {
    return { granted: false, canAskAgain: false };
  }
}

// Ensure the mic is granted before entering a call: check first, then ask once
// if we still can. Never throws, so the caller can always choose to continue
// (muted) when it comes back not granted.
export async function ensureMicPermission(): Promise<MicPermission> {
  const current = await getMicPermission();
  if (current.granted || !current.canAskAgain) return current;
  return requestMicPermission();
}
