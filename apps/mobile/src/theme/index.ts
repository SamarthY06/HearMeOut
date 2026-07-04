// "Quietly premium" design tokens — calm, warm, safety-first, with depth + motion.
// (Calm × Apple, not gamified.) Existing keys are preserved so all screens keep working.

export const colors = {
  // Layered dark surfaces (deeper + more premium than the old flat navy).
  bg: '#0A0F24',
  bgElevated: '#0E1533',
  surface: '#161E3A',
  surfaceAlt: '#1E2747',
  surfaceRaised: '#26314F',
  overlay: 'rgba(6,10,24,0.74)',
  // Accents.
  primary: '#5BC0BE',
  primaryDark: '#3A9D9B',
  primarySoft: 'rgba(91,192,190,0.14)',
  accent: '#FF8A5B',
  accentDark: '#F2685B',
  // Text.
  text: '#F5F7FB',
  textMuted: '#9DA3B4',
  // Lines.
  border: '#2A3556',
  borderSoft: 'rgba(255,255,255,0.06)',
  // Status. danger darkened from #E6475D so white text clears WCAG AA with a
  // comfortable margin (was the weakest button contrast at ~4.9:1).
  danger: '#D22C46',
  success: '#5BC07A',
} as const;

// Gradients for backgrounds, the breathing orb, and primary/call CTAs.
export const gradients = {
  bg: ['#0A0F24', '#0E1838'] as [string, string],
  orb: ['#5BC0BE', '#3A6FB0'] as [string, string],
  orbSoft: ['rgba(91,192,190,0.35)', 'rgba(58,111,176,0.05)'] as [string, string],
  primary: ['#5BC0BE', '#3A9D9B'] as [string, string],
  call: ['#FF8A5B', '#F2685B'] as [string, string],
} as const;

export const spacing = {
  xs: 4,
  sm: 8,
  md: 16,
  lg: 24,
  xl: 32,
  xxl: 48,
} as const;

export const radius = {
  sm: 8,
  md: 14,
  lg: 22,
  xl: 28,
  pill: 999,
} as const;

// Backward-compatible font sizes (used widely).
export const font = {
  display: 34,
  title: 28,
  heading: 22,
  body: 16,
  small: 13,
} as const;

// Loaded font families (see useFonts in the root layout). RN does NOT synthesize
// weights for custom fonts, so each weight is its own family. Display = Plus
// Jakarta Sans (warm, characterful headings); body = Inter (clean, legible).
// These names must match the keys passed to useFonts.
export const fonts = {
  display: 'PlusJakartaSans_800ExtraBold',
  displayBold: 'PlusJakartaSans_700Bold',
  displaySemi: 'PlusJakartaSans_600SemiBold',
  body: 'Inter_400Regular',
  bodyMedium: 'Inter_500Medium',
  bodySemi: 'Inter_600SemiBold',
} as const;

// Richer type ramp (size + line-height + family) for new/redesigned screens.
// fontFamily encodes the weight, so we no longer set fontWeight alongside it.
export const typography = {
  display: { fontSize: 34, lineHeight: 40, fontFamily: fonts.display },
  title: { fontSize: 28, lineHeight: 34, fontFamily: fonts.display },
  heading: { fontSize: 22, lineHeight: 28, fontFamily: fonts.displayBold },
  body: { fontSize: 16, lineHeight: 24, fontFamily: fonts.body },
  caption: { fontSize: 13, lineHeight: 18, fontFamily: fonts.bodyMedium },
} as const;

// Soft elevation (iOS-style shadows + Android elevation).
export const elevation = {
  sm: { shadowColor: '#000', shadowOpacity: 0.18, shadowRadius: 8, shadowOffset: { width: 0, height: 3 }, elevation: 3 },
  md: { shadowColor: '#000', shadowOpacity: 0.24, shadowRadius: 16, shadowOffset: { width: 0, height: 8 }, elevation: 8 },
  lg: { shadowColor: '#000', shadowOpacity: 0.3, shadowRadius: 28, shadowOffset: { width: 0, height: 14 }, elevation: 16 },
} as const;

// Motion presets (springs + durations) for Reanimated.
export const motion = {
  spring: {
    gentle: { damping: 18, stiffness: 120, mass: 1 },
    snappy: { damping: 22, stiffness: 260, mass: 0.9 },
    bouncy: { damping: 12, stiffness: 180, mass: 1 },
  },
  duration: { fast: 160, base: 240, slow: 420, breathe: 2800 },
} as const;

export const blur = { card: 24, overlay: 40 } as const;
