const { withGradleProperties } = require('expo/config-plugins');

/**
 * Raises the Gradle daemon's heap and metaspace so local release builds don't
 * OOM during Kotlin Symbol Processing (expo-updates' KSP needs more metaspace
 * than the Expo template's 512m default). EAS cloud builders already run with
 * generous memory; this makes `eas build --local` match.
 */
module.exports = function withGradleMemory(config) {
  return withGradleProperties(config, (cfg) => {
    const set = (key, value) => {
      const existing = cfg.modResults.find((p) => p.type === 'property' && p.key === key);
      if (existing) existing.value = value;
      else cfg.modResults.push({ type: 'property', key, value });
    };
    set('org.gradle.jvmargs', '-Xmx5120m -XX:MaxMetaspaceSize=2048m -Dfile.encoding=UTF-8');
    return cfg;
  });
};
