import { StyleSheet, Text, View } from 'react-native';
import { colors, radius } from '@/theme';

interface Props {
  name: string;
  size?: number;
}

// Deterministic warm color per pseudonym so avatars feel personal but reveal
// nothing identifying.
const PALETTE = ['#5BC0BE', '#FF8A5B', '#9B5DE5', '#00BBF9', '#F15BB5', '#FEE440', '#5BC07A'];

function colorFor(name: string): string {
  let h = 0;
  for (let i = 0; i < name.length; i++) h = (h * 31 + name.charCodeAt(i)) >>> 0;
  return PALETTE[h % PALETTE.length];
}

/** Circular initial avatar derived from a pseudonym. */
export function Avatar({ name, size = 48 }: Props) {
  const initial = (name.trim()[0] ?? '?').toUpperCase();
  const bg = colorFor(name || '?');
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
  initial: { color: colors.bg, fontWeight: '800' },
});
