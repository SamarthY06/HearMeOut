// Calm, warm, safety-first design tokens.
export const colors = {
  bg: '#0B132B',
  surface: '#1C2541',
  surfaceAlt: '#26314F',
  primary: '#5BC0BE',
  primaryDark: '#3A9D9B',
  accent: '#FF8A5B',
  text: '#F5F7FB',
  textMuted: '#9DA3B4',
  border: '#2E3A5C',
  danger: '#E63946',
  success: '#5BC07A',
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
  pill: 999,
} as const;

export const font = {
  title: 28,
  heading: 22,
  body: 16,
  small: 13,
} as const;
