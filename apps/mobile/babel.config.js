// Reanimated 4 requires the worklets babel plugin (must be listed LAST).
// babel-preset-expo handles the rest of the Expo/RN transform.
module.exports = function (api) {
  api.cache(true);
  return {
    presets: ['babel-preset-expo'],
    plugins: ['react-native-worklets/plugin'],
  };
};
