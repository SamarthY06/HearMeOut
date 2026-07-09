// "Quietly premium" design tokens — calm, warm, safety-first, with depth + motion.
// (Calm × Apple, not gamified.) Existing keys are preserved so all screens keep working.

// LIGHT theme — warm daylight. Anchored on our own teal (not the copycat's
// violet), on a warm ivory ground with honey + coral warmth. The token names are
// preserved so every screen keeps working; only the values flipped dark->light.
// Button labels use `bg` (now ivory) so they read light-on-teal, still legible.
export const colors = {
  // Warm ivory ground + white cards (was layered dark navy).
  bg: '#FBF7EF',
  bgElevated: '#FFFFFF',
  surface: '#FFFFFF',
  surfaceAlt: '#F4EFE4',
  surfaceRaised: '#FFFFFF',
  overlay: 'rgba(23,58,54,0.30)',
  // Accents — teal primary, warm coral + honey.
  primary: '#12A093',
  primaryDark: '#0C766E',
  primarySoft: 'rgba(18,160,147,0.12)',
  accent: '#FF7A5C',
  accentDark: '#F2685B',
  honey: '#F4A93C',
  honeySoft: 'rgba(244,169,60,0.16)',
  // Text — deep warm teal-charcoal on light.
  text: '#173A36',
  textMuted: '#6E7E79',
  // Lines — warm, soft.
  border: '#ECE4D6',
  borderSoft: 'rgba(23,58,54,0.06)',
  // Status.
  danger: '#E4573D',
  success: '#3FA576',
} as const;

// Gradients for backgrounds, the breathing orb, and primary/call CTAs.
export const gradients = {
  bg: ['#FBF7EF', '#F3F8F3'] as [string, string],
  orb: ['#4FD6C6', '#0C766E'] as [string, string],
  orbSoft: ['rgba(18,160,147,0.30)', 'rgba(12,118,110,0.04)'] as [string, string],
  primary: ['#1FB6A8', '#0C766E'] as [string, string],
  call: ['#FFA061', '#FF7A5C'] as [string, string],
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
// Soft, teal-tinted shadows for the light theme (dark drop-shadows look muddy on
// a warm ground; a low-opacity teal reads as gentle depth).
export const elevation = {
  sm: { shadowColor: '#0C766E', shadowOpacity: 0.10, shadowRadius: 10, shadowOffset: { width: 0, height: 4 }, elevation: 3 },
  md: { shadowColor: '#0C766E', shadowOpacity: 0.14, shadowRadius: 22, shadowOffset: { width: 0, height: 10 }, elevation: 8 },
  lg: { shadowColor: '#173A36', shadowOpacity: 0.18, shadowRadius: 34, shadowOffset: { width: 0, height: 16 }, elevation: 16 },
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
