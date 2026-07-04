import { useState } from 'react';
import { Pressable, StyleSheet, View } from 'react-native';
import { appAlert } from '@/components/AppAlert';
import { api, ApiRequestError } from '@/lib/api';
import { colors, font, radius, spacing } from '@/theme';
import { Button } from './Button';
import { Chip } from './Chip';
import { Txt } from './Text';
import { Icon } from './Icon';
import { TextField } from './TextField';

// Report reasons mirror the server's accepted values (internal/reports).
const REASONS: { value: string; label: string }[] = [
  { value: 'harassment', label: 'Harassment' },
  { value: 'inappropriate', label: 'Inappropriate / sexual' },
  { value: 'uncomfortable', label: 'Made me uncomfortable' },
  { value: 'spam', label: 'Spam / ads' },
  { value: 'money_or_contact', label: 'Asked for money / contact' },
  { value: 'safety', label: 'Safety concern' },
  { value: 'other', label: 'Other' },
];

// ReportSheet lets a participant report the other person in a session, with an
// optional block. Shown from the in-session header (⋮) and post-session.
export function ReportSheet({ sessionId, onClose }: { sessionId: string; onClose: () => void }) {
  const [reason, setReason] = useState<string | null>(null);
  const [details, setDetails] = useState('');
  const [block, setBlock] = useState(true);
  const [busy, setBusy] = useState(false);

  const submit = async () => {
    if (!reason) {
      appAlert('Pick a reason', 'Let us know what happened.');
      return;
    }
    setBusy(true);
    try {
      const res = await api.report({ session_id: sessionId, reason, details: details.trim() || undefined, block });
      appAlert('Thank you', res.message ?? 'Our team will review this.');
      onClose();
    } catch (e) {
      appAlert('Could not report', e instanceof ApiRequestError ? e.message : 'Please try again.');
    } finally {
      setBusy(false);
    }
  };

  return (
    <View style={styles.overlay}>
      <View style={styles.sheet}>
        <Txt variant="heading">Report this person</Txt>
        <Txt variant="muted" style={styles.lead}>
          You&apos;re anonymous. This won&apos;t be shown to them.
        </Txt>
        <View style={styles.chips}>
          {REASONS.map((r) => (
            <Chip key={r.value} label={r.label} selected={reason === r.value} onPress={() => setReason(r.value)} />
          ))}
        </View>
        <TextField
          label=""
          value={details}
          onChangeText={setDetails}
          placeholder="Anything else we should know? (optional)"
          maxLength={1000}
          multiline
        />
        <Pressable style={styles.blockRow} onPress={() => setBlock((b) => !b)}>
          <View style={[styles.check, block && styles.checkOn]}>
            {block && <Icon name="checkmark" size={16} color={colors.bg} />}
          </View>
          <Txt>Also block them (you won&apos;t be matched again)</Txt>
        </Pressable>
        <View style={styles.actions}>
          <Button label="Submit report" onPress={submit} loading={busy} />
          <Button label="Cancel" variant="ghost" onPress={onClose} />
        </View>
      </View>
    </View>
  );
}

const styles = StyleSheet.create({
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
    backgroundColor: colors.surface,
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
    borderColor: colors.border,
    alignItems: 'center',
    justifyContent: 'center',
  },
  checkOn: { backgroundColor: colors.primary, borderColor: colors.primary },
  checkMark: { color: colors.bg, fontSize: font.small },
  actions: { gap: spacing.sm, marginTop: spacing.sm },
});
