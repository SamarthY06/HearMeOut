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
import { useT } from '@/lib/i18n';
import { radius, spacing, typography } from '@/theme';
import { useTheme, useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';

const AMOUNTS = [5000, 10000, 20000]; // paise → ₹50 / ₹100 / ₹200

export default function WalletScreen() {
  const router = useRouter();
  const { t } = useT();
  const styles = useThemedStyles(makeStyles);
  const { gradients } = useTheme();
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
    // The webhook credits the wallet asynchronously, so the balance rising above
    // where it started is the only honest proof the payment actually went through.
    const before = (await load()) ?? 0;
    try {
      const order = await api.createOrder(amount);
      const url = order.checkout_url.startsWith('http')
        ? order.checkout_url
        : `${config.apiBaseUrl}${order.checkout_url}`;
      const result = await WebBrowser.openAuthSessionAsync(url, 'hearmeout://wallet');
      // A 'success' redirect means Razorpay bounced back to us, so the webhook is
      // likely on its way: poll the full ~7.5s window (5 x 1.5s) so a slightly slow
      // credit is not falsely reported as a failure. If the user cancelled or
      // dismissed the browser, re-check once in case an edge path credited.
      const attempts = result.type === 'success' ? 5 : 1;
      let bal: number | null = before;
      let credited = false;
      for (let i = 0; i < attempts; i++) {
        await new Promise((r) => setTimeout(r, 1500));
        bal = await load();
        if (bal != null && bal > before) {
          credited = true;
          break;
        }
      }
      if (credited) {
        maybeReturn(bal);
      } else {
        // Either they backed out, or the credit is still unconfirmed. Do not claim
        // success; let them retry from here.
        appAlert(t('topup.notCompletedTitle'), t('topup.notCompletedBody'));
      }
    } catch (e) {
      // No Razorpay configured (dev) -> fall back to the instant dev top-up, but
      // still confirm it actually credited before proceeding.
      try {
        const w = await api.devTopup(amount);
        setBalance(w.balance_paise);
        if (w.balance_paise > before) {
          maybeReturn(w.balance_paise);
        } else {
          appAlert(t('topup.notCompletedTitle'), t('topup.notCompletedBody'));
        }
      } catch {
        appAlert(t('wallet.couldNotAdd'), e instanceof Error ? e.message : t('common.retry'));
      }
    } finally {
      setPending(null);
    }
  };

  return (
    <Screen gradient>
      <View style={styles.header}>
        <Txt variant="heading">{t('wallet.title')}</Txt>
      </View>

      <LinearGradient
        colors={gradients.card}
        start={{ x: 0, y: 0 }}
        end={{ x: 1, y: 1 }}
        style={styles.balanceCard}
      >
        <Txt variant="muted">{t('wallet.availableToSpend')}</Txt>
        <Txt style={styles.balance}>₹{balance == null ? '…' : (balance / 100).toFixed(0)}</Txt>
        <View style={styles.priceChip}>
          <Txt variant="muted" style={styles.priceChipText}>
            {t('wallet.priceLine')}
          </Txt>
        </View>
      </LinearGradient>

      <Txt variant="heading" style={styles.addTitle}>
        {t('wallet.addMoney')}
      </Txt>
      <View style={styles.actions}>
        {AMOUNTS.map((a) => (
          <Button
            key={a}
            label={t('wallet.add', { amount: a / 100 })}
            onPress={() => topup(a)}
            loading={pending === a}
            disabled={pending !== null && pending !== a}
          />
        ))}
      </View>

      <Txt variant="muted" style={styles.devNote}>
        {t('wallet.razorpay')}
      </Txt>
    </Screen>
  );
}

const makeStyles = (t: ThemedTokens) => StyleSheet.create({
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
    ...t.elevation.md,
  },
  balance: { ...typography.display, color: t.colors.primary, marginTop: spacing.xs },
  priceChip: {
    marginTop: spacing.sm,
    paddingVertical: spacing.xs,
    paddingHorizontal: spacing.md,
    borderRadius: radius.pill,
    backgroundColor: t.colors.surface,
    borderWidth: 1,
    borderColor: t.colors.borderSoft,
  },
  priceChipText: { textAlign: 'center' },
  addTitle: { marginTop: spacing.lg, marginBottom: spacing.md },
  actions: { gap: spacing.sm },
  devNote: { textAlign: 'center', marginTop: spacing.lg },
});
