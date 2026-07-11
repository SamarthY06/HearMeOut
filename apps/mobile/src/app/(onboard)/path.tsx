import { useRouter } from 'expo-router';
import { useState } from 'react';
import { StyleSheet, View } from 'react-native';
import { Button } from '@/components/Button';
import { PathCard } from '@/components/PathCard';
import { Screen } from '@/components/Screen';
import { Txt } from '@/components/Text';
import { useT } from '@/lib/i18n';
import * as storage from '@/lib/storage';
import { spacing } from '@/theme';
import { useThemedStyles, type ThemedTokens } from '@/theme/ThemeProvider';

// Journey 1, screen 4: Choose your path. Sets the starting side (seeker or
// listener). It is switchable later from the Talk / Listen toggle, so this only
// picks where we start the user. The choice is persisted so Home opens on that
// side. Both paths build a profile next; a seeker then accepts the seeker
// agreement, a listener heads toward verification (Journey 5).
const START_SIDE_KEY = 'hmo.startSide';

export default function ChoosePath() {
  const { t } = useT();
  const styles = useThemedStyles(makeStyles);
  const router = useRouter();
  const [side, setSide] = useState<'seeker' | 'listener'>('seeker');

  const onContinue = () => {
    void storage.setItem(START_SIDE_KEY, side);
    router.push('/(onboard)/wizard');
  };

  return (
    <Screen>
      <View style={styles.container}>
        <View style={styles.body}>
          <Txt variant="title">{t('path.title')}</Txt>
          <Txt variant="muted" style={styles.lead}>
            {t('path.lead')}
          </Txt>
          <View style={styles.cards}>
            <PathCard
              emoji="💬"
              title={t('path.seeker')}
              description={t('path.seekerSub')}
              selected={side === 'seeker'}
              onPress={() => setSide('seeker')}
            />
            <PathCard
              emoji="🫂"
              title={t('path.listener')}
              description={t('path.listenerSub')}
              selected={side === 'listener'}
              onPress={() => setSide('listener')}
            />
          </View>
        </View>
        <Button label={t('common.continue')} onPress={onContinue} />
      </View>
    </Screen>
  );
}

const makeStyles = (_t: ThemedTokens) =>
  StyleSheet.create({
    container: { flex: 1, justifyContent: 'space-between', paddingVertical: spacing.xl },
    body: { flex: 1, justifyContent: 'center', gap: spacing.md },
    lead: { lineHeight: 22, marginBottom: spacing.sm },
    cards: { gap: spacing.md },
  });
