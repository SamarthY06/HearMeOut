import type { ImageSourcePropType } from 'react-native';

// The two AI companions. Kept intentionally small (one woman, one man), young and
// warm, each with a real personality, not a one-liner. The `id` matches the
// backend persona value sent on /v1/ai/start and the agent's prompt in
// services/agent/companion.py. Images are our own illustrated characters.
export type PersonaId = 'ava' | 'arjun';

export interface Persona {
  id: PersonaId;
  name: string;
  age: number;
  image: ImageSourcePropType;
  /** One warm line under the name. */
  tagline: string;
  /** A few sentences of real personality (shown on the chooser). */
  about: string;
  /** What they're especially good for. */
  bestFor: string;
  /** The feeling of talking to them. */
  vibe: string;
}

export const PERSONAS: Persona[] = [
  {
    id: 'ava',
    name: 'Ava',
    age: 26,
    image: require('../../assets/personas/ava.png'),
    tagline: 'Bright, warm, quietly wise',
    about:
      "Ava is the friend who texts back at 2am and somehow always knows what to say. She's playful and quick, but she reads between the lines, so you feel understood before you've even finished the sentence. She'll sit with the hard stuff without flinching, and make you smile on the way out.",
    bestFor: 'Everyday overwhelm, relationships, feeling stuck',
    vibe: 'Like your most emotionally-intelligent friend',
  },
  {
    id: 'arjun',
    name: 'Arjun',
    age: 28,
    image: require('../../assets/personas/arjun.png'),
    tagline: 'Calm, grounded, easy to trust',
    about:
      "Arjun has the kind of steadiness that makes a room feel safe. He never rushes you, never judges, and has a dry warmth that takes the edge off a heavy day. When your thoughts are racing, he's the one who slows everything down and helps you breathe.",
    bestFor: 'Anxiety, big decisions, low days',
    vibe: 'Like a steady friend who truly listens',
  },
];

export function personaById(id: PersonaId | string | null | undefined): Persona {
  return PERSONAS.find((p) => p.id === id) ?? PERSONAS[0];
}
