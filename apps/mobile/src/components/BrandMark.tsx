import { Image, StyleSheet, Text } from 'react-native';
import { LinearGradient } from 'expo-linear-gradient';
import { fonts } from '@/theme';
import { useTheme } from '@/theme/ThemeProvider';

// The HearMeOut brand mark, from the cream+green mockup's `.appicon`: a soft
// gradient rounded square holding the "broadcast" glyph, two concentric arcs
// radiating up-right from a source dot (the "someone is heard" mark). The glyph
// is the mockup's exact SVG, rasterised to a transparent PNG (assets/logo/
// brandmark.png) and tinted to the active theme's dark primary, so it stays crisp
// and recolors with every palette. The container tints to the theme's soft ground.
const GLYPH = require('../../assets/logo/brandmark.png');

export function BrandMark({ size = 58 }: { size?: number }) {
  const { colors } = useTheme();
  const glyph = size * 0.6;
  return (
    <LinearGradient
      colors={['rgba(255,255,255,0.72)', colors.primarySoft]}
      start={{ x: 0.15, y: 0 }}
      end={{ x: 0.85, y: 1 }}
      style={[
        styles.icon,
        {
          width: size,
          height: size,
          borderRadius: size * (16 / 58),
          shadowColor: colors.primaryDark,
        },
      ]}
    >
      <Image
        source={GLYPH}
        style={{ width: glyph, height: glyph, tintColor: colors.primaryDark }}
        resizeMode="contain"
      />
    </LinearGradient>
  );
}

// The "HearMeOut" wordmark. The mockup uses a green->green-l->clay gradient on
// the text; RN can't gradient live text without a native mask, so we render it
// in the dark primary (the gradient's dominant tone), bold, tightly tracked.
export function Wordmark({ size = 22 }: { size?: number }) {
  const { colors } = useTheme();
  return (
    <Text style={[styles.wordmark, { fontSize: size, color: colors.primaryDark }]}>
      HearMeOut
    </Text>
  );
}

const styles = StyleSheet.create({
  icon: {
    alignItems: 'center',
    justifyContent: 'center',
    borderWidth: 1,
    borderColor: 'rgba(255,255,255,0.85)',
    // Soft depth per the mockup's `box-shadow:0 12px 24px var(--shadow)`.
    shadowOpacity: 0.16,
    shadowRadius: 16,
    shadowOffset: { width: 0, height: 10 },
    elevation: 8,
  },
  wordmark: {
    fontFamily: fonts.displayBold,
    letterSpacing: 0.2,
  },
});
