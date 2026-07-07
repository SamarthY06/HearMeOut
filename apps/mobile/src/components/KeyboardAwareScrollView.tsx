import type { ReactNode } from 'react';
import {
  KeyboardAvoidingView,
  Platform,
  ScrollView,
  StyleSheet,
  type StyleProp,
  type ViewStyle,
} from 'react-native';

interface Props {
  children: ReactNode;
  /** Style for the scrollable content container. */
  contentContainerStyle?: StyleProp<ViewStyle>;
  /**
   * Pinned footer kept below the scroll area (e.g. a Continue button). It stays
   * visible and is lifted above the keyboard on iOS.
   */
  footer?: ReactNode;
  /** Extra offset (e.g. a header above this view) so content clears the keyboard. */
  keyboardVerticalOffset?: number;
}

/**
 * Scrollable form container that keeps text inputs above the keyboard.
 *
 * iOS: `KeyboardAvoidingView` with `padding` shrinks the area so the focused
 * field (and any pinned footer) stay visible. Android relies on the manifest's
 * `windowSoftInputMode=adjustResize`, which resizes the window so the ScrollView
 * scrolls the focused input into view, so we leave `behavior` undefined there to
 * avoid double-insetting. `keyboardShouldPersistTaps="handled"` keeps chips and
 * buttons tappable while the keyboard is open.
 */
export function KeyboardAwareScrollView({
  children,
  contentContainerStyle,
  footer,
  keyboardVerticalOffset = 0,
}: Props) {
  return (
    <KeyboardAvoidingView
      style={styles.fill}
      behavior={Platform.OS === 'ios' ? 'padding' : undefined}
      keyboardVerticalOffset={keyboardVerticalOffset}
    >
      <ScrollView
        contentContainerStyle={contentContainerStyle}
        keyboardShouldPersistTaps="handled"
        keyboardDismissMode="interactive"
        showsVerticalScrollIndicator={false}
      >
        {children}
      </ScrollView>
      {footer}
    </KeyboardAvoidingView>
  );
}

const styles = StyleSheet.create({
  fill: { flex: 1 },
});
