#!/usr/bin/env node
// Proves LiveKit calling works: two headless participants join the SAME room and
// must each see the other connect. Reads creds from the repo-root .env.
import { Room, RoomEvent } from '@livekit/rtc-node';
import { createHmac } from 'node:crypto';
import { readFileSync } from 'node:fs';

function loadEnv() {
  const txt = readFileSync(new URL('../../../.env', import.meta.url), 'utf8');
  const env = {};
  for (const line of txt.split('\n')) {
    const m = line.match(/^\s*([A-Z0-9_]+)\s*=\s*(.*)\s*$/);
    if (m) env[m[1]] = m[2];
  }
  return env;
}

const b64url = (buf) =>
  Buffer.from(buf).toString('base64').replace(/\+/g, '-').replace(/\//g, '_').replace(/=+$/, '');

// Mint a LiveKit access token (HS256), matching what the Go server issues.
function mintToken(apiKey, apiSecret, identity, room) {
  const now = Math.floor(Date.now() / 1000);
  const header = b64url(JSON.stringify({ alg: 'HS256', typ: 'JWT' }));
  const payload = b64url(
    JSON.stringify({
      iss: apiKey,
      sub: identity,
      name: identity,
      nbf: now - 10,
      iat: now,
      exp: now + 600,
      video: { room, roomJoin: true, canPublish: true, canSubscribe: true },
    }),
  );
  const sig = b64url(createHmac('sha256', apiSecret).update(`${header}.${payload}`).digest());
  return `${header}.${payload}.${sig}`;
}

async function joinAs(url, token, label, sawPeer) {
  const room = new Room();
  room.on(RoomEvent.ParticipantConnected, (p) => {
    console.log(`[${label}] sees peer joined: ${p.identity}`);
    sawPeer.resolve(p.identity);
  });
  await room.connect(url, token, { autoSubscribe: true, dynacast: false });
  console.log(`[${label}] connected to room as ${room.localParticipant.identity}`);
  // A peer that joined BEFORE us won't fire ParticipantConnected, so also check
  // who's already in the room.
  const existing = room.remoteParticipants;
  const already = existing && (existing.size ?? Object.keys(existing).length);
  if (already) {
    const id = existing.values ? [...existing.values()][0].identity : 'peer';
    console.log(`[${label}] sees peer already present: ${id}`);
    sawPeer.resolve(id);
  }
  return room;
}

async function main() {
  const env = loadEnv();
  const url = env.LIVEKIT_URL;
  const key = env.LIVEKIT_API_KEY;
  const secret = env.LIVEKIT_API_SECRET;
  if (!url || !key || !secret) throw new Error('missing LIVEKIT creds in .env');
  const room = `verify-call-room`;
  console.log('LiveKit URL:', url, '| room:', room);

  const aSaw = {};
  aSaw.p = new Promise((r) => (aSaw.resolve = r));
  const bSaw = {};
  bSaw.p = new Promise((r) => (bSaw.resolve = r));

  const tokA = mintToken(key, secret, 'caller-A', room);
  const tokB = mintToken(key, secret, 'callee-B', room);

  const roomA = await joinAs(url, tokA, 'A', aSaw);
  // small delay so A is present before B joins
  await new Promise((r) => setTimeout(r, 1500));
  const roomB = await joinAs(url, tokB, 'B', bSaw);

  const timeout = new Promise((_, rej) => setTimeout(() => rej(new Error('peer not seen in 15s')), 15000));
  const [aPeer, bPeer] = await Promise.race([Promise.all([aSaw.p, bSaw.p]), timeout]);

  console.log('\n✅ CALL VERIFIED: both participants connected and see each other.');
  console.log(`   A saw: ${aPeer}, B saw: ${bPeer}`);

  await roomA.disconnect();
  await roomB.disconnect();
  process.exit(0);
}

main().catch((e) => {
  console.error('\n❌ CALL FAILED:', e.message || e);
  process.exit(1);
});
