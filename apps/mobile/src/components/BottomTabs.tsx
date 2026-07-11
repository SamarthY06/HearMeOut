import { useRouter } from "expo-router";
import { Ionicons } from "@expo/vector-icons";
import { Pressable, StyleSheet, View } from "react-native";
import { Txt } from "@/components/Text";
import { useT } from "@/lib/i18n";
import { font, fonts, spacing } from "@/theme";
import { useTheme, useThemedStyles, type ThemedTokens } from "@/theme/ThemeProvider";

type TabKey = "home" | "people";
type IoniconName = keyof typeof Ionicons.glyphMap;

// The two real destinations of the app: Home and People. There is no Discover /
// Browse tab, matching is automatic and a seeker cannot pick a specific stranger,
// so a listener marketplace would contradict the product. We navigate with
// router.navigate (not replace): it pops back to a tab already in the history or
// pushes it otherwise, so tabs never stack up AND the hardware/gesture back still
// returns to the previous tab instead of exiting the app.
const TABS: {
  key: TabKey;
  route: "/(app)/home" | "/(app)/connections";
  icon: IoniconName;
  labelKey: string;
}[] = [
  { key: "home", route: "/(app)/home", icon: "home", labelKey: "tabs.home" },
  { key: "people", route: "/(app)/connections", icon: "people", labelKey: "tabs.people" },
];

/**
 * Presentational bottom tab bar. Pinned to the bottom of a Screen (whose
 * SafeAreaView already handles the bottom safe-area inset, so we don't add it
 * again here). The active item is tinted with the palette primary, the rest
 * with the muted text colour.
 */
export function BottomTabs({ active }: { active: TabKey }) {
  const router = useRouter();
  const { t } = useT();
  const { colors } = useTheme();
  const styles = useThemedStyles(makeStyles);
  return (
    <View style={styles.bar}>
      {TABS.map((tab) => {
        const on = tab.key === active;
        const tint = on ? colors.primary : colors.textMuted;
        return (
          <Pressable
            key={tab.key}
            style={styles.item}
            hitSlop={8}
            onPress={() => {
              if (!on) router.navigate(tab.route);
            }}
          >
            <Ionicons name={on ? tab.icon : (`${tab.icon}-outline` as IoniconName)} size={24} color={tint} />
            <Txt style={[styles.label, { color: tint }]}>{t(tab.labelKey)}</Txt>
          </Pressable>
        );
      })}
    </View>
  );
}

const makeStyles = (t: ThemedTokens) =>
  StyleSheet.create({
    bar: {
      flexDirection: "row",
      borderTopWidth: 1,
      borderTopColor: t.colors.borderSoft,
      backgroundColor: t.colors.surface,
      paddingTop: spacing.sm,
      paddingBottom: spacing.sm,
    },
    item: { flex: 1, alignItems: "center", gap: 2, paddingVertical: spacing.xs },
    label: { fontSize: font.small, fontFamily: fonts.bodyMedium },
  });
