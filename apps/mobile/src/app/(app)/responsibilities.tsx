import { useRouter } from 'expo-router';
import { useState } from 'react';
import { Pressable, StyleSheet, View } from 'react-native';
import { appAlert } from '@/components/AppAlert';
import { Button } from '@/components/Button';
import { Icon } from '@/components/Icon';
import { KeyboardAwareScrollView } from '@/components/KeyboardAwareScrollView';
import { Screen } from '@/components/Screen';
import { Txt } from '@/components/Text';
import { ValueRow } from '@/components/ValueRow';
import { ApiRequestError, api } from '@/lib/api';
import { useT } from '@/lib/i18n';
import { useAuth } from '@/store/auth';
import { radius, spacing } from '@/theme';
import { useTheme, useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';

// Journey 5, screen 2: the listener responsibilities, accepted at verification in
// addition to the seeker agreement. Persisted per role so it is never asked twice.
const ITEMS = [
  { emoji: '👂', k: 1 },
  { emoji: '🔒', k: 2 },
  { emoji: '⚖️', k: 3 },
  { emoji: '🆘', k: 4 },
  { emoji: '🚫', k: 5 },
];

export default function Responsibilities() {
  const { t } = useT();
  const { colors } = useTheme();
  const styles = useThemedStyles(makeStyles);
  const router = useRouter();
  const refreshAccount = useAuth((s) => s.refreshAccount);
  const [checked, setChecked] = useState(false);
  const [saving, setSaving] = useState(false);

  const onAccept = async () => {
    setSaving(true);
    try {
      await api.acceptAgreement('listener');
      await refreshAccount();
      router.back();
    } catch (e) {
      appAlert(t('common.error'), e instanceof ApiRequestError ? e.message : t('common.tryAgain'));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Screen>
      <KeyboardAwareScrollView
        contentContainerStyle={styles.content}
        footer={
          <Button
            label={t('guide.listenerAccept')}
            onPress={onAccept}
            loading={saving}
            disabled={!checked}
            style={{ margin: spacing.md }}
          />
        }
      >
        <Txt variant="title">{t('resp.title')}</Txt>
        <Txt variant="muted" style={styles.lead}>
          {t('resp.lead')}
        </Txt>
        <View style={styles.items}>
          {ITEMS.map((it) => (
            <ValueRow
              key={it.k}
              icon={it.emoji}
              title={t(`resp.item${it.k}Title`)}
              subtitle={t(`resp.item${it.k}Body`)}
            />
          ))}
        </View>

        <Pressable style={styles.readFull} onPress={() => router.push('/guidelines/listener')}>
          <Txt style={styles.readFullText}>{t('resp.readFull')}</Txt>
          <Icon name="chevron-forward" size={16} />
        </Pressable>

        <Pressable style={styles.checkRow} onPress={() => setChecked((c) => !c)}>
          <Icon
            name={checked ? 'checkbox' : 'square-outline'}
            size={24}
            color={checked ? colors.primary : colors.textMuted}
          />
          <Txt style={styles.checkLabel}>{t('resp.checkbox')}</Txt>
        </Pressable>
      </KeyboardAwareScrollView>
    </Screen>
  );
}

const makeStyles = (t: ThemedTokens) =>
  StyleSheet.create({
    content: { flexGrow: 1, justifyContent: 'center', gap: spacing.md, paddingVertical: spacing.lg },
    lead: { lineHeight: 22 },
    items: { gap: spacing.md, marginVertical: spacing.sm },
    readFull: {
      flexDirection: 'row',
      alignItems: 'center',
      justifyContent: 'space-between',
      paddingVertical: spacing.md,
      paddingHorizontal: spacing.md,
      backgroundColor: t.colors.surface,
      borderRadius: radius.md,
      borderWidth: 1,
      borderColor: t.colors.border,
    },
    readFullText: { color: t.colors.primaryDark, fontWeight: '600' },
    checkRow: { flexDirection: 'row', alignItems: 'center', gap: spacing.sm, paddingVertical: spacing.sm },
    checkLabel: { flex: 1, lineHeight: 20 },
  });
