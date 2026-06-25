import type { Gender } from './types';

// Shared option sets so onboarding, preferences, discovery filters, and the
// matcher all speak the same vocabulary (matching is exact-string overlap).
export const LANGUAGES = ['English', 'Hindi', 'Punjabi', 'Bengali', 'Tamil', 'Telugu', 'Marathi'];

export const TOPICS = [
  'Stress',
  'Anxiety',
  'Relationships',
  'Work',
  'Family',
  'Loneliness',
  'Studies',
  'Grief',
];

export const GENDERS: { value: Gender; label: string }[] = [
  { value: 'female', label: 'Woman' },
  { value: 'male', label: 'Man' },
  { value: 'nonbinary', label: 'Non-binary' },
  { value: 'undisclosed', label: 'Prefer not to say' },
];

export function genderLabel(g?: Gender | null): string {
  return GENDERS.find((x) => x.value === g)?.label ?? 'Not specified';
}

// Conversation-starter prompts. Users answer a few so listeners (and seekers)
// have a warm, human way to begin - never anything identifying.
export const PROMPT_QUESTIONS = [
  'A good day for me is',
  'Something that calms me down',
  'I feel most understood when',
  "Lately I've been thinking about",
  'You can talk to me about',
  'A small thing that made me smile',
];
