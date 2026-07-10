import { useRouter } from 'expo-router';
import * as ImagePicker from 'expo-image-picker';
import { useCallback, useEffect, useState } from 'react';
import { Pressable, StyleSheet, View } from 'react-native';
import { appAlert } from '@/components/AppAlert';
import { Button } from '@/components/Button';
import { Screen } from '@/components/Screen';
import { Txt } from '@/components/Text';
import { ApiRequestError, api } from '@/lib/api';
import { useT } from '@/lib/i18n';
import { useAuth } from '@/store/auth';
import { radius, spacing } from '@/theme';
import { useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';

function mimeFor(uri: string): 'image/jpeg' | 'image/png' {
  return uri.toLowerCase().endsWith('.png') ? 'image/png' : 'image/jpeg';
}

// Pending/rejected verification screen. Unverified accounts land here (via the
// (app) guard) and can re-check status or resubmit a selfie.
export default function VerificationPending() {
  const { t } = useT();
  const styles = useThemedStyles(makeStyles);
  const router = useRouter();
  const account = useAuth((s) => s.account);
  const refreshAccount = useAuth((s) => s.refreshAccount);
  const logout = useAuth((s) => s.logout);

  const [status, setStatus] = useState(account?.verification_status ?? 'pending');
  const [checking, setChecking] = useState(false);
  const [resubmitting, setResubmitting] = useState(false);

  const refresh = useCallback(async () => {
    setChecking(true);
    try {
      const { status: s } = await api.getVerification();
      const next = s || 'pending';
      setStatus(next as typeof status);
      const acc = await refreshAccount();
      if (acc?.verification_status === 'verified') router.replace('/(app)/home');
    } catch {
      /* keep current status */
    } finally {
      setChecking(false);
    }
  }, [refreshAccount, router]);

  useEffect(() => {
    void refresh();
  }, [refresh]);

  const resubmit = async () => {
    try {
      const perm = await ImagePicker.requestCameraPermissionsAsync();
      if (!perm.granted) {
        appAlert(t('pending.cameraNeeded'), t('pending.cameraBody'));
        return;
      }
      const result = await ImagePicker.launchCameraAsync({
        cameraType: ImagePicker.CameraType.front,
        allowsEditing: true,
        aspect: [1, 1],
        quality: 0.7,
      });
      if (result.canceled || !result.assets[0]) return;
      setResubmitting(true);
      const asset = result.assets[0];
      const mime =
        asset.mimeType === 'image/png' || asset.mimeType === 'image/jpeg'
          ? asset.mimeType
          : mimeFor(asset.uri);
      const { status: s } = await api.submitSelfie(asset.uri, mime);
      setStatus(s);
      const acc = await refreshAccount();
      if (acc?.verification_status === 'verified') router.replace('/(app)/home');
    } catch (e) {
      appAlert(t('pending.couldNotResubmit'), e instanceof ApiRequestError ? e.message : t('common.retry'));
    } finally {
      setResubmitting(false);
    }
  };

  const rejected = status === 'rejected';

  return (
    <Screen>
      <View style={styles.body}>
        <View style={[styles.badge, rejected ? styles.badgeReject : styles.badgePending]}>
          <Txt variant="title" style={styles.badgeText}>
            {rejected ? '!' : '...'}
          </Txt>
        </View>
        <Txt variant="title">{rejected ? t('pending.needsTry') : t('pending.verifying')}</Txt>
        <Txt variant="muted" style={styles.lead}>
          {rejected ? t('pending.rejectedLead') : t('pending.verifyingLead')}
        </Txt>

        <View style={styles.actions}>
          <Button
            label={checking ? t('pending.checking') : t('pending.checkStatus')}
            onPress={refresh}
            loading={checking}
          />
          <Button
            label={rejected ? t('pending.retake') : t('pending.resubmit')}
            variant="ghost"
            onPress={resubmit}
            loading={resubmitting}
          />
        </View>
      </View>

      <View style={styles.footer}>
        <Pressable
          onPress={() => {
            appAlert(t('home.logoutTitle'), t('home.logoutBody'), [
              { text: t('common.cancel'), style: 'cancel' },
              {
                text: t('common.logout'),
                style: 'destructive',
                onPress: () => {
                  void logout();
                  router.replace('/(auth)/sign-in');
                },
              },
            ]);
          }}
        >
          <Txt variant="muted">{t('common.logout')}</Txt>
        </Pressable>
      </View>
    </Screen>
  );
}

const makeStyles = (t: ThemedTokens) => StyleSheet.create({
  body: { flex: 1, justifyContent: 'center', gap: spacing.md, alignItems: 'center' },
  badge: {
    width: 84,
    height: 84,
    borderRadius: radius.pill,
    alignItems: 'center',
    justifyContent: 'center',
    marginBottom: spacing.sm,
  },
  badgePending: { backgroundColor: t.colors.surfaceAlt },
  badgeReject: { backgroundColor: t.colors.danger },
  badgeText: { color: t.colors.text },
  lead: { lineHeight: 22, textAlign: 'center' },
  actions: { gap: spacing.md, alignSelf: 'stretch', marginTop: spacing.lg },
  footer: { alignItems: 'center', paddingVertical: spacing.md },
});
