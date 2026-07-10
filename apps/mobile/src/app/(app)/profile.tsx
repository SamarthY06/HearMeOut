import { useRouter } from "expo-router";
import { useEffect, useState, type ComponentProps } from "react";
import { Pressable, ScrollView, StyleSheet, View } from "react-native";
import { appAlert } from "@/components/AppAlert";
import { Avatar } from "@/components/Avatar";
import { Icon } from "@/components/Icon";
import { Screen } from "@/components/Screen";
import { SegmentedControl } from "@/components/SegmentedControl";
import { Txt } from "@/components/Text";
import { api } from "@/lib/api";
import { useT, type Lang } from "@/lib/i18n";
import { useAuth } from "@/store/auth";
import { font, radius, spacing } from "@/theme";
import {
  THEME_LIST,
  useTheme,
  useThemedStyles,
  type ThemedTokens,
} from "@/theme/ThemeProvider";

// The Account hub. Everything that used to live as loose footer tiles / inside
// Preferences (theme + language) now gathers here, reached from the avatar in
// the top-right corner of Home.
export default function ProfileScreen() {
  const router = useRouter();
  const { t, lang, setLang } = useT();
  const { colors, name: themeName, setTheme } = useTheme();
  const styles = useThemedStyles(makeStyles);
  const account = useAuth((s) => s.account);
  const avatar = useAuth((s) => s.avatar);
  const logout = useAuth((s) => s.logout);
  const [balance, setBalance] = useState<number | null>(null);

  useEffect(() => {
    (async () => {
      try {
        const w = await api.wallet();
        setBalance(w.balance_paise);
      } catch {
        /* leave balance unknown */
      }
    })();
  }, []);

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

  const verified = account?.verification_status === "verified";

  return (
    <Screen>
      <View style={styles.topBar}>
        <Pressable hitSlop={10} onPress={() => router.back()}>
          <Icon name="chevron-back" size={26} color={colors.text} />
        </Pressable>
        <Txt variant="heading">{t("profile.title")}</Txt>
        <View style={styles.topBarSpacer} />
      </View>

      <ScrollView
        contentContainerStyle={styles.content}
        showsVerticalScrollIndicator={false}
      >
        <View style={styles.identity}>
          <Avatar name={account?.alias ?? t("common.you")} size={72} avatar={avatar} />
          <View style={styles.identityText}>
            <Txt variant="title">{account?.alias ?? t("common.anonymous")}</Txt>
            {verified && (
              <View style={styles.badge}>
                <Icon name="shield-checkmark" size={14} color={colors.primary} />
                <Txt style={styles.badgeText}>{t("profile.verified")}</Txt>
              </View>
            )}
          </View>
        </View>

        <Pressable style={styles.walletCard} onPress={() => router.push("/(app)/wallet")}>
          <View style={styles.walletLeft}>
            <Icon name="wallet-outline" size={22} color={colors.primary} />
            <Txt variant="body" style={styles.walletLabel}>
              {t("home.wallet")}
            </Txt>
          </View>
          <View style={styles.walletRight}>
            <Txt style={styles.walletBalance}>
              ₹{balance == null ? "…" : (balance / 100).toFixed(0)}
            </Txt>
            <Icon name="chevron-forward" size={20} color={colors.textMuted} />
          </View>
        </Pressable>

        <Txt variant="body" style={styles.sectionLabel}>
          {t("profile.appearance")}
        </Txt>
        <View style={styles.swatchRow}>
          {THEME_LIST.map((th) => {
            const selected = themeName === th.name;
            return (
              <Pressable
                key={th.name}
                onPress={() => setTheme(th.name)}
                hitSlop={6}
                style={[styles.swatch, { backgroundColor: th.swatch }, selected && styles.swatchOn]}
              >
                {selected && <Icon name="checkmark" size={18} color="#FFFFFF" />}
              </Pressable>
            );
          })}
        </View>

        <Txt variant="body" style={styles.sectionLabel}>
          {t("pref.language")}
        </Txt>
        <SegmentedControl<Lang>
          segments={[
            { value: "en", label: "English" },
            { value: "hi", label: "हिन्दी" },
          ]}
          value={lang}
          onChange={setLang}
        />

        <View style={styles.rows}>
          <Row
            icon="person-outline"
            label={t("profile.editProfile")}
            onPress={() => router.push("/(app)/preferences")}
          />
          <Row
            icon="heart-outline"
            label={t("profile.helpSafety")}
            onPress={() => router.push("/(app)/crisis")}
          />
          {account?.is_listener && (
            <Row
              icon="cash-outline"
              label={t("home.earnings")}
              onPress={() => router.push("/(app)/earnings")}
            />
          )}
        </View>

        <Pressable style={styles.logoutRow} onPress={confirmLogout}>
          <Icon name="log-out-outline" size={22} color={colors.danger} />
          <Txt style={styles.logoutText}>{t("common.logout")}</Txt>
        </Pressable>
      </ScrollView>
    </Screen>
  );
}

function Row({
  icon,
  label,
  onPress,
}: {
  icon: ComponentProps<typeof Icon>["name"];
  label: string;
  onPress: () => void;
}) {
  const { colors } = useTheme();
  const styles = useThemedStyles(makeStyles);
  return (
    <Pressable style={styles.row} onPress={onPress}>
      <Icon name={icon} size={22} color={colors.text} />
      <Txt variant="body" style={styles.rowLabel}>
        {label}
      </Txt>
      <Icon name="chevron-forward" size={20} color={colors.textMuted} />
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
    identityText: { gap: spacing.xs },
    badge: {
      flexDirection: "row",
      alignItems: "center",
      gap: spacing.xs,
      alignSelf: "flex-start",
      paddingVertical: 2,
      paddingHorizontal: spacing.sm,
      borderRadius: radius.pill,
      backgroundColor: t.colors.primaryDark,
    },
    badgeText: { color: t.colors.primary, fontSize: font.small, fontFamily: "Inter_600SemiBold" },
    walletCard: {
      flexDirection: "row",
      alignItems: "center",
      justifyContent: "space-between",
      padding: spacing.lg,
      borderRadius: radius.lg,
      backgroundColor: t.colors.surface,
      borderWidth: 1,
      borderColor: t.colors.borderSoft,
      ...t.elevation.sm,
    },
    walletLeft: { flexDirection: "row", alignItems: "center", gap: spacing.sm },
    walletLabel: { fontFamily: "Inter_600SemiBold" },
    walletRight: { flexDirection: "row", alignItems: "center", gap: spacing.xs },
    walletBalance: { color: t.colors.text, fontSize: font.heading, fontFamily: "PlusJakartaSans_700Bold" },
    sectionLabel: { fontFamily: "Inter_600SemiBold", marginBottom: -spacing.sm },
    swatchRow: { flexDirection: "row", flexWrap: "wrap", gap: spacing.md },
    swatch: {
      width: 44,
      height: 44,
      borderRadius: radius.pill,
      alignItems: "center",
      justifyContent: "center",
      borderWidth: 2,
      borderColor: "transparent",
    },
    swatchOn: { borderColor: t.colors.text },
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
    rowLabel: { flex: 1 },
    logoutRow: {
      flexDirection: "row",
      alignItems: "center",
      justifyContent: "center",
      gap: spacing.sm,
      paddingVertical: spacing.md,
    },
    logoutText: { color: t.colors.danger, fontFamily: "Inter_600SemiBold", fontSize: font.body },
  });
