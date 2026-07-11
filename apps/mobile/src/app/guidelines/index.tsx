import { useRouter } from "expo-router";
import { Pressable, StyleSheet, Text, View } from "react-native";
import { Icon } from "@/components/Icon";
import { Screen } from "@/components/Screen";
import { Txt } from "@/components/Text";
import { useT } from "@/lib/i18n";
import { fonts, radius, spacing } from "@/theme";
import { useTheme, useThemedStyles, type ThemedTokens } from "@/theme/ThemeProvider";

// Profile > Guidelines (mockup Journey 6 branch): the promises we all make, here
// to reread anytime. Links to the full community guidelines and the seeker
// agreement. Lives at the app root so it is reachable from onboarding too.
export default function GuidelinesHub() {
  const router = useRouter();
  const { t } = useT();
  const { colors } = useTheme();
  const styles = useThemedStyles(makeStyles);
  return (
    <Screen>
      <View style={styles.topBar}>
        <Pressable hitSlop={10} onPress={() => router.back()}>
          <Icon name="chevron-back" size={26} color={colors.text} />
        </Pressable>
        <Txt variant="heading">{t("profile.guidelines")}</Txt>
        <View style={{ width: 26 }} />
      </View>
      <View style={styles.content}>
        <View style={styles.hero}>
          <Text style={styles.emoji}>📖</Text>
          <Txt variant="muted" style={styles.lead}>
            {t("guide.introLead")}
          </Txt>
        </View>
        <View style={styles.rows}>
          <Row emoji="🤝" label={t("guide.communityRow")} onPress={() => router.push("/guidelines/community")} />
          <Row emoji="💚" label={t("guide.yourAgreementRow")} onPress={() => router.push("/guidelines/seeker")} last />
        </View>
      </View>
    </Screen>
  );
}

function Row({ emoji, label, onPress, last }: { emoji: string; label: string; onPress: () => void; last?: boolean }) {
  const { colors } = useTheme();
  const styles = useThemedStyles(makeStyles);
  return (
    <Pressable style={[styles.row, last && styles.rowLast]} onPress={onPress}>
      <Text style={styles.rowEmoji}>{emoji}</Text>
      <Txt variant="body" style={styles.rowLabel}>
        {label}
      </Txt>
      <Icon name="chevron-forward" size={18} color={colors.textMuted} />
    </Pressable>
  );
}

const makeStyles = (t: ThemedTokens) =>
  StyleSheet.create({
    topBar: { flexDirection: "row", alignItems: "center", justifyContent: "space-between", paddingVertical: spacing.md },
    content: { gap: spacing.lg, paddingTop: spacing.md },
    hero: { alignItems: "center", gap: spacing.sm },
    emoji: { fontSize: 40 },
    lead: { textAlign: "center", lineHeight: 22, maxWidth: 320 },
    rows: {
      borderRadius: radius.lg,
      backgroundColor: t.colors.surface,
      borderWidth: 1,
      borderColor: t.colors.borderSoft,
      overflow: "hidden",
    },
    row: {
      flexDirection: "row",
      alignItems: "center",
      gap: spacing.md,
      paddingVertical: spacing.md,
      paddingHorizontal: spacing.lg,
      borderBottomWidth: 1,
      borderBottomColor: t.colors.borderSoft,
    },
    rowLast: { borderBottomWidth: 0 },
    rowEmoji: { fontSize: 20 },
    rowLabel: { flex: 1 },
  });
