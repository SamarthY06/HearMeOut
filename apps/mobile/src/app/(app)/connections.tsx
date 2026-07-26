import { useRouter } from "expo-router";
import { useEffect, useState } from "react";
import { Image, Pressable, ScrollView, StyleSheet, View } from "react-native";
import { appAlert } from "@/components/AppAlert";
import { Avatar } from "@/components/Avatar";
import { BottomTabs } from "@/components/BottomTabs";
import { Icon } from "@/components/Icon";
import { Screen } from "@/components/Screen";
import { Txt } from "@/components/Text";
import { api } from "@/lib/api";
import { useT } from "@/lib/i18n";
import { PERSONAS } from "@/lib/personas";
import type { Connection } from "@/lib/types";
import { font, fonts, radius, spacing } from "@/theme";
import { useTheme, useThemedStyles, type ThemedTokens } from "@/theme/ThemeProvider";

// Compact, language-neutral relative time for the "last talked" metadata line
// (no i18n keys exist for this, so we keep it to short numeric units).
function relTime(iso: string): string {
  const then = new Date(iso).getTime();
  if (!Number.isFinite(then)) return "";
  const diff = Date.now() - then;
  const min = Math.floor(diff / 60_000);
  if (min < 1) return "now";
  if (min < 60) return `${min}m`;
  const hr = Math.floor(min / 60);
  if (hr < 24) return `${hr}h`;
  const day = Math.floor(hr / 24);
  if (day < 7) return `${day}d`;
  const wk = Math.floor(day / 7);
  if (wk < 5) return `${wk}w`;
  return `${Math.floor(day / 30)}mo`;
}

export default function ConnectionsScreen() {
  const router = useRouter();
  const { t } = useT();
  const styles = useThemedStyles(makeStyles);
  const { colors } = useTheme();
  const [items, setItems] = useState<Connection[]>([]);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    (async () => {
      try {
        const res = await api.connections();
        setItems(res.connections);
      } catch {
        /* show empty state */
      } finally {
        setLoading(false);
      }
    })();
  }, []);

  // Open a connection like a messaging inbox: if a persistent thread already
  // exists (session_id), jump straight into it. Only when there's no thread do we
  // fall back to the matcher (request a session preferring them, then wait on the
  // search screen) to (re)establish one.
  const open = (c: Connection) => {
    if (c.session_id) {
      router.push({
        pathname: "/(app)/session/[id]",
        params: { id: c.session_id, mode: "chat", peer: c.listener_alias },
      });
      return;
    }
    // A listener cannot re-match a seeker, so with no open thread there's nothing
    // to reopen: the conversation has ended and the row is non-actionable.
    if (c.as_listener) return;
    void reconnect(c);
  };

  const reconnect = async (c: Connection) => {
    try {
      const res = await api.requestSession("chat", {
        preferredListenerId: c.listener_id,
      });
      router.push({
        pathname: "/(app)/searching",
        params: { requestId: res.request_id, mode: "chat" },
      });
    } catch {
      appAlert(
        t("conn.unavailable", { name: c.listener_alias }),
        t("conn.unavailableBody"),
      );
    }
  };

  return (
    <Screen gradient>
      <View style={styles.header}>
        <Txt variant="title">{t("conn.title")}</Txt>
        <Txt variant="muted">{t("conn.lead")}</Txt>
      </View>

      <ScrollView
        contentContainerStyle={styles.scroll}
        showsVerticalScrollIndicator={false}
      >
        {/* Past human listeners (the only ones you can go back to). */}
        {loading ? (
          <Txt variant="muted">{t("common.loading")}</Txt>
        ) : items.length === 0 ? (
          <Txt variant="muted">{t("conn.none")}</Txt>
        ) : (
          <View style={styles.rows}>
            {items.map((item) => {
              const rel = relTime(item.last_seen);
              // Listener-side row with no open thread: the conversation has ended
              // and there's no way to re-match, so the row is non-actionable.
              const ended = item.as_listener && !item.session_id;
              return (
                <Pressable
                  key={item.listener_id}
                  style={styles.row}
                  disabled={ended}
                  onPress={() => open(item)}
                >
                  <Avatar name={item.listener_alias} size={48} />
                  <View style={styles.rowBody}>
                    <View style={styles.nameRow}>
                      <Txt style={styles.name}>{item.listener_alias}</Txt>
                      <Icon
                        name="checkmark-circle"
                        size={15}
                        color={colors.primary}
                      />
                    </View>
                    <Txt variant="muted" style={styles.meta}>
                      {item.session_count}{" "}
                      {item.session_count === 1 ? t("conn.talk") : t("conn.talks")}
                      {rel ? ` · ${rel}` : ""}
                    </Txt>
                  </View>
                  {ended ? (
                    <View style={styles.mutedChip}>
                      <Txt style={styles.mutedLabel}>{t("conn.ended")}</Txt>
                    </View>
                  ) : (
                    <View style={styles.actionChip}>
                      <Txt style={styles.actionLabel}>
                        {item.session_id ? t("conn.openChat") : t("conn.reconnect")}
                      </Txt>
                    </View>
                  )}
                </Pressable>
              );
            })}
          </View>
        )}

        {/* AI companions: always available, remember past talks, resume anytime. */}
        <Txt style={styles.sectionLabel}>{t("conn.companions")}</Txt>
        <View style={styles.rows}>
          {PERSONAS.map((p) => (
            <Pressable
              key={p.id}
              style={styles.row}
              onPress={() =>
                router.push({ pathname: "/(app)/ai-session", params: { persona: p.id } })
              }
            >
              <Image source={p.image} style={styles.companionImg} />
              <View style={styles.rowBody}>
                <Txt style={styles.name}>{p.name}</Txt>
                <Txt variant="muted" style={styles.meta}>
                  {t("ai.remembers", { name: p.name })}
                </Txt>
              </View>
              <View style={styles.actionChip}>
                <Txt style={styles.actionLabel}>{t("ai.continueTalking")}</Txt>
              </View>
            </Pressable>
          ))}
        </View>
      </ScrollView>

      <BottomTabs active="people" />
    </Screen>
  );
}

const makeStyles = (t: ThemedTokens) =>
  StyleSheet.create({
    header: { paddingTop: spacing.lg, paddingBottom: spacing.md, gap: spacing.xs },
    scroll: { paddingBottom: spacing.xl },
    rows: { gap: spacing.sm },
    row: {
      flexDirection: "row",
      alignItems: "center",
      gap: spacing.md,
      padding: spacing.md,
      borderRadius: radius.lg,
      backgroundColor: t.colors.surface,
      borderWidth: 1,
      borderColor: t.colors.borderSoft,
      ...t.elevation.sm,
    },
    rowBody: { flex: 1, gap: 2 },
    nameRow: { flexDirection: "row", alignItems: "center", gap: spacing.xs },
    name: {
      color: t.colors.text,
      fontSize: font.body,
      fontFamily: fonts.bodySemi,
    },
    meta: { fontSize: font.small },
    companionImg: {
      width: 48,
      height: 48,
      borderRadius: radius.md,
      backgroundColor: t.colors.surfaceAlt,
    },
    actionChip: {
      flexShrink: 0,
      paddingHorizontal: spacing.md,
      paddingVertical: spacing.sm,
      borderRadius: radius.pill,
      backgroundColor: t.colors.primary,
    },
    actionLabel: {
      color: t.colors.onPrimary,
      fontSize: font.small,
      fontFamily: fonts.bodySemi,
    },
    mutedChip: {
      flexShrink: 0,
      paddingHorizontal: spacing.md,
      paddingVertical: spacing.sm,
      borderRadius: radius.pill,
      backgroundColor: t.colors.surfaceAlt,
    },
    mutedLabel: {
      color: t.colors.textMuted,
      fontSize: font.small,
      fontFamily: fonts.bodySemi,
    },
    sectionLabel: {
      marginTop: spacing.lg,
      marginBottom: spacing.sm,
      color: t.colors.textMuted,
      fontSize: font.small,
      fontFamily: fonts.bodySemi,
      textTransform: "uppercase",
      letterSpacing: 0.6,
    },
  });
