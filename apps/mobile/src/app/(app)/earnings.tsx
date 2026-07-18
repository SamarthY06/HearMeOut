import { useRouter } from 'expo-router';
import { useCallback, useEffect, useState } from 'react';
import { StyleSheet, View } from 'react-native';
import { appAlert } from '@/components/AppAlert';
import { Button } from '@/components/Button';
import { KeyboardAwareScrollView } from '@/components/KeyboardAwareScrollView';
import { Screen } from '@/components/Screen';
import { SegmentedControl } from '@/components/SegmentedControl';
import { TextField } from '@/components/TextField';
import { Txt } from '@/components/Text';
import { api, ApiRequestError } from '@/lib/api';
import { useT } from '@/lib/i18n';
import { radius, spacing, typography } from '@/theme';
import { useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';

type Earnings = {
  balance_paise: number;
  lifetime_earned_paise: number;
  total_sessions: number;
  ghost_count: number;
  rating: number;
};

const rupees = (p: number) => `₹${(p / 100).toFixed(0)}`;

export default function EarningsScreen() {
  const router = useRouter();
  const { t } = useT();
  const styles = useThemedStyles(makeStyles);
  const [e, setE] = useState<Earnings | null>(null);

  const load = useCallback(async () => {
    try {
      setE(await api.earnings());
    } catch {
      /* surfaced as, */
    }
  }, []);
  useEffect(() => {
    void load();
  }, [load]);

  return (
    <Screen gradient>
      <View style={styles.header}>
        <Txt variant="heading">{t('earn.title')}</Txt>
        <Button label={t('common.back')} variant="ghost" onPress={() => router.back()} />
      </View>

      <KeyboardAwareScrollView contentContainerStyle={styles.content}>
        <View style={styles.card}>
          <Txt variant="muted">{t('earn.lifetime')}</Txt>
          <Txt style={styles.big}>{e ? rupees(e.lifetime_earned_paise) : '…'}</Txt>
          <Txt variant="muted" style={styles.note}>
            {t('earn.available', { amount: e ? rupees(e.balance_paise) : '…' })}
          </Txt>
        </View>

        <View style={styles.statsRow}>
          <Stat label={t('earn.sessions')} value={e ? String(e.total_sessions) : '–'} />
          <Stat label={t('earn.rating')} value={e && e.rating > 0 ? e.rating.toFixed(1) : '–'} />
          <Stat label={t('earn.missed')} value={e ? String(e.ghost_count) : '–'} />
        </View>

        <PayoutDetails balancePaise={e?.balance_paise ?? 0} onChanged={load} />

        <Txt variant="muted" style={styles.devNote}>
          {`${t('price.earnFromCalls')} ${t('price.chatUnpaid')}`}
        </Txt>
      </KeyboardAwareScrollView>
    </Screen>
  );
}

// PayoutDetails: the listener's UPI, how often they're paid (weekly batch vs
// instant), and the on-demand "Withdraw now". Money is already in their wallet
// after each completed call; this is how it reaches their bank.
function PayoutDetails({ balancePaise, onChanged }: { balancePaise: number; onChanged: () => void }) {
  const { t } = useT();
  const styles = useThemedStyles(makeStyles);
  const [upi, setUpi] = useState('');
  const [saved, setSaved] = useState<string | null>(null);
  const [cadence, setCadence] = useState<'weekly' | 'instant'>('weekly');
  const [editing, setEditing] = useState(false);
  const [busy, setBusy] = useState(false);

  const load = useCallback(async () => {
    try {
      const p = await api.getPayout();
      setSaved(p.set && p.upi_id ? p.upi_id : null);
      if (p.cadence === 'instant' || p.cadence === 'weekly') setCadence(p.cadence);
    } catch {
      /* ignore */
    }
  }, []);
  useEffect(() => {
    void load();
  }, [load]);

  const save = async () => {
    setBusy(true);
    try {
      await api.setPayoutUPI(upi.trim());
      setEditing(false);
      setUpi('');
      await load();
    } catch (e) {
      appAlert(t('earn.couldNotSave'), e instanceof ApiRequestError ? e.message : t('earn.invalidUpi'));
    } finally {
      setBusy(false);
    }
  };

  const changeCadence = async (c: 'weekly' | 'instant') => {
    setCadence(c);
    try {
      await api.setPayoutCadence(c);
    } catch {
      /* best-effort */
    }
  };

  // Confirm the amount before moving real money, then withdraw. On success show
  // the settled amount + status and refresh the wallet balance shown above; on
  // failure surface a clear reason (never a raw error).
  const doWithdraw = async () => {
    setBusy(true);
    try {
      const r = await api.withdraw();
      appAlert(
        t('earn.withdrawStarted'),
        t('earn.withdrawOnWay', { amount: rupees(r.withdrawn_paise), status: r.status }),
      );
      onChanged();
    } catch (e) {
      appAlert(t('earn.couldNotWithdraw'), e instanceof ApiRequestError ? e.message : t('common.retry'));
    } finally {
      setBusy(false);
    }
  };

  const withdrawNow = () => {
    appAlert(
      t('earn.withdrawConfirmTitle'),
      t('earn.withdrawConfirmBody', { amount: rupees(balancePaise), upi: saved ?? '' }),
      [
        { text: t('common.cancel'), style: 'cancel' },
        { text: t('earn.withdrawConfirmCta', { amount: rupees(balancePaise) }), onPress: () => void doWithdraw() },
      ],
    );
  };

  return (
    <View style={styles.payout}>
      <Txt variant="heading" style={styles.payoutTitle}>
        {t('earn.whereePaid')}
      </Txt>
      {saved && !editing ? (
        <>
          <Txt variant="muted">{t('earn.upiId')}</Txt>
          <Txt style={styles.upiVal}>{saved}</Txt>
          <Button label={t('earn.changeUpi')} variant="ghost" onPress={() => setEditing(true)} />

          <Txt variant="muted" style={styles.cadenceLabel}>
            {t('earn.howOften')}
          </Txt>
          <SegmentedControl<'weekly' | 'instant'>
            segments={[
              { value: 'weekly', label: t('earn.weekly') },
              { value: 'instant', label: t('earn.instant') },
            ]}
            value={cadence}
            onChange={changeCadence}
          />
          <Txt variant="muted" style={styles.disclaimer}>
            {cadence === 'weekly'
              ? t('earn.weeklyDisclaimer')
              : t('earn.instantDisclaimer')}
          </Txt>
        </>
      ) : (
        <>
          <TextField
            label={t('earn.yourUpi')}
            value={upi}
            onChangeText={setUpi}
            placeholder={t('earn.upiPlaceholder')}
            autoCapitalize="none"
          />
          <Button label={t('earn.saveUpi')} onPress={save} loading={busy} disabled={upi.trim().length < 3} />
        </>
      )}

      {/* Cash-out is ALWAYS visible so listeners can see the path to their money.
          It stays disabled (with the reason) until a UPI id is saved and the
          balance clears the minimum, rather than hiding until UPI is set. */}
      <Txt variant="muted" style={styles.withdrawAmount}>
        {t('earn.available', { amount: rupees(balancePaise) })}
      </Txt>
      <Button
        label={t('earn.withdrawNow')}
        onPress={withdrawNow}
        loading={busy}
        disabled={!saved || balancePaise < 10000}
        style={styles.withdraw}
      />
      {!saved ? (
        <Txt variant="muted" style={styles.minNote}>
          {t('earn.needUpiNote')}
        </Txt>
      ) : balancePaise < 10000 ? (
        <Txt variant="muted" style={styles.minNote}>
          {t('earn.minNote')}
        </Txt>
      ) : null}
    </View>
  );
}

function Stat({ label, value }: { label: string; value: string }) {
  const styles = useThemedStyles(makeStyles);
  return (
    <View style={styles.stat}>
      <Txt style={styles.statValue}>{value}</Txt>
      <Txt variant="muted">{label}</Txt>
    </View>
  );
}

const makeStyles = (t: ThemedTokens) => StyleSheet.create({
  content: { paddingBottom: spacing.xl },
  header: {
    flexDirection: 'row',
    justifyContent: 'space-between',
    alignItems: 'center',
    paddingVertical: spacing.md,
  },
  card: {
    backgroundColor: t.colors.surface,
    borderRadius: radius.xl,
    padding: spacing.xl,
    borderWidth: 1,
    borderColor: t.colors.borderSoft,
    marginTop: spacing.md,
    ...t.elevation.md,
  },
  big: { ...typography.display, color: t.colors.primary, marginTop: spacing.xs },
  note: { marginTop: spacing.sm },
  statsRow: { flexDirection: 'row', gap: spacing.sm, marginTop: spacing.lg, marginBottom: spacing.xl },
  stat: {
    flex: 1,
    alignItems: 'center',
    backgroundColor: t.colors.surface,
    borderRadius: radius.lg,
    paddingVertical: spacing.lg,
    borderWidth: 1,
    borderColor: t.colors.borderSoft,
  },
  statValue: { ...typography.title, color: t.colors.text },
  payout: {
    backgroundColor: t.colors.surface,
    borderRadius: radius.lg,
    padding: spacing.lg,
    borderWidth: 1,
    borderColor: t.colors.borderSoft,
    gap: spacing.sm,
    marginBottom: spacing.lg,
  },
  payoutTitle: { marginBottom: spacing.xs },
  upiVal: { ...typography.heading, color: t.colors.primary },
  withdrawAmount: { marginTop: spacing.sm, fontWeight: '600' },
  withdraw: { marginTop: spacing.xs },
  cadenceLabel: { marginTop: spacing.md, fontWeight: '600' },
  disclaimer: { lineHeight: 18, marginTop: spacing.xs },
  minNote: { lineHeight: 18, marginTop: spacing.xs },
  devNote: { textAlign: 'center', marginTop: spacing.lg, lineHeight: 20 },
});
