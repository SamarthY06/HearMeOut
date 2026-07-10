import { useRouter } from "expo-router";
import { useEffect, useState } from "react";
import { FlatList, Pressable, StyleSheet, View } from "react-native";
import { appAlert } from "@/components/AppAlert";
import { BottomTabs } from "@/components/BottomTabs";
import { Screen } from "@/components/Screen";
import { ScheduleSheet } from "@/components/ScheduleSheet";
import { Txt } from "@/components/Text";
import { api } from "@/lib/api";
import { useT } from "@/lib/i18n";
import type { Connection } from "@/lib/types";
import { colors, radius, spacing } from "@/theme";

export default function ConnectionsScreen() {
  const router = useRouter();
  const { t } = useT();
  const [items, setItems] = useState<Connection[]>([]);
  const [loading, setLoading] = useState(true);
  const [scheduleWith, setScheduleWith] = useState<Connection | null>(null);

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
    <Screen>
      <View style={styles.header}>
        <Txt variant="heading">{t("conn.title")}</Txt>
        <Txt variant="muted">{t("conn.lead")}</Txt>
      </View>

      <View style={styles.list}>
        {loading ? (
          <Txt variant="muted">{t("common.loading")}</Txt>
        ) : items.length === 0 ? (
          <Txt variant="muted">
            {t("conn.none")}
          </Txt>
        ) : (
          <FlatList
            data={items}
            keyExtractor={(i) => i.listener_id}
            contentContainerStyle={{ gap: spacing.sm }}
            renderItem={({ item }) => (
            <View style={styles.card}>
              <Pressable
                style={styles.cardMain}
                onPress={() => reconnect(item)}
              >
                <View>
                  <Txt variant="body" style={styles.alias}>
                    {item.listener_alias}
                  </Txt>
                  <Txt variant="muted">
                    {item.session_count}{" "}
                    {item.session_count === 1 ? t("conn.talk") : t("conn.talks")}
                  </Txt>
                </View>
                <Txt variant="muted">{t("conn.reconnect")}</Txt>
              </Pressable>
              <Pressable
                style={styles.laterBtn}
                onPress={() => setScheduleWith(item)}
              >
                <Txt style={styles.laterLabel}>{t("conn.talkLater")}</Txt>
              </Pressable>
            </View>
            )}
          />
        )}
      </View>

      {scheduleWith && (
        <ScheduleSheet
          listenerId={scheduleWith.listener_id}
          listenerAlias={scheduleWith.listener_alias}
          onClose={() => setScheduleWith(null)}
        />
      )}
      <BottomTabs active="people" />
    </Screen>
  );
}

const styles = StyleSheet.create({
  header: { paddingVertical: spacing.lg, gap: spacing.xs },
  list: { flex: 1 },
  card: {
    flexDirection: "row",
    alignItems: "center",
    borderRadius: radius.md,
    backgroundColor: colors.surface,
    borderWidth: 1,
    borderColor: colors.border,
    overflow: "hidden",
  },
  cardMain: {
    flex: 1,
    flexDirection: "row",
    justifyContent: "space-between",
    alignItems: "center",
    padding: spacing.md,
  },
  laterBtn: {
    paddingHorizontal: spacing.md,
    paddingVertical: spacing.md,
    borderLeftWidth: 1,
    borderLeftColor: colors.border,
  },
  laterLabel: { color: colors.primary, fontWeight: "700" },
  alias: { fontWeight: "700" },
});
