import type { ImageSourcePropType } from 'react-native';

// Playful illustrated avatars people can pick, no real photo needed, which keeps
// the app lively and anonymous at once. `id` is a short slug persisted on the
// profile (avatar field). An uploaded photo is stored as a uri and takes
// precedence. Falls back to a gradient initial when nothing is set.

export type AvatarId = 'fox' | 'cat' | 'moon' | 'owl' | 'leaf' | 'bear' | 'sun' | 'bird';

export const AVATARS: { id: AvatarId; label: string; image: ImageSourcePropType }[] = [
  { id: 'fox', label: 'Fox', image: require('../../assets/avatars/fox.png') },
  { id: 'cat', label: 'Cat', image: require('../../assets/avatars/cat.png') },
  { id: 'moon', label: 'Moon', image: require('../../assets/avatars/moon.png') },
  { id: 'owl', label: 'Owl', image: require('../../assets/avatars/owl.png') },
  { id: 'leaf', label: 'Sprout', image: require('../../assets/avatars/leaf.png') },
  { id: 'bear', label: 'Bear', image: require('../../assets/avatars/bear.png') },
  { id: 'sun', label: 'Sun', image: require('../../assets/avatars/sun.png') },
  { id: 'bird', label: 'Bird', image: require('../../assets/avatars/bird.png') },
];

const BY_ID = new Map(AVATARS.map((a) => [a.id, a.image]));

// avatarSource resolves a stored avatar value to an image source, or null if it
// should fall back to the gradient initial. Accepts a mascot id, or an uploaded
// photo uri (http/file/content/data).
export function avatarSource(value: string | null | undefined): ImageSourcePropType | null {
  if (!value) return null;
  if (BY_ID.has(value as AvatarId)) return BY_ID.get(value as AvatarId)!;
  if (/^(https?:|file:|content:|data:)/.test(value)) return { uri: value };
  return null;
}
