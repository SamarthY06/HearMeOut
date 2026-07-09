const { withDangerousMod } = require('expo/config-plugins');
const fs = require('fs');
const path = require('path');

/**
 * Adds `use_modular_headers!` to the generated iOS Podfile. Google Sign-In pulls
 * in Swift pods (AppCheckCore) that depend on GoogleUtilities / RecaptchaInterop,
 * which don't define modules, so integrating them as static libraries fails
 * without modular headers. Expo regenerates the Podfile on every prebuild, so
 * this dangerous-mod re-applies the line each build (idempotently).
 */
module.exports = function withModularHeaders(config) {
  return withDangerousMod(config, [
    'ios',
    (cfg) => {
      const podfile = path.join(cfg.modRequest.platformProjectRoot, 'Podfile');
      let contents = fs.readFileSync(podfile, 'utf8');
      if (!contents.includes('use_modular_headers!')) {
        // Insert right after the first `target '...' do` so it applies to the app target.
        contents = contents.replace(/(target\s+['"][^'"]+['"]\s+do\n)/, `$1  use_modular_headers!\n`);
        fs.writeFileSync(podfile, contents);
      }
      return cfg;
    },
  ]);
};
