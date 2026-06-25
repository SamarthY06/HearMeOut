import { Text as RNText, StyleSheet, type TextProps } from 'react-native';
import { colors, font } from '@/theme';

type Variant = 'title' | 'heading' | 'body' | 'muted';

interface Props extends TextProps {
  variant?: Variant;
}

/** Themed text with a few semantic sizes. */
export function Txt({ variant = 'body', style, ...rest }: Props) {
  return <RNText style={[styles[variant], style]} {...rest} />;
}

const styles = StyleSheet.create({
  title: { color: colors.text, fontSize: font.title, fontWeight: '800' },
  heading: { color: colors.text, fontSize: font.heading, fontWeight: '700' },
  body: { color: colors.text, fontSize: font.body },
  muted: { color: colors.textMuted, fontSize: font.body },
});
