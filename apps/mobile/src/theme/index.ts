// Cream + Green design tokens. Calm, warm, safety-first, with depth + motion.
// Serif display (Newsreader) over a warm cream ground, per the redesign-v3 mockups.
//
// PALETTES are swappable. Every screen imports the SAME token names (`colors`,
// `gradients`, `elevation`), derived from the ACTIVE palette below, so changing
// one value re-themes the whole app. The 6 palettes mirror the mockup's theme
// switcher: Cream·Green (default), White·Violet, Ivory·Rose, Mist·Ocean,
// Sand·Clay, Linen·Plum. Pick the active one at build time with EXPO_PUBLIC_PALETTE
// (a palette key) or the DEFAULT_PALETTE constant; users switch at runtime via
// Appearance (see ThemeProvider). Add a palette by adding a `build({...})` entry.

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
  // Label colour on a primary (filled) button. White works on all 6 primaries.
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
    // Soft feature card (e.g. the wallet balance card): a gentle green-soft->sand wash.
    card: Gradient;
  };
  // Shadow tints: soft (for sm/md cards) + deep (for lg surfaces). Kept per-palette
  // so shadows sit in the palette's own hue instead of a muddy neutral grey.
  shadow: { soft: string; deep: string };
}

// The mockup expresses every palette with the SAME token names (cream / cream-2 /
// sand / green / green-d / green-l / green-soft / clay / line / ink-app / muted-app).
// `--green` is the "primary accent" token, not literally green (it is violet, rose,
// ocean, clay or plum in the other palettes). We map that token set onto our
// PaletteColors + gradients shape once, so each palette is just its raw tokens.
type CreamGreenTokens = {
  cream: string; // app ground
  cream2: string; // card / elevated surface
  sand: string; // alt surface
  green: string; // primary accent
  greenD: string; // primary dark
  greenL: string; // primary light
  greenSoft: string; // soft primary tint (chips, soft fills)
  clay: string; // warm accent (secondary / honey)
  line: string; // hairline / border
  ink: string; // text
  muted: string; // muted text
};

function hexToRgb(hex: string): [number, number, number] {
  const h = hex.replace('#', '');
  const full = h.length === 3 ? h.split('').map((c) => c + c).join('') : h;
  const n = parseInt(full, 16);
  return [(n >> 16) & 255, (n >> 8) & 255, n & 255];
}

function rgba(hex: string, a: number): string {
  const [r, g, b] = hexToRgb(hex);
  return `rgba(${r},${g},${b},${a})`;
}

function build(t: CreamGreenTokens): Palette {
  return {
    colors: {
      bg: t.cream,
      bgElevated: t.cream2,
      surface: t.cream2,
      surfaceAlt: t.sand,
      surfaceRaised: '#FFFFFF',
      overlay: rgba(t.ink, 0.3),
      primary: t.green,
      primaryDark: t.greenD,
      primarySoft: t.greenSoft,
      accent: t.clay,
      accentDark: t.clay,
      honey: t.clay,
      honeySoft: rgba(t.clay, 0.16),
      text: t.ink,
      textMuted: t.muted,
      border: t.line,
      borderSoft: rgba(t.ink, 0.06),
      danger: '#C0553F',
      success: t.greenL,
      onPrimary: '#FFFFFF',
    },
    gradients: {
      bg: [t.cream2, t.cream],
      orb: [t.greenL, t.greenD],
      orbSoft: [rgba(t.green, 0.3), rgba(t.greenD, 0.04)],
      primary: [t.green, t.greenD],
      call: [t.greenL, t.greenD],
      card: [t.greenSoft, t.sand],
    },
    shadow: { soft: t.greenD, deep: t.ink },
  };
}

// --- The 6 mockup palettes (exact hexes from journeys-src.html THEMES) ----------
const creamgreen = build({ cream: '#F6F1E6', cream2: '#FCF9F2', sand: '#EFE7D6', green: '#2F7D5B', greenD: '#215B41', greenL: '#4FAE83', greenSoft: '#E4EFE7', clay: '#E0A16A', line: '#E7E0D0', ink: '#22302A', muted: '#6E7C72' });
const whiteviolet = build({ cream: '#F8F6FF', cream2: '#FFFFFF', sand: '#EFEBFF', green: '#7A5AF8', greenD: '#5B3FD1', greenL: '#9B84FF', greenSoft: '#ECE7FF', clay: '#FB6F92', line: '#E8E3F7', ink: '#241B3A', muted: '#6B6480' });
const ivoryrose = build({ cream: '#FBF4F1', cream2: '#FFFFFF', sand: '#F7E9E4', green: '#DE6C93', greenD: '#C24773', greenL: '#EE93B0', greenSoft: '#FBE7EE', clay: '#E0A16A', line: '#F1E2DC', ink: '#3A2029', muted: '#7A6068' });
const mistocean = build({ cream: '#EFF5FA', cream2: '#FFFFFF', sand: '#E3EEF6', green: '#2E7CB8', greenD: '#1E5C8E', greenL: '#5CA0D6', greenSoft: '#E1EEF8', clay: '#E0A16A', line: '#DDE8F0', ink: '#17293A', muted: '#5F6F80' });
const sandclay = build({ cream: '#F7F0E6', cream2: '#FFFDF8', sand: '#EFE4D2', green: '#C8663E', greenD: '#A64E2C', greenL: '#DD8A64', greenSoft: '#F6E5D8', clay: '#C99A4E', line: '#ECE0CE', ink: '#3A2A1E', muted: '#7A6A58' });
const linenplum = build({ cream: '#F6F3F7', cream2: '#FFFFFF', sand: '#EDE6F0', green: '#7A4E7E', greenD: '#5E3A62', greenL: '#A074A4', greenSoft: '#F0E7F2', clay: '#E0A16A', line: '#E7DEEA', ink: '#2E2033', muted: '#6E6274' });

export const palettes = {
  creamgreen,
  whiteviolet,
  ivoryrose,
  mistocean,
  sandclay,
  linenplum,
} as const;
export type PaletteName = keyof typeof palettes;

// The active palette. EXPO_PUBLIC_PALETTE wins (set in eas.json / .env), else the
// DEFAULT_PALETTE constant. Flip either to re-theme the whole app.
const DEFAULT_PALETTE: PaletteName = 'creamgreen';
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
// weights for custom fonts, so each weight is its own family. These names must
// match the keys passed to useFonts.
export const fonts = {
  // Serif display (Newsreader): headings, hero lines, screen titles. This is the
  // cream+green identity (mockup uses Iowan Old Style / Georgia); bundled so iOS
  // and Android render the same serif.
  serif: 'Newsreader_500Medium',
  serifSemi: 'Newsreader_600SemiBold',
  serifBold: 'Newsreader_700Bold',
  serifItalic: 'Newsreader_500Medium_Italic',
  // Sans (Plus Jakarta Sans + Inter): body, buttons, chips, labels, the wordmark.
  display: 'PlusJakartaSans_800ExtraBold',
  displayBold: 'PlusJakartaSans_700Bold',
  displaySemi: 'PlusJakartaSans_600SemiBold',
  body: 'Inter_400Regular',
  bodyMedium: 'Inter_500Medium',
  bodySemi: 'Inter_600SemiBold',
} as const;

// Richer type ramp (size + line-height + family) for new/redesigned screens.
// Display/title/heading are serif (the mockup look); body/caption stay sans.
export const typography = {
  display: { fontSize: 34, lineHeight: 42, fontFamily: fonts.serifSemi, letterSpacing: -0.4 },
  title: { fontSize: 28, lineHeight: 36, fontFamily: fonts.serifSemi, letterSpacing: -0.3 },
  heading: { fontSize: 22, lineHeight: 29, fontFamily: fonts.serifSemi },
  body: { fontSize: 16, lineHeight: 24, fontFamily: fonts.body },
  caption: { fontSize: 13, lineHeight: 18, fontFamily: fonts.bodyMedium },
} as const;

// Soft elevation (iOS-style shadows + Android elevation). Shadows take the active
// palette's own hue (a low-opacity tint reads as gentle depth; a neutral grey
// looks muddy on a coloured/white ground).
export const elevation = {
  sm: { shadowColor: active.shadow.soft, shadowOpacity: 0.1, shadowRadius: 10, shadowOffset: { width: 0, height: 4 }, elevation: 3 },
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
