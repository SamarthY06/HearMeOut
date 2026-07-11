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
    persona?: string;
    conversation_id?: string;
  }>();
  // The companion's name for the copy (the primary paid action this screen
  // guards); defaults to Ava if a caller doesn't pass one.
  const name = params.name || 'Ava';
  const balancePaise = Number(params.balance_paise ?? '0') || 0;
  const returnTo = params.return_to ?? 'home';
  const [pending, setPending] = useState<number | null>(null);

  // Only reached once a top-up is CONFIRMED credited. When we came from a paused
  // AI session, resume the SAME thread by handing ai-session back the persona
  // and conversation_id (it re-starts with that id, and the agent reloads the
  // transcript). Both are forwarded verbatim from the paused overlay's Resume.
  const goBackToFlow = () => {
    if (returnTo === 'ai') {
      router.replace({
        pathname: '/(app)/ai-session',
        params: {
          ...(params.persona ? { persona: params.persona } : {}),
          ...(params.conversation_id ? { conversation_id: params.conversation_id } : {}),
        },
      });
    } else {
      router.back();
    }
  };

  // Read the current wallet balance, tolerating a transient network error.
  const readBalance = async (): Promise<number | null> => {
    try {
      return (await api.wallet()).balance_paise;
    } catch {
      return null;
    }
  };

  const topup = async (amount: number) => {
    setPending(amount);
    Haptics.impactAsync(Haptics.ImpactFeedbackStyle.Medium).catch(() => {});
    // The webhook credits the wallet asynchronously, so the balance rising above
    // where it started is the only honest proof the payment actually went through.
    const before = (await readBalance()) ?? 0;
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
      let credited = false;
      for (let i = 0; i < attempts; i++) {
        await new Promise((r) => setTimeout(r, 1500));
        const now = await readBalance();
        if (now != null && now > before) {
          credited = true;
          break;
        }
      }
      if (credited) {
        goBackToFlow();
      } else {
        // Either they backed out, or the credit is still unconfirmed. Keep them
        // here to retry rather than sending them into a flow they cannot afford.
        appAlert(t('topup.notCompletedTitle'), t('topup.notCompletedBody'));
      }
    } catch (e) {
      // No Razorpay configured (dev) -> fall back to the instant dev top-up, but
      // still confirm it actually credited before proceeding.
      try {
        await api.devTopup(amount);
        const now = await readBalance();
        if (now != null && now > before) {
          goBackToFlow();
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
