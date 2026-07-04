import { StyleSheet, Text, View } from "react-native";
import { Icon } from "./Icon";
import { colors, font, fonts, radius, spacing } from "@/theme";

/** Small "Verified" pill shown on identity-verified listeners. */
export function VerifiedBadge() {
  return (
    <View style={styles.verified}>
      <Icon name="checkmark-circle" size={13} color={colors.success} />
      <Text style={styles.verifiedText}>Verified</Text>
    </View>
  );
}

/**
 * Rating shows the listener's star rating, or "New" when they have no sessions
 * yet (rating === 0). The post-session rating write path lands in a later phase.
 */
export function Rating({
  rating,
  sessions,
}: {
  rating: number;
  sessions: number;
}) {
  if (rating <= 0 || sessions <= 0) {
    return <Text style={styles.new}>New listener</Text>;
  }
  return (
    <View style={styles.ratingRow}>
      <Icon name="star" size={13} color={colors.accent} />
      <Text style={styles.rating}>
        {rating.toFixed(1)} <Text style={styles.ratingCount}>({sessions})</Text>
      </Text>
    </View>
  );
}

const styles = StyleSheet.create({
  verified: {
    flexDirection: "row",
    alignItems: "center",
    gap: 4,
    backgroundColor: "rgba(91,192,122,0.15)",
    borderRadius: radius.pill,
    paddingHorizontal: spacing.sm,
    paddingVertical: 2,
  },
  verifiedText: {
    color: colors.success,
    fontSize: font.small,
    fontFamily: fonts.bodySemi,
  },
  ratingRow: { flexDirection: "row", alignItems: "center", gap: 4 },
  rating: {
    color: colors.accent,
    fontSize: font.small,
    fontFamily: fonts.bodySemi,
  },
  ratingCount: { color: colors.textMuted, fontFamily: fonts.bodyMedium },
  new: {
    color: colors.textMuted,
    fontSize: font.small,
    fontFamily: fonts.bodyMedium,
  },
});
