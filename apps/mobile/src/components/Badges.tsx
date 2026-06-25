import { StyleSheet, Text, View } from 'react-native';
import { colors, font, radius, spacing } from '@/theme';

/** Small "Verified" pill shown on identity-verified listeners. */
export function VerifiedBadge() {
  return (
    <View style={styles.verified}>
      <Text style={styles.verifiedText}>✓ Verified</Text>
    </View>
  );
}

/**
 * Rating shows the listener's star rating, or "New" when they have no sessions
 * yet (rating === 0). The post-session rating write path lands in a later phase.
 */
export function Rating({ rating, sessions }: { rating: number; sessions: number }) {
  if (rating <= 0 || sessions <= 0) {
    return <Text style={styles.new}>New listener</Text>;
  }
  return (
    <Text style={styles.rating}>
      ★ {rating.toFixed(1)} <Text style={styles.ratingCount}>({sessions})</Text>
    </Text>
  );
}

const styles = StyleSheet.create({
  verified: {
    backgroundColor: 'rgba(91,192,122,0.15)',
    borderRadius: radius.pill,
    paddingHorizontal: spacing.sm,
    paddingVertical: 2,
  },
  verifiedText: { color: colors.success, fontSize: font.small, fontWeight: '700' },
  rating: { color: colors.accent, fontSize: font.small, fontWeight: '700' },
  ratingCount: { color: colors.textMuted, fontWeight: '600' },
  new: { color: colors.textMuted, fontSize: font.small, fontWeight: '600' },
});
