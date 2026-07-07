import { useLocalSearchParams, useRouter } from 'expo-router';
import { useCallback, useEffect, useState } from 'react';
import { StyleSheet, View } from 'react-native';
import { appAlert } from '@/components/AppAlert';
import * as Haptics from 'expo-haptics';
import * as WebBrowser from 'expo-web-browser';
import { Button } from '@/components/Button';
import { Screen } from '@/components/Screen';
import { Txt } from '@/components/Text';
import { api } from '@/lib/api';
import { config } from '@/lib/config';
import { colors, elevation, radius, spacing, typography } from '@/theme';

const AMOUNTS = [5000, 10000, 20000]; // paise → ₹50 / ₹100 / ₹200
const TEST_AMOUNT = 50000; // ₹500, added instantly via the dev top-up (QA only)

export default function WalletScreen() {
  const router = useRouter();
  // When sent here from the AI companion (insufficient balance), bounce back to
  // the AI session once they've topped up.
  const { returnTo } = useLocalSearchParams<{ returnTo?: string }>();
  const [balance, setBalance] = useState<number | null>(null);
  // The amount (in paise) whose top-up is in flight, so only that button spins
  // while the others disable. null = idle. TEST_AMOUNT marks the dev top-up.
  const [pending, setPending] = useState<number | null>(null);

  const load = useCallback(async (): Promise<number | null> => {
    try {
      const w = await api.wallet();
      setBalance(w.balance_paise);
      return w.balance_paise;
    } catch {
      return null;
    }
  }, []);
  useEffect(() => {
    void load();
  }, [load]);

  // After a successful top-up, return the user to wherever they were headed.
  const maybeReturn = (bal: number | null) => {
    if (returnTo === 'ai' && bal != null && bal > 0) {
      router.replace('/(app)/ai-session');
    }
  };

  // Real UPI/card top-up via Razorpay's hosted checkout opened in an in-app
  // browser. The wallet is credited server-side by the signed webhook, so after
  // the browser closes we re-poll the balance (briefly, since the webhook is
  // async). Falls back to the dev top-up if Razorpay isn't configured.
  const topup = async (amount: number) => {
    setPending(amount);
    Haptics.impactAsync(Haptics.ImpactFeedbackStyle.Medium).catch(() => {});
    try {
      const order = await api.createOrder(amount);
      const url = order.checkout_url.startsWith('http')
        ? order.checkout_url
        : `${config.apiBaseUrl}${order.checkout_url}`;
      await WebBrowser.openAuthSessionAsync(url, 'hearmeout://wallet');
      // Webhook credits asynchronously, poll the balance a few times.
      let bal: number | null = null;
      for (let i = 0; i < 5; i++) {
        await new Promise((r) => setTimeout(r, 1500));
        bal = await load();
      }
      maybeReturn(bal);
    } catch (e) {
      // No Razorpay configured (dev) -> fall back to the instant dev top-up.
      try {
        const w = await api.devTopup(amount);
        setBalance(w.balance_paise);
        maybeReturn(w.balance_paise);
      } catch {
        appAlert('Could not add money', e instanceof Error ? e.message : 'Try again');
      }
    } finally {
      setPending(null);
    }
  };

  // QA-only instant top-up (no payment). Gated by a build flag + the server's
  // DEV_ENDPOINTS_ENABLED; remove both to disable for public releases.
  const testTopup = async () => {
    setPending(TEST_AMOUNT);
    try {
      const w = await api.devTopup(TEST_AMOUNT);
      setBalance(w.balance_paise);
      maybeReturn(w.balance_paise);
    } catch (e) {
      appAlert('Test top-up failed', e instanceof Error ? e.message : 'Is DEV_ENDPOINTS_ENABLED on?');
    } finally {
      setPending(null);
    }
  };

  return (
    <Screen gradient>
      <View style={styles.header}>
        <Txt variant="heading">Wallet</Txt>
        <Button label="Back" variant="ghost" onPress={() => router.back()} />
      </View>

      <View style={styles.balanceCard}>
        <Txt variant="muted">Balance</Txt>
        <Txt style={styles.balance}>₹{balance == null ? '…' : (balance / 100).toFixed(0)}</Txt>
        <Txt variant="muted" style={styles.note}>
          Each 30-minute session is ₹50, it goes straight to your listener.
        </Txt>
      </View>

      <Txt variant="heading" style={styles.addTitle}>
        Add money
      </Txt>
      <View style={styles.actions}>
        {AMOUNTS.map((a) => (
          <Button
            key={a}
            label={`Add ₹${a / 100}`}
            onPress={() => topup(a)}
            loading={pending === a}
            disabled={pending !== null && pending !== a}
          />
        ))}
      </View>

      <Txt variant="muted" style={styles.devNote}>
        Secure UPI / card payment via Razorpay.
      </Txt>

      {config.allowTestTopup && (
        <View style={styles.testBox}>
          <Button
            label={`Add ₹${TEST_AMOUNT / 100} (test, no payment)`}
            variant="secondary"
            onPress={testTopup}
            loading={pending === TEST_AMOUNT}
            disabled={pending !== null && pending !== TEST_AMOUNT}
          />
          <Txt variant="muted" style={styles.devNote}>
            Test build only. Credits your wallet instantly for QA.
          </Txt>
        </View>
      )}
    </Screen>
  );
}

const styles = StyleSheet.create({
  header: {
    flexDirection: 'row',
    justifyContent: 'space-between',
    alignItems: 'center',
    paddingVertical: spacing.md,
  },
  balanceCard: {
    backgroundColor: colors.surface,
    borderRadius: radius.xl,
    padding: spacing.xl,
    borderWidth: 1,
    borderColor: colors.borderSoft,
    marginTop: spacing.md,
    ...elevation.md,
  },
  balance: { ...typography.display, color: colors.primary, marginTop: spacing.xs },
  note: { marginTop: spacing.sm, lineHeight: 20 },
  addTitle: { marginTop: spacing.xl, marginBottom: spacing.md },
  actions: { gap: spacing.sm },
  devNote: { textAlign: 'center', marginTop: spacing.lg },
  testBox: {
    marginTop: spacing.xl,
    paddingTop: spacing.lg,
    borderTopWidth: 1,
    borderTopColor: colors.borderSoft,
    gap: spacing.sm,
  },
});
