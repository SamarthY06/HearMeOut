import { useLocalSearchParams, useRouter } from 'expo-router';
import { useState } from 'react';
import { StyleSheet, Text, View } from 'react-native';
import * as Haptics from 'expo-haptics';
import * as WebBrowser from 'expo-web-browser';
import { appAlert } from '@/components/AppAlert';
import { Button } from '@/components/Button';
import { Screen } from '@/components/Screen';
import { Txt } from '@/components/Text';
import { api } from '@/lib/api';
import { config } from '@/lib/config';
import { useT } from '@/lib/i18n';
import { radius, spacing } from '@/theme';
import { useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';

// The paywall shown before reaching anyone (a human session or an AI minute)
// when the wallet is under the 50-rupee minimum, wired to the backend's 402
// pre-check. Journey 3, frame 4. A seeker needs >= 50 rupees to connect with
// ANYONE (chat is free once connected, but the minimum still applies), so there
// is no free "just wait" path any more; the ghost button is a plain "maybe later".
const AMOUNTS = [5000, 10000, 20000]; // paise -> +50 / +100 / +200

export default function InsufficientBalance() {
  const router = useRouter();
  const { t } = useT();
  const styles = useThemedStyles(makeStyles);
  const params = useLocalSearchParams<{
    context?: string;
    name?: string;
    required_paise?: string;
    balance_paise?: string;
    return_to?: string;
  }>();
  // The companion's name for the copy (the primary paid action this screen
  // guards); defaults to Ava if a caller doesn't pass one.
  const name = params.name || 'Ava';
  const balancePaise = Number(params.balance_paise ?? '0') || 0;
  const returnTo = params.return_to ?? 'home';
  const [pending, setPending] = useState<number | null>(null);

  const goBackToFlow = () => {
    if (returnTo === 'ai') router.replace('/(app)/ai-session');
    else router.back();
  };

  const topup = async (amount: number) => {
    setPending(amount);
    Haptics.impactAsync(Haptics.ImpactFeedbackStyle.Medium).catch(() => {});
    try {
      const order = await api.createOrder(amount);
      const url = order.checkout_url.startsWith('http')
        ? order.checkout_url
        : `${config.apiBaseUrl}${order.checkout_url}`;
      await WebBrowser.openAuthSessionAsync(url, 'hearmeout://wallet');
      // The webhook credits asynchronously; give it a moment, then continue.
      await new Promise((r) => setTimeout(r, 2000));
      goBackToFlow();
    } catch (e) {
      // No Razorpay configured (dev) -> fall back to the instant dev top-up.
      try {
        await api.devTopup(amount);
        goBackToFlow();
      } catch {
        appAlert(t('wallet.couldNotAdd'), e instanceof Error ? e.message : t('common.retry'));
      }
    } finally {
      setPending(null);
    }
  };

  const rupees = (paise: number) => `₹${(paise / 100).toFixed(0)}`;

  return (
    <Screen gradient>
      <View style={styles.container}>
        <View style={styles.body}>
          <View style={styles.coin}>
            <Text style={styles.coinEmoji}>🪙</Text>
          </View>
          <Txt variant="title" style={styles.title}>
            {t('topup.title')}
          </Txt>
          <Txt variant="muted" style={styles.lead}>
            {t('topup.body', { name, balance: rupees(balancePaise) })}
          </Txt>
        </View>

        <View style={styles.actions}>
          {AMOUNTS.map((a) => (
            <Button
              key={a}
              label={t('topup.add', { amount: a / 100 })}
              onPress={() => topup(a)}
              loading={pending === a}
              disabled={pending !== null && pending !== a}
            />
          ))}
          <Button
            label={t('topup.waitHuman')}
            variant="ghost"
            onPress={() => router.replace('/(app)/home')}
          />
        </View>
      </View>
    </Screen>
  );
}

const makeStyles = (t: ThemedTokens) =>
  StyleSheet.create({
    container: { flex: 1, justifyContent: 'space-between', paddingVertical: spacing.xl },
    body: { flex: 1, justifyContent: 'center', alignItems: 'center', gap: spacing.md },
    coin: {
      width: 84,
      height: 84,
      borderRadius: radius.pill,
      backgroundColor: t.colors.honeySoft,
      alignItems: 'center',
      justifyContent: 'center',
    },
    coinEmoji: { fontSize: 40 },
    title: { textAlign: 'center' },
    lead: { textAlign: 'center', lineHeight: 23, maxWidth: 340 },
    actions: { gap: spacing.sm },
  });
