import { useState } from 'react';
import { Pressable, StyleSheet, View } from 'react-native';
import { appAlert } from '@/components/AppAlert';
import { api, ApiRequestError } from '@/lib/api';
import { useT } from '@/lib/i18n';
import { fonts, radius, spacing } from '@/theme';
import { useTheme, useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';
import { Button } from './Button';
import { Sheet } from './Sheet';
import { Txt } from './Text';
import { Icon } from './Icon';
import { TextField } from './TextField';

// Report reasons mirror the server's accepted values (internal/reports). The
// value sent to the backend stays fixed; only the visible label is localized.
const REASONS: { value: string; labelKey: string }[] = [
  { value: 'harassment', labelKey: 'report.reasonHarassment' },
  { value: 'inappropriate', labelKey: 'report.reasonInappropriate' },
  { value: 'uncomfortable', labelKey: 'report.reasonUncomfortable' },
  { value: 'spam', labelKey: 'report.reasonSpam' },
  { value: 'money_or_contact', labelKey: 'report.reasonMoney' },
  { value: 'safety', labelKey: 'report.reasonSafety' },
  { value: 'other', labelKey: 'report.reasonOther' },
];

// ReportSheet lets a participant report the other person in a session, with an
// optional block. Shown from the in-session header (⋮) and post-session.
export function ReportSheet({ sessionId, onClose }: { sessionId: string; onClose: () => void }) {
  const { t } = useT();
  const styles = useThemedStyles(makeStyles);
  const { colors } = useTheme();
  const [reason, setReason] = useState<string | null>(null);
  const [details, setDetails] = useState('');
  const [block, setBlock] = useState(true);
  const [busy, setBusy] = useState(false);

  const submit = async () => {
    if (!reason) {
      appAlert(t('report.pickReason'), t('report.pickReasonBody'));
      return;
    }
    setBusy(true);
    try {
      const res = await api.report({ session_id: sessionId, reason, details: details.trim() || undefined, block });
      appAlert(t('report.thanksTitle'), res.message ?? t('report.thanksBody'));
      onClose();
    } catch (e) {
      appAlert(t('report.couldNotReport'), e instanceof ApiRequestError ? e.message : t('auth.tryAgain'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <Sheet visible onClose={onClose}>
      <Txt variant="heading">{t('report.title')}</Txt>
      <Txt variant="muted" style={styles.lead}>
        {t('report.lead')}
      </Txt>

      <View style={styles.reasons}>
        {REASONS.map((r) => {
          const on = reason === r.value;
          return (
            <Pressable
              key={r.value}
              style={[styles.reason, on && styles.reasonOn]}
              onPress={() => setReason(r.value)}
            >
              {on && <Icon name="checkmark-circle" size={16} color={colors.primary} />}
              <Txt style={[styles.reasonLabel, on && styles.reasonLabelOn]}>{t(r.labelKey)}</Txt>
            </Pressable>
          );
        })}
      </View>

      <TextField
        label=""
        value={details}
        onChangeText={setDetails}
        placeholder={t('report.detailsPlaceholder')}
        maxLength={1000}
        multiline
      />

      <Pressable style={styles.blockRow} onPress={() => setBlock((b) => !b)}>
        <View style={[styles.check, block && styles.checkOn]}>
          {block && <Icon name="checkmark" size={16} color={colors.onPrimary} />}
        </View>
        <Txt style={styles.blockLabel}>{t('report.alsoBlock')}</Txt>
      </Pressable>

      <View style={styles.actions}>
        <Button label={t('report.submit')} onPress={submit} loading={busy} />
        <Button label={t('common.cancel')} variant="ghost" onPress={onClose} />
      </View>
    </Sheet>
  );
}

const makeStyles = (t: ThemedTokens) =>
  StyleSheet.create({
    lead: { marginTop: -spacing.xs },
    reasons: { flexDirection: 'row', flexWrap: 'wrap', gap: spacing.sm },
    reason: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: spacing.xs,
      paddingVertical: spacing.sm,
      paddingHorizontal: spacing.md,
      borderRadius: radius.pill,
      borderWidth: 1,
      borderColor: t.colors.border,
      backgroundColor: t.colors.surfaceAlt,
    },
    reasonOn: { backgroundColor: t.colors.primarySoft, borderColor: t.colors.primary },
    reasonLabel: { color: t.colors.textMuted, fontFamily: fonts.bodySemi, fontSize: 13 },
    reasonLabelOn: { color: t.colors.primaryDark },
    blockRow: { flexDirection: 'row', alignItems: 'center', gap: spacing.sm },
    blockLabel: { flex: 1, color: t.colors.text },
    check: {
      width: 24,
      height: 24,
      borderRadius: radius.sm,
      borderWidth: 1,
      borderColor: t.colors.border,
      alignItems: 'center',
      justifyContent: 'center',
    },
    checkOn: { backgroundColor: t.colors.primary, borderColor: t.colors.primary },
    actions: { gap: spacing.sm, marginTop: spacing.sm },
  });
