import { useMemo, useState } from 'react';
import { Pressable, StyleSheet, View } from 'react-native';
import { appAlert } from '@/components/AppAlert';
import { api, ApiRequestError } from '@/lib/api';
import { useT } from '@/lib/i18n';
import type { SessionMode } from '@/lib/types';
import { font, radius, spacing } from '@/theme';
import { useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';
import { Button } from './Button';
import { Chip } from './Chip';
import { Txt } from './Text';

// Preset time options (relative). Avoids a native date-picker dependency while
// covering the common "talk later today / tomorrow" cases.
function presets(now: Date): { label: string; at: Date }[] {
  const mk = (mins: number) => new Date(now.getTime() + mins * 60_000);
  const atClock = (dayOffset: number, hour: number) => {
    const d = new Date(now);
    d.setDate(d.getDate() + dayOffset);
    d.setHours(hour, 0, 0, 0);
    return d;
  };
  const out = [
    { label: 'In 1 hour', at: mk(60) },
    { label: 'In 3 hours', at: mk(180) },
  ];
  // Tonight 8pm if it's still in the future, else drop it.
  const tonight = atClock(0, 20);
  if (tonight.getTime() > now.getTime() + 30 * 60_000) out.push({ label: 'Tonight, 8pm', at: tonight });
  out.push({ label: 'Tomorrow, 10am', at: atClock(1, 10) });
  out.push({ label: 'Tomorrow, 7pm', at: atClock(1, 19) });
  return out;
}

// ScheduleSheet lets a seeker propose a future time to talk with a listener
// they've connected with before (the "talk later" fallback).
export function ScheduleSheet({
  listenerId,
  listenerAlias,
  onClose,
}: {
  listenerId: string;
  listenerAlias: string;
  onClose: () => void;
}) {
  const { t } = useT();
  const styles = useThemedStyles(makeStyles);
  const opts = useMemo(() => presets(new Date()), []);
  const [pick, setPick] = useState<number | null>(null);
  const [mode, setMode] = useState<SessionMode>('chat');
  const [busy, setBusy] = useState(false);

  const submit = async () => {
    if (pick === null) {
      appAlert(t('schedule.pickTime'), t('schedule.pickTimeBody'));
      return;
    }
    setBusy(true);
    try {
      await api.proposeSchedule({
        with_account_id: listenerId,
        as_role: 'seeker',
        scheduled_at: opts[pick].at.toISOString(),
        mode,
      });
      appAlert(t('schedule.proposed'), t('schedule.proposedBody', { name: listenerAlias }));
      onClose();
    } catch (e) {
      appAlert(t('schedule.couldNotPropose'), e instanceof ApiRequestError ? e.message : t('auth.tryAgain'));
    } finally {
      setBusy(false);
    }
  };

  return (
    <View style={styles.overlay}>
      <View style={styles.sheet}>
        <Txt variant="heading">{t('schedule.title', { name: listenerAlias })}</Txt>
        <Txt variant="muted" style={styles.lead}>
          {t('schedule.lead')}
        </Txt>

        <Txt variant="muted" style={styles.section}>{t('schedule.when')}</Txt>
        <View style={styles.chips}>
          {opts.map((o, i) => (
            <Chip key={o.label} label={o.label} selected={pick === i} onPress={() => setPick(i)} />
          ))}
        </View>

        <Txt variant="muted" style={styles.section}>{t('schedule.how')}</Txt>
        <View style={styles.chips}>
          <Chip label={t('schedule.chat')} selected={mode === 'chat'} onPress={() => setMode('chat')} />
          <Chip label={t('schedule.call')} selected={mode === 'call'} onPress={() => setMode('call')} />
        </View>

        <View style={styles.actions}>
          <Button label={t('schedule.propose')} onPress={submit} loading={busy} />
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
    gap: spacing.sm,
  },
  lead: { marginBottom: spacing.sm },
  section: { marginTop: spacing.sm, fontSize: font.small },
  chips: { flexDirection: 'row', flexWrap: 'wrap', gap: spacing.sm },
  actions: { gap: spacing.sm, marginTop: spacing.md },
});
