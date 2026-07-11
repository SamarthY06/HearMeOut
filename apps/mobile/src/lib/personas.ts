import type { ImageSourcePropType } from 'react-native';
import type { Lang } from './i18n';

// The two AI companions. Kept intentionally small (one woman, one man), young and
// warm, each with a real personality, not a one-liner. The `id` matches the
// backend persona value sent on /v1/ai/start and the agent's prompt in
// services/agent/companion.py. Images are our own illustrated characters. Copy is
// localized (en/hi) so the whole chooser reads in the selected language.
export type PersonaId = 'ava' | 'arjun';

/** The localizable copy for a persona (everything except name/age/image). */
export interface PersonaCopy {
  /** One warm line under the name. */
  tagline: string;
  /** A few sentences of real personality (shown on the chooser). */
  about: string;
  /** What they're especially good for. */
  bestFor: string;
  /** The feeling of talking to them. */
  vibe: string;
}

export interface Persona {
  id: PersonaId;
  name: string;
  age: number;
  image: ImageSourcePropType;
  /** Localized copy keyed by language. */
  copy: Record<Lang, PersonaCopy>;
}

export const PERSONAS: Persona[] = [
  {
    id: 'ava',
    name: 'Ava',
    age: 23,
    image: require('../../assets/art/cream/ava.png'),
    copy: {
      en: {
        tagline: 'Bright, warm, quietly wise',
        about:
          "Ava is the friend who texts back at 2am and somehow always knows what to say. She's playful and quick, but she reads between the lines, so you feel understood before you've even finished the sentence. She'll sit with the hard stuff without flinching, and make you smile on the way out.",
        bestFor: 'Everyday overwhelm, relationships, feeling stuck',
        vibe: 'Like your most emotionally-intelligent friend',
      },
      hi: {
        tagline: 'उज्ज्वल, गर्मजोशी भरी, शांत समझदार',
        about:
          'Ava वो दोस्त है जो रात 2 बजे भी जवाब देती है और हमेशा जानती है कि क्या कहना है। वह चंचल और तेज़ है, पर वह पंक्तियों के बीच पढ़ लेती है, इसलिए आप वाक्य पूरा करने से पहले ही समझा हुआ महसूस करते हैं। वह मुश्किल बातों के साथ बिना घबराए बैठती है, और जाते-जाते आपको मुस्कुरा देती है।',
        bestFor: 'रोज़मर्रा का बोझ, रिश्ते, अटका हुआ महसूस करना',
        vibe: 'आपके सबसे समझदार दोस्त जैसी',
      },
    },
  },
  {
    id: 'arjun',
    name: 'Arjun',
    age: 24,
    image: require('../../assets/art/cream/arjun.png'),
    copy: {
      en: {
        tagline: 'Calm, grounded, easy to trust',
        about:
          "Arjun has the kind of steadiness that makes a room feel safe. He never rushes you, never judges, and has a dry warmth that takes the edge off a heavy day. When your thoughts are racing, he's the one who slows everything down and helps you breathe.",
        bestFor: 'Anxiety, big decisions, low days',
        vibe: 'Like a steady friend who truly listens',
      },
      hi: {
        tagline: 'शांत, स्थिर, आसानी से भरोसेमंद',
        about:
          'Arjun में वो स्थिरता है जो किसी भी जगह को सुरक्षित महसूस कराती है। वह कभी जल्दबाज़ी नहीं करता, कभी आपको आँकता नहीं, और उसमें एक हल्की गर्मजोशी है जो भारी दिन की तकलीफ़ कम कर देती है। जब आपके विचार दौड़ रहे हों, वही सब कुछ धीमा करके आपको साँस लेने में मदद करता है।',
        bestFor: 'चिंता, बड़े फ़ैसले, उदास दिन',
        vibe: 'एक स्थिर दोस्त जैसा जो सच में सुनता है',
      },
    },
  },
];

export function personaById(id: PersonaId | string | null | undefined): Persona {
  return PERSONAS.find((p) => p.id === id) ?? PERSONAS[0];
}

/** The persona's copy in the given language (falls back to English). */
export function personaCopy(p: Persona, lang: Lang): PersonaCopy {
  return p.copy[lang] ?? p.copy.en;
}
