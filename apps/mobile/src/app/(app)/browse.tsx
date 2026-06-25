import { useRouter } from 'expo-router';
import { useCallback, useEffect, useState } from 'react';
import { FlatList, Pressable, ScrollView, StyleSheet, View } from 'react-native';
import { Avatar } from '@/components/Avatar';
import { Rating, VerifiedBadge } from '@/components/Badges';
import { Card } from '@/components/Card';
import { Chip } from '@/components/Chip';
import { Screen } from '@/components/Screen';
import { Txt } from '@/components/Text';
import { api, type ListenerFilters } from '@/lib/api';
import { GENDERS, genderLabel, LANGUAGES, TOPICS } from '@/lib/options';
import type { Gender, ListenerCard } from '@/lib/types';
import { colors, radius, spacing } from '@/theme';

export default function BrowseScreen() {
  const router = useRouter();
  const [gender, setGender] = useState<Gender | null>(null);
  const [language, setLanguage] = useState<string | null>(null);
  const [topic, setTopic] = useState<string | null>(null);
  const [listeners, setListeners] = useState<ListenerCard[]>([]);
  const [loading, setLoading] = useState(true);

  const load = useCallback(async () => {
    setLoading(true);
    try {
      const filters: ListenerFilters = {};
      if (gender) filters.gender = gender;
      if (language) filters.language = language;
      if (topic) filters.topic = topic;
      const res = await api.listListeners(filters);
      setListeners(res.listeners);
    } catch {
      setListeners([]);
    } finally {
      setLoading(false);
    }
  }, [gender, language, topic]);

  useEffect(() => {
    void load();
  }, [load]);

  return (
    <Screen>
      <View style={styles.header}>
        <Txt variant="heading">Browse listeners</Txt>
        <Pressable onPress={() => router.back()}>
          <Txt variant="muted">Close</Txt>
        </Pressable>
      </View>

      <View style={styles.filters}>
        <FilterRow
          label="Gender"
          options={[{ value: '', label: 'Any' }, ...GENDERS.map((g) => ({ value: g.value, label: g.label }))]}
          selected={gender ?? ''}
          onSelect={(v) => setGender((v as Gender) || null)}
        />
        <FilterRow
          label="Language"
          options={[{ value: '', label: 'Any' }, ...LANGUAGES.map((l) => ({ value: l, label: l }))]}
          selected={language ?? ''}
          onSelect={(v) => setLanguage(v || null)}
        />
        <FilterRow
          label="Topic"
          options={[{ value: '', label: 'Any' }, ...TOPICS.map((t) => ({ value: t, label: t }))]}
          selected={topic ?? ''}
          onSelect={(v) => setTopic(v || null)}
        />
      </View>

      <FlatList
        data={listeners}
        keyExtractor={(item) => item.id}
        contentContainerStyle={styles.list}
        showsVerticalScrollIndicator={false}
        ListEmptyComponent={
          <Txt variant="muted" style={styles.empty}>
            {loading ? 'Finding listeners...' : 'No one matches these filters right now. Try widening them.'}
          </Txt>
        }
        renderItem={({ item }) => (
          <Card onPress={() => router.push({ pathname: '/(app)/profile/[id]', params: { id: item.id } })}>
            <View style={styles.cardTop}>
              <Avatar name={item.alias} />
              <View style={styles.cardInfo}>
                <Txt variant="body" style={styles.name}>
                  {item.alias}
                </Txt>
                <Txt variant="muted">
                  {genderLabel(item.gender)} - {item.languages.join(', ') || 'Any language'}
                </Txt>
              </View>
              {item.available ? <View style={styles.dot} /> : null}
            </View>
            <View style={styles.metaRow}>
              {item.verified ? <VerifiedBadge /> : null}
              <Rating rating={item.rating} sessions={item.total_sessions} />
            </View>
            {item.about || item.bio ? (
              <Txt variant="muted" numberOfLines={2}>
                {item.about || item.bio}
              </Txt>
            ) : null}
            {item.topics.length > 0 ? (
              <View style={styles.topicRow}>
                {item.topics.slice(0, 4).map((t) => (
                  <View key={t} style={styles.topicPill}>
                    <Txt variant="muted" style={styles.topicText}>
                      {t}
                    </Txt>
                  </View>
                ))}
              </View>
            ) : null}
          </Card>
        )}
      />
    </Screen>
  );
}

function FilterRow({
  label,
  options,
  selected,
  onSelect,
}: {
  label: string;
  options: { value: string; label: string }[];
  selected: string;
  onSelect: (value: string) => void;
}) {
  return (
    <View style={styles.filterRow}>
      <Txt variant="muted" style={styles.filterLabel}>
        {label}
      </Txt>
      <ScrollView horizontal showsHorizontalScrollIndicator={false} contentContainerStyle={styles.filterChips}>
        {options.map((o) => (
          <Chip
            key={o.value || 'any'}
            label={o.label}
            selected={selected === o.value}
            onPress={() => onSelect(o.value)}
          />
        ))}
      </ScrollView>
    </View>
  );
}

const styles = StyleSheet.create({
  header: {
    flexDirection: 'row',
    justifyContent: 'space-between',
    alignItems: 'center',
    paddingVertical: spacing.md,
  },
  filters: { gap: spacing.sm, paddingBottom: spacing.sm },
  filterRow: { gap: spacing.xs },
  filterLabel: { fontSize: 13 },
  filterChips: { gap: spacing.sm, paddingRight: spacing.md },
  list: { gap: spacing.md, paddingVertical: spacing.md },
  empty: { textAlign: 'center', marginTop: spacing.xl, lineHeight: 22 },
  cardTop: { flexDirection: 'row', alignItems: 'center', gap: spacing.md },
  cardInfo: { flex: 1, gap: 2 },
  name: { fontWeight: '700' },
  metaRow: { flexDirection: 'row', alignItems: 'center', gap: spacing.sm, flexWrap: 'wrap' },
  dot: { width: 10, height: 10, borderRadius: radius.pill, backgroundColor: colors.success },
  topicRow: { flexDirection: 'row', flexWrap: 'wrap', gap: spacing.xs },
  topicPill: {
    backgroundColor: colors.surfaceAlt,
    borderRadius: radius.pill,
    paddingHorizontal: spacing.sm,
    paddingVertical: 2,
  },
  topicText: { fontSize: 12 },
});
