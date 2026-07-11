import { useRouter } from "expo-router";
import { useEffect, useState, type ComponentProps } from "react";
import { Pressable, ScrollView, StyleSheet, View } from "react-native";
import { appAlert } from "@/components/AppAlert";
import { Avatar } from "@/components/Avatar";
import { Icon } from "@/components/Icon";
import { Screen } from "@/components/Screen";
import { Txt } from "@/components/Text";
import { api } from "@/lib/api";
import { useT } from "@/lib/i18n";
import { useAuth } from "@/store/auth";
import { font, fonts, radius, spacing } from "@/theme";
import {
  THEME_LIST,
  useTheme,
  useThemedStyles,
  type ThemedTokens,
} from "@/theme/ThemeProvider";

// The Account hub (mockup Journey 6): a list of parallel destinations, each row
// opening its own screen. Reached from the avatar in the top-right of Home.
export default function ProfileScreen() {
  const router = useRouter();
  const { t, lang } = useT();
  const { colors, name: themeName } = useTheme();
  const styles = useThemedStyles(makeStyles);
  const account = useAuth((s) => s.account);
  const avatar = useAuth((s) => s.avatar);
  const logout = useAuth((s) => s.logout);
  const [balance, setBalance] = useState<number | null>(null);
  const [earned, setEarned] = useState<number | null>(null);

  useEffect(() => {
    (async () => {
      try {
        setBalance((await api.wallet()).balance_paise);
      } catch {
        /* leave unknown */
      }
      if (account?.is_listener) {
        try {
          setEarned((await api.earnings()).lifetime_earned_paise);
        } catch {
          /* leave unknown */
        }
      }
    })();
  }, [account?.is_listener]);

  const confirmLogout = () => {
    appAlert(t("home.logoutTitle"), t("home.logoutBody"), [
      { text: t("common.cancel"), style: "cancel" },
      {
        text: t("common.logout"),
        style: "destructive",
        onPress: () => {
          void logout();
          router.replace("/(auth)/sign-in");
        },
      },
    ]);
  };

  const rupees = (p: number | null) => (p == null ? "…" : `₹${(p / 100).toFixed(0)}`);
  const themeLabel = THEME_LIST.find((th) => th.name === themeName)?.label ?? "";

  return (
    <Screen>
      <View style={styles.topBar}>
        <Pressable hitSlop={10} onPress={() => router.back()}>
          <Icon name="chevron-back" size={26} color={colors.text} />
        </Pressable>
        <Txt variant="heading">{t("profile.title")}</Txt>
        <View style={styles.topBarSpacer} />
      </View>

      <ScrollView contentContainerStyle={styles.content} showsVerticalScrollIndicator={false}>
        <View style={styles.identity}>
          <Avatar name={account?.alias ?? t("common.you")} size={72} avatar={avatar} />
          <View style={styles.identityText}>
            <Txt variant="title">{account?.alias ?? t("common.anonymous")}</Txt>
            {account?.is_listener && (
              <Txt variant="muted">{t("profile.seekerAlsoListener")}</Txt>
            )}
          </View>
        </View>

        <View style={styles.rows}>
          <Row
            icon="wallet-outline"
            label={t("profile.wallet")}
            value={rupees(balance)}
            onPress={() => router.push("/(app)/wallet")}
          />
          {account?.is_listener && (
            <Row
              icon="cash-outline"
              label={t("profile.earnings")}
              value={rupees(earned)}
              onPress={() => router.push("/(app)/earnings")}
            />
          )}
          <Row
            icon="color-palette-outline"
            label={t("profile.appearance")}
            value={themeLabel}
            onPress={() => router.push("/(app)/appearance")}
          />
          <Row
            icon="language-outline"
            label={t("profile.language")}
            value={lang === "hi" ? "हिन्दी" : "English"}
            onPress={() => router.push("/(app)/language")}
          />
          <Row
            icon="person-outline"
            label={t("profile.personalInfo")}
            onPress={() => router.push("/(app)/preferences")}
          />
          <Row
            icon="document-text-outline"
            label={t("profile.guidelines")}
            onPress={() => router.push("/guidelines")}
          />
          <Row
            icon="shield-checkmark-outline"
            label={t("profile.helpSafety")}
            onPress={() => router.push("/(app)/crisis")}
            last
          />
        </View>

        <Pressable style={styles.logoutRow} onPress={confirmLogout}>
          <Icon name="log-out-outline" size={22} color={colors.danger} />
          <Txt style={styles.logoutText}>{t("common.logout")}</Txt>
        </Pressable>
      </ScrollView>
    </Screen>
  );
}

// A hub row: a soft icon chip, a label, and either a muted value or a chevron.
function Row({
  icon,
  label,
  value,
  onPress,
  last,
}: {
  icon: ComponentProps<typeof Icon>["name"];
  label: string;
  value?: string;
  onPress: () => void;
  last?: boolean;
}) {
  const { colors } = useTheme();
  const styles = useThemedStyles(makeStyles);
  return (
    <Pressable style={[styles.row, last && styles.rowLast]} onPress={onPress}>
      <View style={styles.rowIcon}>
        <Icon name={icon} size={18} color={colors.primaryDark} />
      </View>
      <Txt variant="body" style={styles.rowLabel}>
        {label}
      </Txt>
      {value ? <Txt variant="muted" style={styles.rowValue}>{value}</Txt> : null}
      <Icon name="chevron-forward" size={18} color={colors.textMuted} />
    </Pressable>
  );
}

const makeStyles = (t: ThemedTokens) =>
  StyleSheet.create({
    topBar: {
      flexDirection: "row",
      alignItems: "center",
      justifyContent: "space-between",
      paddingVertical: spacing.md,
    },
    topBarSpacer: { width: 26 },
    content: { paddingBottom: spacing.xl, gap: spacing.lg },
    identity: { flexDirection: "row", alignItems: "center", gap: spacing.md, marginTop: spacing.sm },
    identityText: { gap: spacing.xs, flex: 1 },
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
      paddingHorizontal: spacing.md,
      borderBottomWidth: 1,
      borderBottomColor: t.colors.borderSoft,
    },
    rowLast: { borderBottomWidth: 0 },
    rowIcon: {
      width: 34,
      height: 34,
      borderRadius: radius.sm,
      backgroundColor: t.colors.primarySoft,
      alignItems: "center",
      justifyContent: "center",
    },
    rowLabel: { flex: 1, fontFamily: fonts.bodySemi },
    rowValue: { fontSize: font.small },
    logoutRow: {
      flexDirection: "row",
      alignItems: "center",
      justifyContent: "center",
      gap: spacing.sm,
      paddingVertical: spacing.md,
    },
    logoutText: { color: t.colors.danger, fontFamily: fonts.bodySemi, fontSize: font.body },
  });
