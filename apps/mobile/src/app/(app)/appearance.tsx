import { useRouter } from "expo-router";
import { Pressable, ScrollView, StyleSheet, Text, View } from "react-native";
import { Icon } from "@/components/Icon";
import { Screen } from "@/components/Screen";
import { Txt } from "@/components/Text";
import { ThemeSwatchCard } from "@/components/ThemeSwatchCard";
import { useT } from "@/lib/i18n";
import { fonts, palettes, radius, spacing } from "@/theme";
import {
  THEME_LIST,
  useTheme,
  useThemedStyles,
  type ThemedTokens,
} from "@/theme/ThemeProvider";

// Profile > Appearance (mockup Journey 6 branch): the 6-theme picker. Switching
// recolors the whole app instantly (the choice is persisted per device).
export default function Appearance() {
  const router = useRouter();
  const { t } = useT();
  const { colors, name: themeName, setTheme } = useTheme();
  const styles = useThemedStyles(makeStyles);
  return (
    <Screen>
      <View style={styles.topBar}>
        <Pressable hitSlop={10} onPress={() => router.back()}>
          <Icon name="chevron-back" size={26} color={colors.text} />
        </Pressable>
        <View style={styles.crumb}>
          <Text style={styles.crumbText}>
            {t("profile.title")} ▸ {t("profile.appearance")}
          </Text>
        </View>
        <View style={{ width: 26 }} />
      </View>
      <ScrollView contentContainerStyle={styles.content} showsVerticalScrollIndicator={false}>
        <Txt variant="title">{t("profile.appearance")}</Txt>
        <Txt variant="muted" style={styles.lead}>
          {t("appearance.lead")}
        </Txt>
        <View style={styles.grid}>
          {THEME_LIST.map((p) => (
            <View key={p.name} style={styles.cell}>
              <ThemeSwatchCard
                name={p.label}
                primary={p.swatch}
                ground={palettes[p.name].colors.bg}
                selected={themeName === p.name}
                onPress={() => setTheme(p.name)}
              />
            </View>
          ))}
        </View>
      </ScrollView>
    </Screen>
  );
}

const makeStyles = (t: ThemedTokens) =>
  StyleSheet.create({
    topBar: { flexDirection: "row", alignItems: "center", justifyContent: "space-between", paddingVertical: spacing.md },
    crumb: { backgroundColor: t.colors.primarySoft, borderRadius: radius.pill, paddingHorizontal: spacing.md, paddingVertical: 6 },
    crumbText: { color: t.colors.primaryDark, fontFamily: fonts.bodySemi, fontSize: 12 },
    content: { paddingBottom: spacing.xl, gap: spacing.md },
    lead: { lineHeight: 22, marginBottom: spacing.sm },
    grid: { flexDirection: "row", flexWrap: "wrap", justifyContent: "space-between", rowGap: spacing.md },
    cell: { width: "48%" },
  });
