// "Quietly premium" design tokens — calm, warm, safety-first, with depth + motion.
// (Calm × Apple, not gamified.) Existing keys are preserved so all screens keep working.
//
// PALETTES are swappable. Every screen imports the SAME token names (`colors`,
// `gradients`, `elevation`), which are derived from the ACTIVE palette below, so
// changing one value re-themes the whole app. Pick the active palette with the
// EXPO_PUBLIC_PALETTE env var (values: "cream" | "violet") or the DEFAULT_PALETTE
// constant. Add a new palette by copying an entry in `palettes` and giving it a
// name — nothing else in the app needs to change.

type Gradient = [string, string];

interface PaletteColors {
  bg: string;
  bgElevated: string;
  surface: string;
  surfaceAlt: string;
  surfaceRaised: string;
  overlay: string;
  primary: string;
  primaryDark: string;
  primarySoft: string;
  accent: string;
  accentDark: string;
  honey: string;
  honeySoft: string;
  text: string;
  textMuted: string;
  border: string;
  borderSoft: string;
  danger: string;
  success: string;
  // Label colour on a primary (filled) button. Usually white, but dark for the
  // yellow theme where white text would be illegible.
  onPrimary: string;
}

interface Palette {
  colors: PaletteColors;
  gradients: {
    bg: Gradient;
    orb: Gradient;
    orbSoft: Gradient;
    primary: Gradient;
    call: Gradient;
    // Soft feature card (e.g. the wallet balance card): a gentle primary->honey wash.
    card: Gradient;
  };
  // Shadow tints: soft (for sm/md cards) + deep (for lg surfaces). Kept per-palette
  // so shadows sit in the palette's own hue instead of a muddy neutral grey.
  shadow: { soft: string; deep: string };
}

// CREAM — warm daylight. Our own teal on a warm ivory ground with honey + coral.
const cream: Palette = {
  colors: {
    bg: '#FBF7EF',
    bgElevated: '#FFFFFF',
    surface: '#FFFFFF',
    surfaceAlt: '#F4EFE4',
    surfaceRaised: '#FFFFFF',
    overlay: 'rgba(23,58,54,0.30)',
    primary: '#12A093',
    primaryDark: '#0C766E',
    primarySoft: 'rgba(18,160,147,0.12)',
    accent: '#FF7A5C',
    accentDark: '#F2685B',
    honey: '#F4A93C',
    honeySoft: 'rgba(244,169,60,0.16)',
    text: '#173A36',
    textMuted: '#6E7E79',
    border: '#ECE4D6',
    borderSoft: 'rgba(23,58,54,0.06)',
    danger: '#E4573D',
    success: '#3FA576',
    onPrimary: '#FFFFFF',
  },
  gradients: {
    bg: ['#FBF7EF', '#F3F8F3'],
    orb: ['#4FD6C6', '#0C766E'],
    orbSoft: ['rgba(18,160,147,0.30)', 'rgba(12,118,110,0.04)'],
    primary: ['#1FB6A8', '#0C766E'],
    call: ['#FFA061', '#FF7A5C'],
    card: ['#E4F3ED', '#FCEBC8'],
  },
  shadow: { soft: '#0C766E', deep: '#173A36' },
};

// VIOLET — crisp white + purple. Pure-white ground, rich violet primary, a warm
// rose for calls and soft amber for money. Cards separate via soft purple shadows
// and whisper-lavender lines (so a white card still reads on a white ground).
const violet: Palette = {
  colors: {
    bg: '#FFFFFF',
    bgElevated: '#FFFFFF',
    surface: '#FFFFFF',
    surfaceAlt: '#F4F2FF',
    surfaceRaised: '#FFFFFF',
    overlay: 'rgba(46,16,101,0.32)',
    primary: '#7A5AF8',
    primaryDark: '#5B3FD1',
    primarySoft: 'rgba(122,90,248,0.12)',
    accent: '#FB6F92',
    accentDark: '#E85C80',
    honey: '#F5A524',
    honeySoft: 'rgba(245,165,36,0.16)',
    text: '#241B3A',
    textMuted: '#6B6480',
    border: '#EDE9FB',
    borderSoft: 'rgba(46,16,101,0.06)',
    danger: '#E4573D',
    success: '#3FA576',
    onPrimary: '#FFFFFF',
  },
  gradients: {
    bg: ['#FFFFFF', '#F6F4FF'],
    orb: ['#A78BFA', '#5B3FD1'],
    orbSoft: ['rgba(122,90,248,0.30)', 'rgba(91,63,209,0.04)'],
    primary: ['#8B6FF9', '#5B3FD1'],
    call: ['#FF9DB5', '#FB6F92'],
    card: ['#EFEBFF', '#FDEFD6'],
  },
  shadow: { soft: '#5B3FD1', deep: '#241B3A' },
};

// ---- Light "happy" palettes (all white / near-white grounds) --------------
// User-switchable at runtime from Preferences. Each mirrors the cream/violet
// shape exactly (colors + gradients + shadow), tinted to its own hue.

// AQUA — bright teal on white, with a warm coral accent.
const aqua: Palette = {
  colors: {
    bg: '#FFFFFF',
    bgElevated: '#FFFFFF',
    surface: '#FFFFFF',
    surfaceAlt: '#EAF6F4',
    surfaceRaised: '#FFFFFF',
    overlay: 'rgba(18,58,54,0.30)',
    primary: '#12A093',
    primaryDark: '#0C766E',
    primarySoft: 'rgba(18,160,147,0.12)',
    accent: '#FF7A5C',
    accentDark: '#F2685B',
    honey: '#F4A93C',
    honeySoft: 'rgba(244,169,60,0.16)',
    text: '#123A36',
    textMuted: '#5F736F',
    border: '#E6EFEC',
    borderSoft: 'rgba(18,58,54,0.06)',
    danger: '#E4573D',
    success: '#3FA576',
    onPrimary: '#FFFFFF',
  },
  gradients: {
    bg: ['#FFFFFF', '#EFFAF7'],
    orb: ['#4FD6C6', '#0C766E'],
    orbSoft: ['rgba(18,160,147,0.30)', 'rgba(12,118,110,0.04)'],
    primary: ['#1FB6A8', '#0C766E'],
    call: ['#FFA061', '#FF7A5C'],
    card: ['#E3F4EF', '#FCEBC8'],
  },
  shadow: { soft: '#0C766E', deep: '#123A36' },
};

// LAVENDER — soft violet on white, with a warm rose accent.
const lavender: Palette = {
  colors: {
    bg: '#FFFFFF',
    bgElevated: '#FFFFFF',
    surface: '#FFFFFF',
    surfaceAlt: '#F1EEFF',
    surfaceRaised: '#FFFFFF',
    overlay: 'rgba(46,16,101,0.30)',
    primary: '#7A5AF8',
    primaryDark: '#5B3FD1',
    primarySoft: 'rgba(122,90,248,0.12)',
    accent: '#FB6F92',
    accentDark: '#E85C80',
    honey: '#F5A524',
    honeySoft: 'rgba(245,165,36,0.16)',
    text: '#241B3A',
    textMuted: '#6B6480',
    border: '#ECE7FB',
    borderSoft: 'rgba(46,16,101,0.06)',
    danger: '#E4573D',
    success: '#3FA576',
    onPrimary: '#FFFFFF',
  },
  gradients: {
    bg: ['#FFFFFF', '#F6F4FF'],
    orb: ['#A78BFA', '#5B3FD1'],
    orbSoft: ['rgba(122,90,248,0.30)', 'rgba(91,63,209,0.04)'],
    primary: ['#8B6FF9', '#5B3FD1'],
    call: ['#FF9DB5', '#FB6F92'],
    card: ['#EFEBFF', '#FDEFD6'],
  },
  shadow: { soft: '#5B3FD1', deep: '#241B3A' },
};

// BLUSH — warm pink on white, with a soft coral accent.
const blush: Palette = {
  colors: {
    bg: '#FFFFFF',
    bgElevated: '#FFFFFF',
    surface: '#FFFFFF',
    surfaceAlt: '#FDEDF4',
    surfaceRaised: '#FFFFFF',
    overlay: 'rgba(58,27,44,0.30)',
    primary: '#EC5F9E',
    primaryDark: '#C43F7E',
    primarySoft: 'rgba(236,95,158,0.12)',
    accent: '#FF8A5B',
    accentDark: '#F2685B',
    honey: '#F5A524',
    honeySoft: 'rgba(245,165,36,0.16)',
    text: '#3A1B2C',
    textMuted: '#7A6470',
    border: '#FBE4EE',
    borderSoft: 'rgba(58,27,44,0.06)',
    danger: '#E4573D',
    success: '#3FA576',
    onPrimary: '#FFFFFF',
  },
  gradients: {
    bg: ['#FFFFFF', '#FFF4F9'],
    orb: ['#F98CBE', '#C43F7E'],
    orbSoft: ['rgba(236,95,158,0.30)', 'rgba(196,63,126,0.04)'],
    primary: ['#F573AB', '#C43F7E'],
    call: ['#FFB08A', '#FF8A5B'],
    card: ['#FCE3EF', '#FFF0D6'],
  },
  shadow: { soft: '#C43F7E', deep: '#3A1B2C' },
};

// SKY — friendly blue on white, with a warm coral accent.
const sky: Palette = {
  colors: {
    bg: '#FFFFFF',
    bgElevated: '#FFFFFF',
    surface: '#FFFFFF',
    surfaceAlt: '#E8F1FF',
    surfaceRaised: '#FFFFFF',
    overlay: 'rgba(23,35,58,0.30)',
    primary: '#3B82F6',
    primaryDark: '#2563EB',
    primarySoft: 'rgba(59,130,246,0.12)',
    accent: '#FF8A5B',
    accentDark: '#F2685B',
    honey: '#F5A524',
    honeySoft: 'rgba(245,165,36,0.16)',
    text: '#17233A',
    textMuted: '#5F6B80',
    border: '#E0EAFB',
    borderSoft: 'rgba(23,35,58,0.06)',
    danger: '#E4573D',
    success: '#3FA576',
    onPrimary: '#FFFFFF',
  },
  gradients: {
    bg: ['#FFFFFF', '#F0F6FF'],
    orb: ['#7FB0FF', '#2563EB'],
    orbSoft: ['rgba(59,130,246,0.30)', 'rgba(37,99,235,0.04)'],
    primary: ['#5B96F7', '#2563EB'],
    call: ['#FFB08A', '#FF8A5B'],
    card: ['#E4F0FF', '#FFF0D6'],
  },
  shadow: { soft: '#2563EB', deep: '#17233A' },
};

// MEADOW — fresh green on white, with a warm coral accent.
const meadow: Palette = {
  colors: {
    bg: '#FFFFFF',
    bgElevated: '#FFFFFF',
    surface: '#FFFFFF',
    surfaceAlt: '#E6F6EE',
    surfaceRaised: '#FFFFFF',
    overlay: 'rgba(20,52,42,0.30)',
    primary: '#17A97A',
    primaryDark: '#0E8A62',
    primarySoft: 'rgba(23,169,122,0.12)',
    accent: '#FF8A5B',
    accentDark: '#F2685B',
    honey: '#F5A524',
    honeySoft: 'rgba(245,165,36,0.16)',
    text: '#14342A',
    textMuted: '#5C7268',
    border: '#DFF1E7',
    borderSoft: 'rgba(20,52,42,0.06)',
    danger: '#E4573D',
    success: '#3FA576',
    onPrimary: '#FFFFFF',
  },
  gradients: {
    bg: ['#FFFFFF', '#F0FBF5'],
    orb: ['#5FD6A2', '#0E8A62'],
    orbSoft: ['rgba(23,169,122,0.30)', 'rgba(14,138,98,0.04)'],
    primary: ['#2FBE8A', '#0E8A62'],
    call: ['#FFB08A', '#FF8A5B'],
    card: ['#E1F5EB', '#FFF0D6'],
  },
  shadow: { soft: '#0E8A62', deep: '#14342A' },
};

// SUNSHINE — cheerful yellow on white. White text is illegible on yellow, so
// the primary-button label (onPrimary) is a deep warm brown instead.
const sunshine: Palette = {
  colors: {
    bg: '#FFFFFF',
    bgElevated: '#FFFFFF',
    surface: '#FFFFFF',
    surfaceAlt: '#FFF6DE',
    surfaceRaised: '#FFFFFF',
    overlay: 'rgba(58,46,18,0.30)',
    primary: '#F5B012',
    primaryDark: '#D9930A',
    primarySoft: 'rgba(245,176,18,0.14)',
    accent: '#FF7A5C',
    accentDark: '#F2685B',
    honey: '#F5A524',
    honeySoft: 'rgba(245,165,36,0.16)',
    text: '#3A2E12',
    textMuted: '#7A6E52',
    border: '#F7EBCB',
    borderSoft: 'rgba(58,46,18,0.06)',
    danger: '#E4573D',
    success: '#3FA576',
    onPrimary: '#3A2A00',
  },
  gradients: {
    bg: ['#FFFFFF', '#FFFBEE'],
    orb: ['#FFD766', '#D9930A'],
    orbSoft: ['rgba(245,176,18,0.30)', 'rgba(217,147,10,0.04)'],
    primary: ['#FFC53D', '#E39B0C'],
    call: ['#FFA061', '#FF7A5C'],
    card: ['#FFF2CE', '#FFE1B0'],
  },
  shadow: { soft: '#D9930A', deep: '#3A2E12' },
};

export const palettes = {
  aqua,
  lavender,
  blush,
  sky,
  meadow,
  sunshine,
  cream,
  violet,
} as const;
export type PaletteName = keyof typeof palettes;

// The active palette. EXPO_PUBLIC_PALETTE wins (set in eas.json / .env), else the
// DEFAULT_PALETTE constant. Flip either to re-theme the whole app.
const DEFAULT_PALETTE: PaletteName = 'aqua';
const envPalette = process.env.EXPO_PUBLIC_PALETTE as PaletteName | undefined;
export const activePaletteName: PaletteName =
  envPalette && envPalette in palettes ? envPalette : DEFAULT_PALETTE;
const active = palettes[activePaletteName];

// Token names below are unchanged, so every screen keeps working; only the values
// come from the active palette now.
export const colors = active.colors;

// Gradients for backgrounds, the breathing orb, and primary/call CTAs.
export const gradients = active.gradients;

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

// Soft elevation (iOS-style shadows + Android elevation). Shadows take the active
// palette's own hue (a low-opacity tint reads as gentle depth; a neutral grey
// looks muddy on a coloured/white ground).
export const elevation = {
  sm: { shadowColor: active.shadow.soft, shadowOpacity: 0.10, shadowRadius: 10, shadowOffset: { width: 0, height: 4 }, elevation: 3 },
  md: { shadowColor: active.shadow.soft, shadowOpacity: 0.14, shadowRadius: 22, shadowOffset: { width: 0, height: 10 }, elevation: 8 },
  lg: { shadowColor: active.shadow.deep, shadowOpacity: 0.18, shadowRadius: 34, shadowOffset: { width: 0, height: 16 }, elevation: 16 },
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
