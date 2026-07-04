import { useRouter } from 'expo-router';
import { useCallback, useEffect, useState } from 'react';
import { StyleSheet, View } from 'react-native';
import { appAlert } from '@/components/AppAlert';
import { Button } from '@/components/Button';
import { Screen } from '@/components/Screen';
import { SegmentedControl } from '@/components/SegmentedControl';
import { TextField } from '@/components/TextField';
import { Txt } from '@/components/Text';
import { api, ApiRequestError } from '@/lib/api';
import { colors, elevation, radius, spacing, typography } from '@/theme';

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
  const [e, setE] = useState<Earnings | null>(null);

  const load = useCallback(async () => {
    try {
      setE(await api.earnings());
    } catch {
      /* surfaced as — */
    }
  }, []);
  useEffect(() => {
    void load();
  }, [load]);

  return (
    <Screen gradient>
      <View style={styles.header}>
        <Txt variant="heading">Earnings</Txt>
        <Button label="Back" variant="ghost" onPress={() => router.back()} />
      </View>

      <View style={styles.card}>
        <Txt variant="muted">Lifetime earned</Txt>
        <Txt style={styles.big}>{e ? rupees(e.lifetime_earned_paise) : '…'}</Txt>
        <Txt variant="muted" style={styles.note}>
          Available to withdraw: {e ? rupees(e.balance_paise) : '…'}
        </Txt>
      </View>

      <View style={styles.statsRow}>
        <Stat label="Sessions" value={e ? String(e.total_sessions) : '–'} />
        <Stat label="Rating" value={e && e.rating > 0 ? e.rating.toFixed(1) : '–'} />
        <Stat label="Missed" value={e ? String(e.ghost_count) : '–'} />
      </View>

      <PayoutDetails balancePaise={e?.balance_paise ?? 0} onChanged={load} />

      <Txt variant="muted" style={styles.devNote}>
        Each ₹50 a seeker pays lands in your wallet when the call ends. Choose how it reaches your
        bank below.
      </Txt>
    </Screen>
  );
}

// PayoutDetails: the listener's UPI, how often they're paid (weekly batch vs
// instant), and the on-demand "Withdraw now". Money is already in their wallet
// after each completed call; this is how it reaches their bank.
function PayoutDetails({ balancePaise, onChanged }: { balancePaise: number; onChanged: () => void }) {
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
      appAlert('Could not save', e instanceof ApiRequestError ? e.message : 'Enter a valid UPI like name@bank');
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

  const withdrawNow = async () => {
    setBusy(true);
    try {
      const r = await api.withdraw();
      appAlert('Withdrawal started', `₹${(r.withdrawn_paise / 100).toFixed(0)} is on its way to your UPI.`);
      onChanged();
    } catch (e) {
      appAlert('Could not withdraw', e instanceof ApiRequestError ? e.message : 'Try again');
    } finally {
      setBusy(false);
    }
  };

  return (
    <View style={styles.payout}>
      <Txt variant="heading" style={styles.payoutTitle}>
        Where you get paid
      </Txt>
      {saved && !editing ? (
        <>
          <Txt variant="muted">UPI ID</Txt>
          <Txt style={styles.upiVal}>{saved}</Txt>
          <Button label="Change UPI" variant="ghost" onPress={() => setEditing(true)} />

          <Txt variant="muted" style={styles.cadenceLabel}>
            How often?
          </Txt>
          <SegmentedControl<'weekly' | 'instant'>
            segments={[
              { value: 'weekly', label: 'Weekly (free)' },
              { value: 'instant', label: 'Instant' },
            ]}
            value={cadence}
            onChange={changeCadence}
          />
          <Txt variant="muted" style={styles.disclaimer}>
            {cadence === 'weekly'
              ? 'Weekly payouts are free — we batch everyone together once a week, so there’s no transfer fee.'
              : 'Instant transfers reach you right away but may carry a small payout fee. Weekly is free.'}
          </Txt>

          <Button
            label="Withdraw now"
            onPress={withdrawNow}
            loading={busy}
            disabled={balancePaise < 10000}
            style={styles.withdraw}
          />
          {balancePaise < 10000 ? (
            <Txt variant="muted" style={styles.minNote}>
              You can withdraw once you’ve earned ₹100. Or leave it on weekly — it pays out automatically.
            </Txt>
          ) : null}
        </>
      ) : (
        <>
          <TextField
            label="Your UPI ID"
            value={upi}
            onChangeText={setUpi}
            placeholder="name@bank"
            autoCapitalize="none"
          />
          <Button label="Save UPI" onPress={save} loading={busy} disabled={upi.trim().length < 3} />
        </>
      )}
    </View>
  );
}

function Stat({ label, value }: { label: string; value: string }) {
  return (
    <View style={styles.stat}>
      <Txt style={styles.statValue}>{value}</Txt>
      <Txt variant="muted">{label}</Txt>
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
  card: {
    backgroundColor: colors.surface,
    borderRadius: radius.xl,
    padding: spacing.xl,
    borderWidth: 1,
    borderColor: colors.borderSoft,
    marginTop: spacing.md,
    ...elevation.md,
  },
  big: { ...typography.display, color: colors.primary, marginTop: spacing.xs },
  note: { marginTop: spacing.sm },
  statsRow: { flexDirection: 'row', gap: spacing.sm, marginTop: spacing.lg, marginBottom: spacing.xl },
  stat: {
    flex: 1,
    alignItems: 'center',
    backgroundColor: colors.surface,
    borderRadius: radius.lg,
    paddingVertical: spacing.lg,
    borderWidth: 1,
    borderColor: colors.borderSoft,
  },
  statValue: { ...typography.title, color: colors.text },
  payout: {
    backgroundColor: colors.surface,
    borderRadius: radius.lg,
    padding: spacing.lg,
    borderWidth: 1,
    borderColor: colors.borderSoft,
    gap: spacing.sm,
    marginBottom: spacing.lg,
  },
  payoutTitle: { marginBottom: spacing.xs },
  upiVal: { ...typography.heading, color: colors.primary },
  withdraw: { marginTop: spacing.sm },
  cadenceLabel: { marginTop: spacing.md, fontWeight: '600' },
  disclaimer: { lineHeight: 18, marginTop: spacing.xs },
  minNote: { lineHeight: 18, marginTop: spacing.xs },
  devNote: { textAlign: 'center', marginTop: spacing.lg, lineHeight: 20 },
});
