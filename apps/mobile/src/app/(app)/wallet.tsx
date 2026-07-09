import { useLocalSearchParams, useRouter } from 'expo-router';
import { useCallback, useEffect, useState } from 'react';
import { StyleSheet, View } from 'react-native';
import { LinearGradient } from 'expo-linear-gradient';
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

  return (
    <Screen gradient>
      <View style={styles.header}>
        <Txt variant="heading">Wallet</Txt>
        <Button label="Back" variant="ghost" onPress={() => router.back()} />
      </View>

      <LinearGradient
        colors={['#E4F3ED', '#FCEBC8']}
        start={{ x: 0, y: 0 }}
        end={{ x: 1, y: 1 }}
        style={styles.balanceCard}
      >
        <Txt variant="muted">Balance</Txt>
        <Txt style={styles.balance}>₹{balance == null ? '…' : (balance / 100).toFixed(0)}</Txt>
        <Txt variant="muted" style={styles.note}>
          Add a little whenever you're ready. Each 30-minute session is ₹50, it goes straight to
          your listener.
        </Txt>
      </LinearGradient>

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
    borderRadius: radius.xl,
    padding: spacing.xl,
    marginTop: spacing.md,
    alignItems: 'center',
    ...elevation.md,
  },
  balance: { ...typography.display, color: colors.primary, marginTop: spacing.xs },
  note: { marginTop: spacing.sm, lineHeight: 20, textAlign: 'center' },
  addTitle: { marginTop: spacing.lg, marginBottom: spacing.md },
  actions: { gap: spacing.sm },
  devNote: { textAlign: 'center', marginTop: spacing.lg },
});
