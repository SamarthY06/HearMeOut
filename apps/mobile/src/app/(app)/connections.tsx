import { useRouter } from "expo-router";
import { useEffect, useState } from "react";
import { FlatList, Pressable, StyleSheet, View } from "react-native";
import { appAlert } from "@/components/AppAlert";
import { Screen } from "@/components/Screen";
import { ScheduleSheet } from "@/components/ScheduleSheet";
import { Txt } from "@/components/Text";
import { api } from "@/lib/api";
import type { Connection } from "@/lib/types";
import { colors, radius, spacing } from "@/theme";

export default function ConnectionsScreen() {
  const router = useRouter();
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
        `${c.listener_alias} isn't available`,
        "They may be offline right now.",
      );
    }
  };

  return (
    <Screen>
      <View style={styles.header}>
        <Txt variant="heading">Your people</Txt>
        <Txt variant="muted">Listeners you&apos;ve talked with before.</Txt>
      </View>

      {loading ? (
        <Txt variant="muted">Loading...</Txt>
      ) : items.length === 0 ? (
        <Txt variant="muted">
          No connections yet. They&apos;ll appear here after your first talk.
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
                    {item.session_count === 1 ? "talk" : "talks"}
                  </Txt>
                </View>
                <Txt variant="muted">Reconnect</Txt>
              </Pressable>
              <Pressable
                style={styles.laterBtn}
                onPress={() => setScheduleWith(item)}
              >
                <Txt style={styles.laterLabel}>Talk later</Txt>
              </Pressable>
            </View>
          )}
        />
      )}

      {scheduleWith && (
        <ScheduleSheet
          listenerId={scheduleWith.listener_id}
          listenerAlias={scheduleWith.listener_alias}
          onClose={() => setScheduleWith(null)}
        />
      )}
    </Screen>
  );
}

const styles = StyleSheet.create({
  header: { paddingVertical: spacing.lg, gap: spacing.xs },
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
