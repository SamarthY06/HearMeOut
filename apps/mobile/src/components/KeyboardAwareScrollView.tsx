import type { ReactNode } from 'react';
import { StyleSheet, View, type StyleProp, type ViewStyle } from 'react-native';
import { KeyboardAwareScrollView as KCScrollView } from 'react-native-keyboard-controller';

interface Props {
  children: ReactNode;
  /** Style for the scrollable content container. */
  contentContainerStyle?: StyleProp<ViewStyle>;
  /** Pinned footer kept below the scroll area (e.g. a Continue button). */
  footer?: ReactNode;
  /** Extra gap kept between the focused field and the keyboard. */
  keyboardGap?: number;
}

/**
 * Scrollable form container that reliably keeps the focused input above the
 * keyboard on BOTH platforms. Backed by react-native-keyboard-controller, whose
 * native driver scrolls the focused field into view on the New Architecture
 * (where the older pure-JS measure/adjustResize approaches were flaky). Requires
 * <KeyboardProvider> mounted at the app root. API unchanged so call sites don't
 * need edits; the optional footer stays pinned below the scroll area.
 */
export function KeyboardAwareScrollView({
  children,
  contentContainerStyle,
  footer,
  keyboardGap = 24,
}: Props) {
  return (
    <View style={styles.fill}>
      <KCScrollView
        style={styles.fill}
        contentContainerStyle={contentContainerStyle}
        bottomOffset={keyboardGap}
        keyboardShouldPersistTaps="handled"
        showsVerticalScrollIndicator={false}
      >
        {children}
      </KCScrollView>
      {footer}
    </View>
  );
}

const styles = StyleSheet.create({
  fill: { flex: 1 },
});
