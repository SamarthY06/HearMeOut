import { Text as RNText, StyleSheet, type TextProps } from 'react-native';
import { font, fonts } from '@/theme';
import { useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';

type Variant = 'title' | 'heading' | 'body' | 'muted';

interface Props extends TextProps {
  variant?: Variant;
}

/** Themed text with a few semantic sizes. Font family encodes the weight (RN
 * doesn't synthesize weights for custom fonts). */
export function Txt({ variant = 'body', style, ...rest }: Props) {
  const styles = useThemedStyles(makeStyles);
  return <RNText style={[styles[variant], style]} {...rest} />;
}

const makeStyles = (t: ThemedTokens) =>
  StyleSheet.create({
    title: { color: t.colors.text, fontSize: font.title, fontFamily: fonts.serifSemi, letterSpacing: -0.3 },
    heading: { color: t.colors.text, fontSize: font.heading, fontFamily: fonts.serifSemi },
    body: { color: t.colors.text, fontSize: font.body, fontFamily: fonts.body },
    muted: { color: t.colors.textMuted, fontSize: font.body, fontFamily: fonts.body },
  });
