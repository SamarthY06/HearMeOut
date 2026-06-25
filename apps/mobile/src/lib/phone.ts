/**
 * Normalises user phone input to E.164. Defaults to India (+91) for bare
 * 10-digit numbers, which is our launch market.
 */
export function normalizePhone(input: string): string {
  const digits = input.replace(/[^\d+]/g, '');
  if (digits.startsWith('+')) return digits;
  if (digits.length === 10) return `+91${digits}`;
  return `+${digits}`;
}

/** Loose check that a value looks like a plausible E.164 number. */
export function isPlausiblePhone(e164: string): boolean {
  return /^\+\d{8,15}$/.test(e164);
}
