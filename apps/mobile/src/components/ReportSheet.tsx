import { useState } from 'react';
import { Pressable, StyleSheet, View } from 'react-native';
import { appAlert } from '@/components/AppAlert';
import { api, ApiRequestError } from '@/lib/api';
import { useT } from '@/lib/i18n';
import { font, radius, spacing } from '@/theme';
import { useTheme, useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';
import { Button } from './Button';
import { Chip } from './Chip';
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
    <View style={styles.overlay}>
      <View style={styles.sheet}>
        <Txt variant="heading">{t('report.title')}</Txt>
        <Txt variant="muted" style={styles.lead}>
          {t('report.lead')}
        </Txt>
        <View style={styles.chips}>
          {REASONS.map((r) => (
            <Chip key={r.value} label={t(r.labelKey)} selected={reason === r.value} onPress={() => setReason(r.value)} />
          ))}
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
            {block && <Icon name="checkmark" size={16} color={colors.bg} />}
          </View>
          <Txt>{t('report.alsoBlock')}</Txt>
        </Pressable>
        <View style={styles.actions}>
          <Button label={t('report.submit')} onPress={submit} loading={busy} />
          <Button label={t('common.cancel')} variant="ghost" onPress={onClose} />
        </View>
      </View>
    </View>
  );
}

const makeStyles = (t: ThemedTokens) => StyleSheet.create({
  overlay: {
    position: 'absolute',
    top: 0,
    left: 0,
    right: 0,
    bottom: 0,
    backgroundColor: 'rgba(0,0,0,0.45)',
    justifyContent: 'flex-end',
  },
  sheet: {
    backgroundColor: t.colors.surface,
    borderTopLeftRadius: radius.lg,
    borderTopRightRadius: radius.lg,
    padding: spacing.lg,
    gap: spacing.md,
  },
  lead: { marginTop: -spacing.xs },
  chips: { flexDirection: 'row', flexWrap: 'wrap', gap: spacing.sm },
  blockRow: { flexDirection: 'row', alignItems: 'center', gap: spacing.sm },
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
  checkMark: { color: t.colors.bg, fontSize: font.small },
  actions: { gap: spacing.sm, marginTop: spacing.sm },
});
