import { useRouter } from "expo-router";
import { Pressable, StyleSheet, Text, View } from "react-native";
import { Icon } from "@/components/Icon";
import { Screen } from "@/components/Screen";
import { Txt } from "@/components/Text";
import { useT, type Lang } from "@/lib/i18n";
import { fonts, radius, spacing } from "@/theme";
import { useTheme, useThemedStyles, type ThemedTokens } from "@/theme/ThemeProvider";

// Profile > Language (mockup Journey 6 branch). The whole app, in the chosen
// language; in Hindi the companion speaks Hindi too.
const OPTIONS: { value: Lang; flag: string; label: string }[] = [
  { value: "en", flag: "🇬🇧", label: "English" },
  { value: "hi", flag: "🇮🇳", label: "हिन्दी" },
];

export default function Language() {
  const router = useRouter();
  const { t, lang, setLang } = useT();
  const { colors } = useTheme();
  const styles = useThemedStyles(makeStyles);
  return (
    <Screen>
      <View style={styles.topBar}>
        <Pressable hitSlop={10} onPress={() => router.back()}>
          <Icon name="chevron-back" size={26} color={colors.text} />
        </Pressable>
        <View style={styles.crumb}>
          <Text style={styles.crumbText}>
            {t("profile.title")} ▸ {t("profile.language")}
          </Text>
        </View>
        <View style={{ width: 26 }} />
      </View>
      <View style={styles.content}>
        <Txt variant="title">{t("profile.language")}</Txt>
        <Txt variant="muted" style={styles.lead}>
          {t("langscreen.lead")}
        </Txt>
        <View style={styles.rows}>
          {OPTIONS.map((o, i) => {
            const on = lang === o.value;
            return (
              <Pressable
                key={o.value}
                style={[styles.row, i === OPTIONS.length - 1 && styles.rowLast]}
                onPress={() => setLang(o.value)}
              >
                <Text style={styles.flag}>{o.flag}</Text>
                <Txt variant="body" style={styles.rowLabel}>
                  {o.label}
                </Txt>
                {on ? (
                  <Icon name="checkmark" size={20} color={colors.primary} />
                ) : (
                  <Icon name="chevron-forward" size={18} color={colors.textMuted} />
                )}
              </Pressable>
            );
          })}
        </View>
        <Txt variant="muted" style={styles.note}>
          {t("langscreen.note")}
        </Txt>
      </View>
    </Screen>
  );
}

const makeStyles = (t: ThemedTokens) =>
  StyleSheet.create({
    topBar: { flexDirection: "row", alignItems: "center", justifyContent: "space-between", paddingVertical: spacing.md },
    crumb: { backgroundColor: t.colors.primarySoft, borderRadius: radius.pill, paddingHorizontal: spacing.md, paddingVertical: 6 },
    crumbText: { color: t.colors.primaryDark, fontFamily: fonts.bodySemi, fontSize: 12 },
    content: { gap: spacing.md, paddingTop: spacing.sm },
    lead: { lineHeight: 22 },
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
    flag: { fontSize: 22 },
    rowLabel: { flex: 1 },
    note: { lineHeight: 20, marginTop: spacing.sm },
  });
