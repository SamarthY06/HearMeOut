import { Image, StyleSheet, Text, View } from 'react-native';
import { avatarSource } from '@/lib/avatars';
import { radius } from '@/theme';
import { useTheme } from '@/theme/ThemeProvider';

interface Props {
  name: string;
  size?: number;
  /** A picked mascot id or an uploaded photo uri. When set, shown instead of the initial. */
  avatar?: string | null;
}

// Deterministic tint per pseudonym so the fallback initial feels personal but
// reveals nothing identifying. Drawn from the ACTIVE theme (dark-enough tones so
// the white initial stays legible), so it recolors with the palette.
function colorFor(name: string, options: string[]): string {
  let h = 0;
  for (let i = 0; i < name.length; i++) h = (h * 31 + name.charCodeAt(i)) >>> 0;
  return options[h % options.length];
}

/** Circular avatar: a chosen illustrated character / uploaded photo, else a
 *  warm gradient initial derived from the pseudonym. */
export function Avatar({ name, size = 48, avatar }: Props) {
  const { colors } = useTheme();
  const src = avatarSource(avatar);
  if (src) {
    return (
      <Image
        source={src}
        style={{ width: size, height: size, borderRadius: size / 2, backgroundColor: colors.surfaceAlt }}
      />
    );
  }
  const initial = (name.trim()[0] ?? '?').toUpperCase();
  const bg = colorFor(name || '?', [colors.primary, colors.primaryDark, colors.success]);
  return (
    <View
      style={[
        styles.circle,
        { width: size, height: size, borderRadius: size / 2, backgroundColor: bg },
      ]}
    >
      <Text style={[styles.initial, { fontSize: size * 0.42 }]}>{initial}</Text>
    </View>
  );
}

const styles = StyleSheet.create({
  circle: { alignItems: 'center', justifyContent: 'center', borderRadius: radius.pill },
  initial: { color: '#FFFFFF', fontWeight: '800' },
});
