import { Text as RNText, StyleSheet, type TextProps } from 'react-native';
import { colors, font, fonts } from '@/theme';

type Variant = 'title' | 'heading' | 'body' | 'muted';

interface Props extends TextProps {
  variant?: Variant;
}

/** Themed text with a few semantic sizes. Font family encodes the weight (RN
 * doesn't synthesize weights for custom fonts). */
export function Txt({ variant = 'body', style, ...rest }: Props) {
  return <RNText style={[styles[variant], style]} {...rest} />;
}

const styles = StyleSheet.create({
  title: { color: colors.text, fontSize: font.title, fontFamily: fonts.display },
  heading: { color: colors.text, fontSize: font.heading, fontFamily: fonts.displayBold },
  body: { color: colors.text, fontSize: font.body, fontFamily: fonts.body },
  muted: { color: colors.textMuted, fontSize: font.body, fontFamily: fonts.body },
});
