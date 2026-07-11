import { StyleSheet, Text, View } from "react-native";
import { Icon } from "./Icon";
import { font, fonts, radius, spacing } from "@/theme";
import { useTheme, useThemedStyles, type ThemedTokens } from "@/theme/ThemeProvider";

/** Small "Verified" pill shown on identity-verified listeners. */
export function VerifiedBadge() {
  const { colors } = useTheme();
  const styles = useThemedStyles(makeStyles);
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
  const { colors } = useTheme();
  const styles = useThemedStyles(makeStyles);
  if (rating <= 0 || sessions <= 0) {
    return <Text style={styles.new}>New listener</Text>;
  }
  return (
    <View style={styles.ratingRow}>
      <Icon name="star" size={13} color={colors.honey} />
      <Text style={styles.rating}>
        {rating.toFixed(1)} <Text style={styles.ratingCount}>({sessions})</Text>
      </Text>
    </View>
  );
}

const makeStyles = (t: ThemedTokens) =>
  StyleSheet.create({
    verified: {
      flexDirection: "row",
      alignItems: "center",
      gap: 4,
      backgroundColor: t.colors.primarySoft,
      borderRadius: radius.pill,
      paddingHorizontal: spacing.sm,
      paddingVertical: 2,
    },
    verifiedText: {
      color: t.colors.success,
      fontSize: font.small,
      fontFamily: fonts.bodySemi,
    },
    ratingRow: { flexDirection: "row", alignItems: "center", gap: 4 },
    rating: {
      color: t.colors.honey,
      fontSize: font.small,
      fontFamily: fonts.bodySemi,
    },
    ratingCount: { color: t.colors.textMuted, fontFamily: fonts.bodyMedium },
    new: {
      color: t.colors.textMuted,
      fontSize: font.small,
      fontFamily: fonts.bodyMedium,
    },
  });
