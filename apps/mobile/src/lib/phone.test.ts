import { isPlausiblePhone, normalizePhone } from './phone';

describe('normalizePhone', () => {
  it('keeps an existing country code', () => {
    expect(normalizePhone('+919812345678')).toBe('+919812345678');
  });
  it('defaults bare 10-digit numbers to +91', () => {
    expect(normalizePhone('9812345678')).toBe('+919812345678');
  });
  it('strips spaces and punctuation', () => {
    expect(normalizePhone('+91 98123-45678')).toBe('+919812345678');
  });
});

describe('isPlausiblePhone', () => {
  it('accepts valid E.164', () => {
    expect(isPlausiblePhone('+919812345678')).toBe(true);
  });
  it('rejects too-short or malformed input', () => {
    expect(isPlausiblePhone('+12')).toBe(false);
    expect(isPlausiblePhone('9812345678')).toBe(false);
  });
});
