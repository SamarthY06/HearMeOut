import { useEffect, useMemo, useState } from 'react';
import * as storage from '@/lib/storage';
import { palettes, type PaletteName } from '@/theme';

// Runtime, user-switchable theme. Mirrors the i18n pattern exactly: a module-
// level `current` palette name, a Set of listeners, and a `useTheme` hook that
// re-renders subscribers when the palette changes. No Provider needed, so a
// theme switch re-themes every screen that reads from `useTheme` instantly, in
// pure JS (no native rebuild). The choice is persisted per device.

const THEME_KEY = 'hmo.theme';

// A palette's colours + gradients + the 3-tier elevation derived from its own
// shadow tints (so shadows sit in the palette's hue, not a muddy grey).
type ThemeElevation = {
  sm: {
    shadowColor: string;
    shadowOpacity: number;
    shadowRadius: number;
    shadowOffset: { width: number; height: number };
    elevation: number;
  };
  md: {
    shadowColor: string;
    shadowOpacity: number;
    shadowRadius: number;
    shadowOffset: { width: number; height: number };
    elevation: number;
  };
  lg: {
    shadowColor: string;
    shadowOpacity: number;
    shadowRadius: number;
    shadowOffset: { width: number; height: number };
    elevation: number;
  };
};

export interface Theme {
  name: PaletteName;
  colors: (typeof palettes)[PaletteName]['colors'];
  gradients: (typeof palettes)[PaletteName]['gradients'];
  elevation: ThemeElevation;
}

// The tokens a style factory receives (everything a `useThemedStyles` factory
// needs; excludes `name`/`setTheme`). Use this to type a `makeStyles(t)` param.
export type ThemedTokens = {
  colors: Theme['colors'];
  gradients: Theme['gradients'];
  elevation: ThemeElevation;
};

// Build the same 3-tier elevation shape as the static export, but tinted to the
// given palette's shadow hues (soft for sm/md, deep for lg).
function buildElevation(name: PaletteName): ThemeElevation {
  const shadow = palettes[name].shadow;
  return {
    sm: { shadowColor: shadow.soft, shadowOpacity: 0.1, shadowRadius: 10, shadowOffset: { width: 0, height: 4 }, elevation: 3 },
    md: { shadowColor: shadow.soft, shadowOpacity: 0.14, shadowRadius: 22, shadowOffset: { width: 0, height: 10 }, elevation: 8 },
    lg: { shadowColor: shadow.deep, shadowOpacity: 0.18, shadowRadius: 34, shadowOffset: { width: 0, height: 16 }, elevation: 16 },
  };
}

const DEFAULT_THEME: PaletteName = 'creamgreen';

let current: PaletteName = DEFAULT_THEME;
const listeners = new Set<() => void>();

export function getTheme(): PaletteName {
  return current;
}

export function setTheme(name: PaletteName): void {
  if (!(name in palettes)) return;
  current = name;
  listeners.forEach((l) => l());
  // Persist so the choice survives restarts (fire-and-forget).
  void storage.setItem(THEME_KEY, name);
}

// Load the persisted theme once at app boot. Falls back to the default when
// nothing valid was saved. Call before the first render settles.
export async function hydrateTheme(): Promise<void> {
  try {
    const saved = await storage.getItem(THEME_KEY);
    if (saved && saved in palettes) {
      current = saved as PaletteName;
      listeners.forEach((l) => l());
    }
  } catch {
    /* keep default */
  }
}

// Subscribe to theme changes (for a hook that re-renders on switch).
export function onThemeChange(fn: () => void): () => void {
  listeners.add(fn);
  return () => listeners.delete(fn);
}

// useTheme returns the active palette's tokens and re-renders the component when
// the theme changes. `setTheme` flips the whole app instantly.
export function useTheme(): {
  name: PaletteName;
  setTheme: (name: PaletteName) => void;
  colors: Theme['colors'];
  gradients: Theme['gradients'];
  elevation: ThemeElevation;
} {
  const [, force] = useState(0);
  useEffect(() => onThemeChange(() => force((n) => n + 1)), []);
  const palette = palettes[current];
  const elevation = useMemo(() => buildElevation(current), [current]);
  return {
    name: current,
    setTheme,
    colors: palette.colors,
    gradients: palette.gradients,
    elevation,
  };
}

// useThemedStyles builds a StyleSheet from the active theme and rebuilds it only
// when the theme name changes. `factory` receives { colors, gradients, elevation }.
//
//   const styles = useThemedStyles((t) => StyleSheet.create({
//     card: { backgroundColor: t.colors.surface, ...t.elevation.md },
//   }));
export function useThemedStyles<T>(factory: (t: ThemedTokens) => T): T {
  const { name, colors, gradients, elevation } = useTheme();
  return useMemo(
    () => factory({ colors, gradients, elevation }),
    // Styles depend only on which palette is active; `name` is the single key.
    // eslint-disable-next-line react-hooks/exhaustive-deps
    [name],
  );
}

// Ordered list for the Appearance picker: label + a representative swatch.
// Mirrors the mockup's 6-theme switcher, Cream·Green first (the default).
export const THEME_LIST: { name: PaletteName; label: string; swatch: string }[] = [
  { name: 'creamgreen', label: 'Cream·Green', swatch: '#2F7D5B' },
  { name: 'whiteviolet', label: 'White·Violet', swatch: '#7A5AF8' },
  { name: 'ivoryrose', label: 'Ivory·Rose', swatch: '#DE6C93' },
  { name: 'mistocean', label: 'Mist·Ocean', swatch: '#2E7CB8' },
  { name: 'sandclay', label: 'Sand·Clay', swatch: '#C8663E' },
  { name: 'linenplum', label: 'Linen·Plum', swatch: '#7A4E7E' },
];
