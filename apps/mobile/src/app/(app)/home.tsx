import { useRouter } from 'expo-router';
import { useCallback, useEffect, useState } from 'react';
import { Alert, Pressable, ScrollView, StyleSheet, Switch, View } from 'react-native';
import { Button } from '@/components/Button';
import { Screen } from '@/components/Screen';
import { SegmentedControl } from '@/components/SegmentedControl';
import { TextField } from '@/components/TextField';
import { Txt } from '@/components/Text';
import { api, ApiRequestError } from '@/lib/api';
import { TOPICS } from '@/lib/options';
import { realtime } from '@/lib/realtime';
import { isSessionOffered, type GenderPref, type Role, type SessionMode, type SessionOfferedEvent } from '@/lib/types';
import { useAuth } from '@/store/auth';
import { colors, font, radius, spacing } from '@/theme';

// Gender preference options for the seeker intake. "Anyone" is the default so
// matching stays unbiased; picking a specific option becomes a hard filter.
const GENDER_PREFS: { value: GenderPref; label: string }[] = [
  { value: 'any', label: 'Anyone' },
  { value: 'female', label: 'A woman' },
  { value: 'male', label: 'A man' },
  { value: 'nonbinary', label: 'Non-binary' },
];

export default function HomeScreen() {
  const [mode, setMode] = useState<Role>('seeker');
  return (
    <Screen>
      <Header />
      <View style={styles.modeSwitch}>
        <SegmentedControl<Role>
          segments={[
            { value: 'seeker', label: 'Hear me, please.' },
            { value: 'listener', label: "I'm listening." },
          ]}
          value={mode}
          onChange={setMode}
        />
      </View>
      {mode === 'seeker' ? <SeekerPane /> : <ListenerPane />}
    </Screen>
  );
}

function Header() {
  const account = useAuth((s) => s.account);
  const logout = useAuth((s) => s.logout);
  const router = useRouter();
  return (
    <View style={styles.header}>
      <View>
        <Txt variant="muted">You are</Txt>
        <Txt variant="heading">{account?.alias ?? 'Anonymous'}</Txt>
      </View>
      <Pressable
        onPress={() => {
          void logout();
          router.replace('/(auth)/phone');
        }}
      >
        <Txt variant="muted">Log out</Txt>
      </Pressable>
    </View>
  );
}

function SeekerPane() {
  const router = useRouter();
  // When set, the intake sheet is open for this mode.
  const [intakeMode, setIntakeMode] = useState<SessionMode | null>(null);

  return (
    <>
      <View style={styles.body}>
        <Txt variant="title">How are you feeling?</Txt>
        <Txt variant="muted" style={styles.lead}>
          Tell us a little, and we&apos;ll find you a kind listener - anonymously.
        </Txt>

        <View style={styles.actions}>
          <Button label="Quick match - chat" onPress={() => setIntakeMode('chat')} />
          <Button label="Quick match - call" variant="secondary" onPress={() => setIntakeMode('call')} />
          <Button label="Browse listeners" variant="ghost" onPress={() => router.push('/(app)/browse')} />
        </View>
      </View>

      <View style={styles.footerLinks}>
        <Pressable onPress={() => router.push('/(app)/connections')}>
          <Txt variant="muted">Your people</Txt>
        </Pressable>
        <Pressable onPress={() => router.push('/(app)/preferences')}>
          <Txt variant="muted">Preferences</Txt>
        </Pressable>
      </View>

      {intakeMode && <IntakeSheet mode={intakeMode} onClose={() => setIntakeMode(null)} />}
    </>
  );
}

// IntakeSheet gathers what the seeker wants this session (who to talk to, about
// what, and an optional note) before dispatching to the matcher.
function IntakeSheet({ mode, onClose }: { mode: SessionMode; onClose: () => void }) {
  const router = useRouter();
  const [genderPref, setGenderPref] = useState<GenderPref>('any');
  const [topics, setTopics] = useState<string[]>([]);
  const [note, setNote] = useState('');
  const [submitting, setSubmitting] = useState(false);

  const toggleTopic = (t: string) =>
    setTopics((cur) => (cur.includes(t) ? cur.filter((x) => x !== t) : [...cur, t]));

  const start = async () => {
    setSubmitting(true);
    try {
      const res = await api.requestSession(mode, {
        genderPref,
        topics,
        intent: note.trim() || undefined,
      });
      onClose();
      router.push({
        pathname: '/(app)/searching',
        params: { requestId: res.request_id, mode },
      });
    } catch (e) {
      if (e instanceof ApiRequestError && e.code === 'no_listeners') {
        Alert.alert('No one is free right now', 'Please try again in a little while.');
      } else {
        Alert.alert('Could not start', e instanceof Error ? e.message : 'Try again');
      }
    } finally {
      setSubmitting(false);
    }
  };

  return (
    <View style={styles.overlay}>
      <View style={styles.sheet}>
        <ScrollView contentContainerStyle={styles.sheetContent} showsVerticalScrollIndicator={false}>
          <Txt variant="heading">Who would you like to talk to?</Txt>
          <View style={styles.chips}>
            {GENDER_PREFS.map((g) => (
              <Chip key={g.value} label={g.label} selected={genderPref === g.value} onPress={() => setGenderPref(g.value)} />
            ))}
          </View>

          <Txt variant="heading" style={styles.sheetSection}>
            What&apos;s on your mind?
          </Txt>
          <View style={styles.chips}>
            {TOPICS.map((t) => (
              <Chip key={t} label={t} selected={topics.includes(t)} onPress={() => toggleTopic(t)} />
            ))}
          </View>

          <Txt variant="heading" style={styles.sheetSection}>
            Anything they should know? (optional)
          </Txt>
          <TextField
            label=""
            value={note}
            onChangeText={setNote}
            placeholder="e.g. just had a rough day and need to vent"
            maxLength={280}
            multiline
          />
        </ScrollView>

        <View style={styles.sheetActions}>
          <Button label="Find a listener" onPress={start} loading={submitting} />
          <Button label="Cancel" variant="ghost" onPress={onClose} />
        </View>
      </View>
    </View>
  );
}

function Chip({ label, selected, onPress }: { label: string; selected: boolean; onPress: () => void }) {
  return (
    <Pressable onPress={onPress} style={[styles.chip, selected && styles.chipOn]}>
      <Txt style={[styles.chipText, selected && styles.chipTextOn]}>{label}</Txt>
    </Pressable>
  );
}

function ListenerPane() {
  const account = useAuth((s) => s.account);
  if (!account?.is_listener) return <ListenerSetup />;
  return <ListenerAvailable />;
}

function ListenerSetup() {
  const refreshAccount = useAuth((s) => s.refreshAccount);
  const [bio, setBio] = useState('');
  const [busy, setBusy] = useState(false);

  const become = async () => {
    setBusy(true);
    try {
      await api.becomeListener(bio.trim());
      await refreshAccount();
    } catch (e) {
      Alert.alert('Could not set up', e instanceof Error ? e.message : 'Try again');
    } finally {
      setBusy(false);
    }
  };

  return (
    <View style={styles.body}>
      <Txt variant="title">Become a listener</Txt>
      <Txt variant="muted" style={styles.lead}>
        Offer a kind, anonymous ear to people who need to talk. Write a short note so seekers know
        what to expect.
      </Txt>
      <TextField
        label="Short bio"
        value={bio}
        onChangeText={setBio}
        placeholder="I&apos;m here to listen, no judgment."
        maxLength={160}
      />
      <Button label="Start listening" onPress={become} loading={busy} style={styles.actions} />
    </View>
  );
}

function ListenerAvailable() {
  const router = useRouter();
  const account = useAuth((s) => s.account);
  const [online, setOnline] = useState(false);
  const [busy, setBusy] = useState(false);
  const [offer, setOffer] = useState<SessionOfferedEvent | null>(null);

  const handleEvent = useCallback((data: unknown) => {
    // A seeker is being offered to us; surface the accept/pass card with context.
    if (isSessionOffered(data)) {
      setOffer(data);
    }
  }, []);

  useEffect(() => {
    if (!online || !account) return;
    let cancelled = false;
    const channel = `user:${account.id}`;
    (async () => {
      try {
        await realtime.connect();
        if (!cancelled) realtime.subscribe(channel, handleEvent);
      } catch {
        /* connection retried by centrifuge */
      }
    })();
    return () => {
      cancelled = true;
      realtime.unsubscribe(channel);
    };
  }, [online, account, handleEvent]);

  // Poll fallback: realtime is the fast path, but a seeker can request in the
  // brief window before our subscription establishes (user channels don't replay),
  // so also poll for a pending offer while online.
  useEffect(() => {
    if (!online) return;
    let stop = false;
    const tick = async () => {
      if (stop) return;
      try {
        const o = await api.pendingOffer();
        if (o && o.request_id) {
          setOffer((cur) =>
            cur ?? {
              type: 'session.offered',
              requestId: o.request_id as string,
              mode: (o.mode as SessionMode) ?? 'chat',
              seekerAlias: o.seeker_alias ?? 'Someone',
              topics: o.topics,
              genderPref: o.gender_pref,
              intent: o.intent,
              expiresInSec: o.expires_in_sec ?? 30,
            },
          );
        }
      } catch {
        /* keep polling */
      }
    };
    const id = setInterval(tick, 2000);
    void tick();
    return () => {
      stop = true;
      clearInterval(id);
    };
  }, [online]);

  const toggle = async (value: boolean) => {
    setBusy(true);
    try {
      await api.setAvailability(value);
      setOnline(value);
    } catch (e) {
      Alert.alert('Could not update', e instanceof Error ? e.message : 'Try again');
    } finally {
      setBusy(false);
    }
  };

  const accept = async () => {
    if (!offer) return;
    const current = offer;
    setOffer(null);
    try {
      const res = await api.acceptOffer(current.requestId);
      router.push({
        pathname: '/(app)/session/[id]',
        params: { id: res.session.id, mode: current.mode, peer: res.listener_alias },
      });
    } catch (e) {
      if (e instanceof ApiRequestError && e.code === 'offer_gone') {
        Alert.alert('Just missed it', 'That request was taken or expired.');
      } else {
        Alert.alert('Could not accept', e instanceof Error ? e.message : 'Try again');
      }
    }
  };

  const pass = async () => {
    if (!offer) return;
    const current = offer;
    setOffer(null);
    try {
      await api.declineOffer(current.requestId);
    } catch {
      /* best-effort */
    }
  };

  return (
    <>
      <View style={styles.body}>
        <Txt variant="title">{online ? 'You are available' : 'You are offline'}</Txt>
        <Txt variant="muted" style={styles.lead}>
          {online
            ? "Stay nearby - we'll send you someone who needs to talk."
            : 'Go online when you have a calm moment to listen.'}
        </Txt>

        <View style={[styles.toggleRow, online && styles.toggleRowOn]}>
          <Txt variant="body">{online ? 'Online' : 'Offline'}</Txt>
          <Switch
            testID="online-toggle"
            value={online}
            onValueChange={toggle}
            disabled={busy}
            trackColor={{ true: colors.primary, false: colors.border }}
            thumbColor={colors.text}
          />
        </View>
      </View>

      <View style={styles.footerLinks}>
        <Pressable onPress={() => router.push('/(app)/preferences')}>
          <Txt variant="muted">Preferences</Txt>
        </Pressable>
      </View>

      {offer && <OfferCard offer={offer} onAccept={accept} onPass={pass} />}
    </>
  );
}

// OfferCard shows an incoming match with enough context for the listener to
// accept knowing who they're about to support and why.
function OfferCard({
  offer,
  onAccept,
  onPass,
}: {
  offer: SessionOfferedEvent;
  onAccept: () => void;
  onPass: () => void;
}) {
  const topics = offer.topics?.length ? offer.topics.join(', ') : 'something on their mind';
  return (
    <View style={styles.overlay}>
      <View style={styles.sheet}>
        <Txt variant="heading">Someone would like to talk</Txt>
        <Txt variant="muted" style={styles.offerLine}>
          {offer.seekerAlias} wants a {offer.mode === 'call' ? 'call' : 'chat'} about {topics}.
        </Txt>
        {!!offer.intent && (
          <View style={styles.offerNote}>
            <Txt style={styles.offerNoteText}>&ldquo;{offer.intent}&rdquo;</Txt>
          </View>
        )}
        <View style={styles.sheetActions}>
          <Button label="Accept" onPress={onAccept} />
          <Button label="Pass" variant="ghost" onPress={onPass} />
        </View>
      </View>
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
  modeSwitch: { paddingBottom: spacing.sm },
  body: { flex: 1, justifyContent: 'center', gap: spacing.md },
  lead: { lineHeight: 22 },
  actions: { gap: spacing.md, marginTop: spacing.lg },
  toggleRow: {
    flexDirection: 'row',
    justifyContent: 'space-between',
    alignItems: 'center',
    padding: spacing.md,
    borderRadius: radius.md,
    backgroundColor: colors.surface,
    borderWidth: 1,
    borderColor: colors.border,
    marginTop: spacing.lg,
  },
  toggleRowOn: { borderColor: colors.primary },
  footerLinks: {
    flexDirection: 'row',
    justifyContent: 'space-around',
    paddingVertical: spacing.md,
  },
  overlay: {
    position: 'absolute',
    top: 0,
    left: 0,
    right: 0,
    bottom: 0,
    backgroundColor: 'rgba(0,0,0,0.6)',
    justifyContent: 'flex-end',
  },
  sheet: {
    backgroundColor: colors.surface,
    borderTopLeftRadius: radius.lg,
    borderTopRightRadius: radius.lg,
    borderWidth: 1,
    borderColor: colors.border,
    padding: spacing.lg,
    maxHeight: '88%',
    gap: spacing.sm,
  },
  sheetContent: { gap: spacing.sm, paddingBottom: spacing.md },
  sheetSection: { marginTop: spacing.md },
  sheetActions: { gap: spacing.sm, marginTop: spacing.md },
  chips: { flexDirection: 'row', flexWrap: 'wrap', gap: spacing.sm },
  chip: {
    paddingVertical: spacing.sm,
    paddingHorizontal: spacing.md,
    borderRadius: radius.pill,
    borderWidth: 1,
    borderColor: colors.border,
    backgroundColor: colors.bg,
  },
  chipOn: { borderColor: colors.primary, backgroundColor: colors.primaryDark },
  chipText: { color: colors.textMuted, fontSize: font.body },
  chipTextOn: { color: colors.text, fontWeight: '700' },
  offerLine: { lineHeight: 22 },
  offerNote: {
    padding: spacing.md,
    borderRadius: radius.md,
    backgroundColor: colors.bg,
    borderWidth: 1,
    borderColor: colors.border,
  },
  offerNoteText: { color: colors.text, fontStyle: 'italic' },
});
