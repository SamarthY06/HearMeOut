import { useRouter } from 'expo-router';
import { useState } from 'react';
import { Pressable, StyleSheet, View } from 'react-native';
import { appAlert } from '@/components/AppAlert';
import { Button } from '@/components/Button';
import { Icon } from '@/components/Icon';
import { Screen } from '@/components/Screen';
import { Txt } from '@/components/Text';
import { ValueRow } from '@/components/ValueRow';
import { KeyboardAwareScrollView } from '@/components/KeyboardAwareScrollView';
import { ApiRequestError, api } from '@/lib/api';
import { useT } from '@/lib/i18n';
import { useAuth } from '@/store/auth';
import { radius, spacing } from '@/theme';
import { useTheme, useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';

// Journey 1, screen 12 + Journey 8: the Seeker agreement. Required before a
// member can seek support. Shows the short rules, links to the full guidelines,
// and records acceptance server-side (per-role) so it is never asked twice.
export default function SeekerAgreement() {
  const { t } = useT();
  const { colors } = useTheme();
  const styles = useThemedStyles(makeStyles);
  const router = useRouter();
  const account = useAuth((s) => s.account);
  const setAccount = useAuth((s) => s.setAccount);
  const refreshAccount = useAuth((s) => s.refreshAccount);
  const [checked, setChecked] = useState(false);
  const [saving, setSaving] = useState(false);

  const onAgree = async () => {
    setSaving(true);
    try {
      // The accept response carries the authoritative flags. Apply them to the
      // cached account immediately so seeker_agreement_accepted is set even if
      // the /me refresh below momentarily fails (otherwise (app)/_layout would
      // bounce the user straight back to this screen).
      const flags = await api.acceptAgreement('seeker');
      if (account) {
        setAccount({
          ...account,
          seeker_agreement_accepted: flags.seeker_agreement_accepted,
          listener_agreement_accepted: flags.listener_agreement_accepted,
        });
      }
      await refreshAccount();
      router.replace('/(app)/home');
    } catch (e) {
      appAlert(t('common.error'), e instanceof ApiRequestError ? e.message : t('common.tryAgain'));
    } finally {
      setSaving(false);
    }
  };

  return (
    <Screen>
      <KeyboardAwareScrollView
        contentContainerStyle={styles.content}
        footer={
          <Button
            label={t('agree.continue')}
            onPress={onAgree}
            loading={saving}
            disabled={!checked}
            style={{ margin: spacing.md }}
          />
        }
      >
        <Txt variant="title">{t('agree.seekerTitle')}</Txt>
        <Txt variant="muted" style={styles.lead}>
          {t('agree.seekerLead')}
        </Txt>
        <View style={styles.rules}>
          <ValueRow icon="🤝" title={t('agree.ruleKindTitle')} subtitle={t('agree.ruleKindBody')} />
          <ValueRow icon="🔒" title={t('agree.ruleAnonTitle')} subtitle={t('agree.ruleAnonBody')} />
          <ValueRow icon="🚫" title={t('agree.ruleAbuseTitle')} subtitle={t('agree.ruleAbuseBody')} />
        </View>

        <Pressable style={styles.readFull} onPress={() => router.push('/guidelines/community')}>
          <Txt style={styles.readFullText}>{t('agree.readFull')}</Txt>
          <Icon name="chevron-forward" size={16} />
        </Pressable>

        <Pressable style={styles.checkRow} onPress={() => setChecked((c) => !c)}>
          <Icon
            name={checked ? 'checkbox' : 'square-outline'}
            size={24}
            color={checked ? colors.primary : colors.textMuted}
          />
          <Txt style={styles.checkLabel}>{t('agree.checkbox')}</Txt>
        </Pressable>
      </KeyboardAwareScrollView>
    </Screen>
  );
}

const makeStyles = (t: ThemedTokens) =>
  StyleSheet.create({
    content: { flexGrow: 1, justifyContent: 'center', gap: spacing.md, paddingVertical: spacing.lg },
    lead: { lineHeight: 22 },
    rules: { gap: spacing.md, marginVertical: spacing.sm },
    readFull: {
      flexDirection: 'row',
      alignItems: 'center',
      justifyContent: 'space-between',
      paddingVertical: spacing.md,
      paddingHorizontal: spacing.md,
      backgroundColor: t.colors.surface,
      borderRadius: radius.md,
      borderWidth: 1,
      borderColor: t.colors.border,
    },
    readFullText: { color: t.colors.primaryDark, fontWeight: '600' },
    checkRow: {
      flexDirection: 'row',
      alignItems: 'center',
      gap: spacing.sm,
      paddingVertical: spacing.sm,
    },
    checkLabel: { flex: 1, lineHeight: 20 },
  });
