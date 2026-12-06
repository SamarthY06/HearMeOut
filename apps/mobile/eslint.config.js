// https://docs.expo.dev/guides/using-eslint/
const { defineConfig } = require("eslint/config");
const expoConfig = require("eslint-config-expo/flat");

module.exports = defineConfig([
  expoConfig,
  {
    // Build output, native dirs, and test harness scripts that run outside the app
    // (Maestro's JS runtime, plain Node) and are not part of the bundle.
    ignores: ["dist/*", "build/*", "android/*", "ios/*", ".expo/*", "e2e/*", "maestro/*"],
  },
  {
    rules: {
      // Reanimated shared values are mutated by design (`sv.value = ...`), which this
      // rule reports as an error. Keep it visible as a warning.
      "react-hooks/immutability": "warn",
      // Advisory: existing screens load data in effects. Tracked as warnings, not CI failures.
      "react-hooks/set-state-in-effect": "warn",
    },
  },
]);
