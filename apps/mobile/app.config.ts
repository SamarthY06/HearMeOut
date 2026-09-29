import type { ExpoConfig, ConfigContext } from 'expo/config';

// Hear Me Out - anonymous emotional support (Android-first).
// Env is supplied at build time via EXPO_PUBLIC_* vars (see src/lib/config.ts).
export default ({ config }: ConfigContext): ExpoConfig => ({
  ...config,
  name: 'HearMeOut',
  slug: 'hear-me-out',
  owner: 'hearmeoutv1',
  version: '1.0.0',
  orientation: 'portrait',
  icon: './assets/images/icon.png',
  scheme: 'hearmeout',
  userInterfaceStyle: 'automatic',
  // Over-the-air updates (EAS Update): JS-only fixes ship without a store rebuild.
  // runtimeVersion tracks the app version, so a native/version bump requires a new
  // binary while JS changes on the same version reach installed apps via `eas update`.
  updates: {
    url: 'https://u.expo.dev/b0c5c789-0170-44d3-887e-c3facd02b044',
  },
  runtimeVersion: {
    policy: 'appVersion',
  },
  android: {
    package: 'com.hearmeout.app',
    // versionCode is managed locally (eas.json appVersionSource=local). Bump on
    // every Play upload; 14 added scroll fix + pending-poll, 15 makes the seeker
    // agreement on-demand (prompted on first "Talk", not forced at onboarding) +
    // the 403 agreement-required routing, 16 ships the chat keyboard-controller
    // fix (composer no longer hidden + auto-scroll on send/keyboard) + intake sheet
    // scroll; 17 makes conversations persistent threads (ending a call drops back
    // into the chat instead of closing the session — text anytime + call again).
    // 18 adds the microphone foreground service so voice calls survive the app
    // being backgrounded (needs a native build; not OTA-able). 19 ships the
    // matcher/presence/report/keyboard/cash-out batch (hybrid fan-out matching,
    // gender filter fix, sticky online toggle, never-match on report, durable
    // chat history, keyboard auto-scroll everywhere, visible UPI cash-out).
    // 20 simplifies payout to a single on-demand "Withdraw now" (drops the
    // weekly/instant cadence toggle + the never-implemented fee copy).
    // 21 fixes the intake sheet layout (chips/scroll/hidden buttons), makes the
    // incoming-request popup global (any screen + notification tap), and uncrops
    // the companion avatars.
    // 22 ships the async-thread batch (call-anytime grant + seeker call button,
    // exit-chat note, People opens the existing thread, offer push carries its
    // data block) and pins expo-camera to 56.0.7 (fixes an iOS launch crash), so
    // it needs a native build rather than OTA.
    // 23 adds the intake-sheet cleanup (drop the redundant Cancel button, tap
    // outside to dismiss) on top of the 22 batch.
    // 24 adds the listener-side conversations inbox (a listener's People tab now
    // shows the seekers they've talked to, so they can reopen and reply).
    // 25 ships multi-chat matching (a listener holds several chats at once but is
    // matched to only one live call at a time; a second caller is politely
    // rejected with listener_on_call so they can schedule over chat).
    // 26 opens the session when a seeker's cancel loses to a listener's accept
    // (server now returns already_matched instead of refunding a live call).
    // versionName stays 1.0.0.
    versionCode: 26,
    // On EAS builds this resolves to the GOOGLE_SERVICES_JSON file secret (kept out
    // of git); locally it falls back to the on-disk file for dev.
    googleServicesFile: process.env.GOOGLE_SERVICES_JSON ?? './google-services.json',
    adaptiveIcon: {
      backgroundColor: '#FBF7EF',
      foregroundImage: './assets/images/android-icon-foreground.png',
      backgroundImage: './assets/images/android-icon-background.png',
      monochromeImage: './assets/images/android-icon-monochrome.png',
    },
    permissions: [
      'android.permission.INTERNET',
      'android.permission.CAMERA',
      'android.permission.RECORD_AUDIO',
      'android.permission.MODIFY_AUDIO_SETTINGS',
      'android.permission.POST_NOTIFICATIONS',
      'android.permission.FOREGROUND_SERVICE',
      'android.permission.FOREGROUND_SERVICE_MICROPHONE',
      'android.permission.WAKE_LOCK',
    ],
    predictiveBackGestureEnabled: false,
  },
  ios: {
    bundleIdentifier: 'me.hearmeout.app',
    // Increment on each iOS upload (TestFlight rejects duplicates). Build 5 was
    // the pre-redesign upload; 6 is the full redesign batch (matches Android v12);
    // 7 ships the chat keyboard/auto-scroll + find-a-listener intake sheet scroll
    // fixes (matches Android versionCode 16); 8 makes conversations persistent
    // threads (matches Android versionCode 17). 9 keeps calls alive when
    // backgrounded (Android foreground service; iOS already had the audio
    // background mode) - matches Android versionCode 18.
    // 10 ships the async-thread batch + expo-camera 56.0.7 fix (matches Android
    // versionCode 22). 11 adds the intake-sheet cleanup (matches versionCode 23).
    // 12 adds the listener-side conversations inbox (matches versionCode 24).
    // 13 ships multi-chat matching, one live call at a time (matches versionCode 25).
    // CFBundleShortVersionString (version '1.0.0') is what users see; buildNumber
    // is the internal, invisible counter.
    // 14 opens the session when a cancel loses to an accept (matches versionCode 26).
    buildNumber: '14',
    supportsTablet: false,
    infoPlist: {
      // Uses only standard/exempt encryption (HTTPS); auto-answers App Store
      // export-compliance so every build doesn't re-prompt.
      ITSAppUsesNonExemptEncryption: false,
      // Permit cleartext http/ws to a LAN backend (192.168.x / *.local) for
      // on-device local testing. Scoped to private/local addresses only, so it
      // never weakens the production HTTPS path and is App Store safe.
      NSAppTransportSecurity: {
        NSAllowsLocalNetworking: true,
      },
      NSMicrophoneUsageDescription:
        'Hear Me Out uses your microphone for anonymous voice calls.',
      NSCameraUsageDescription:
        'Hear Me Out uses your camera once to take a verification selfie that keeps the community safe.',
      NSPhotoLibraryUsageDescription:
        'Hear Me Out can use a photo to verify your identity and keep the community safe.',
      UIBackgroundModes: ['audio', 'voip', 'remote-notification'],
    },
    entitlements: {
      'aps-environment': 'production',
      // Required for Sign in with Apple (App Store Guideline 4.8 when offering
      // Google sign-in). The capability is enabled on the App ID in the portal.
      'com.apple.developer.applesignin': ['Default'],
    },
    usesAppleSignIn: true,
  },
  plugins: [
    'expo-router',
    'expo-dev-client',
    'expo-secure-store',
    'expo-apple-authentication',
    // Google Sign-In native module. iOS needs the reversed client id as a URL
    // scheme; supplied via env so the professor's (temporary) client can be
    // swapped for HearMeOut's own without a code change.
    [
      '@react-native-google-signin/google-signin',
      { iosUrlScheme: process.env.EXPO_PUBLIC_GOOGLE_IOS_URL_SCHEME ?? 'com.googleusercontent.apps.placeholder' },
    ],
    [
      'expo-notifications',
      {
        icon: './assets/images/android-icon-monochrome.png',
        color: '#5BC0BE',
        sounds: [],
      },
    ],
    [
      'expo-image-picker',
      {
        cameraPermission:
          'Hear Me Out uses your camera once to take a verification selfie that keeps the community safe.',
        photosPermission:
          'Hear Me Out can use a photo to verify your identity and keep the community safe.',
      },
    ],
    // Front-camera liveness recorder (480p, muted) for listener verification.
    // Audio is muted so no microphone permission is needed here.
    [
      'expo-camera',
      {
        cameraPermission:
          'Hear Me Out uses your camera to record a short verification video that keeps the community safe.',
      },
    ],
    [
      'expo-splash-screen',
      {
        backgroundColor: '#FBF7EF',
        image: './assets/images/splash-icon.png',
        imageWidth: 96,
      },
    ],
    [
      'expo-build-properties',
      {
        android: {
          minSdkVersion: 24,
          compileSdkVersion: 36,
          targetSdkVersion: 36,
          // Allow plain http/ws to the LAN backend during testing.
          usesCleartextTraffic: true,
        },
      },
    ],
    // Type notifee's foreground service as `microphone` so Android 14+ lets it
    // start (keeps voice calls alive when the app is backgrounded).
    './plugins/withCallForegroundService',
    // Bump Gradle JVM memory so local release builds don't OOM during KSP.
    './plugins/withGradleMemory',
    // use_modular_headers! in the Podfile so Google Sign-In's Swift deps
    // (AppCheckCore -> GoogleUtilities/RecaptchaInterop) link as static libs.
    './plugins/withModularHeaders',
  ],
  experiments: {
    typedRoutes: true,
  },
  extra: {
    eas: {
      projectId: 'b0c5c789-0170-44d3-887e-c3facd02b044',
    },
  },
});
