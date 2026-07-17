const { withAndroidManifest, AndroidConfig } = require('expo/config-plugins');

// notifee's foreground service (used to keep a voice call alive when the app is
// backgrounded) is declared in the notifee-core AAR. On Android 14+ (our
// targetSdk is 36) a foreground service must declare a `foregroundServiceType`
// that matches a held permission, or startForeground throws
// MissingForegroundServiceTypeException. Our call keeps the mic open, so we
// override the merged manifest's service entry to type `microphone` (the
// RECORD_AUDIO/FOREGROUND_SERVICE_MICROPHONE permissions are declared in
// app.config.ts). tools:replace lets our value win over the AAR's default.
const SERVICE_NAME = 'app.notifee.core.ForegroundService';
const TOOLS_NS = 'http://schemas.android.com/tools';

module.exports = function withCallForegroundService(config) {
  return withAndroidManifest(config, (cfg) => {
    const manifest = cfg.modResults;

    // Ensure the `tools` namespace exists on <manifest> so tools:replace parses.
    manifest.manifest.$ = manifest.manifest.$ || {};
    if (!manifest.manifest.$['xmlns:tools']) {
      manifest.manifest.$['xmlns:tools'] = TOOLS_NS;
    }

    const app = AndroidConfig.Manifest.getMainApplicationOrThrow(manifest);
    app.service = (app.service || []).filter(
      (s) => s.$ && s.$['android:name'] !== SERVICE_NAME,
    );
    app.service.push({
      $: {
        'android:name': SERVICE_NAME,
        'android:foregroundServiceType': 'microphone',
        'tools:replace': 'android:foregroundServiceType',
      },
    });

    return cfg;
  });
};
