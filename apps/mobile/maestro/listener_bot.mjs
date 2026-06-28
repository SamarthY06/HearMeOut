#!/usr/bin/env node
// ─────────────────────────────────────────────────────────────────────────
// Headless listener "bot" for the matching end-to-end test.
//
// A real session now needs two parties: the seeker (driven by Maestro on the
// emulator) and a listener who *accepts* the offer. This bot plays the listener:
//   1. logs in via the dev OTP flow (OTP read straight from Redis),
//   2. goes available so the matcher can rank it,
//   3. watches Redis for the match request offered to it and ACCEPTS it,
//   4. sends one reply so the seeker sees an inbound message.
//
// It watches Redis (match_reqs:active / match_req:<id>) rather than opening a
// Centrifugo WebSocket, keeping the test harness dependency-free.
// ─────────────────────────────────────────────────────────────────────────
import { createHmac } from 'node:crypto';
import { execFileSync } from 'node:child_process';
import { Room } from '@livekit/rtc-node';

const API = process.env.API_BASE ?? 'http://localhost:8080';
const PHONE = process.env.BOT_PHONE ?? '+918099900042';
const HMAC_SECRET = process.env.HMAC_SECRET ?? 'devhmacsecret';
const REDIS = process.env.REDIS_CONTAINER ?? 'hearmeout-redis-1';
const REPLY = process.env.BOT_REPLY ?? 'Hi, I hear you. I am here with you.';
// accept (chat + join call), decline (pass on the first offer), or idle (never respond).
const BEHAVIOR = process.env.BOT_BEHAVIOR ?? 'accept';

const phoneHashHex = createHmac('sha256', HMAC_SECRET).update(PHONE).digest('hex');
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const log = (...a) => console.log('[bot]', ...a);

function redis(...args) {
  return execFileSync('docker', ['exec', REDIS, 'redis-cli', ...args], {
    encoding: 'utf8',
  }).trim();
}

async function api(path, { method = 'GET', token, body } = {}) {
  const headers = { 'Content-Type': 'application/json' };
  if (token) headers.Authorization = `Bearer ${token}`;
  const res = await fetch(`${API}${path}`, {
    method,
    headers,
    body: body === undefined ? undefined : JSON.stringify(body),
  });
  const text = await res.text();
  const data = text ? JSON.parse(text) : {};
  if (!res.ok) {
    throw new Error(`${method} ${path} -> ${res.status} ${text}`);
  }
  return data;
}

async function login() {
  await api('/v1/auth/otp/request', { method: 'POST', body: { phone: PHONE } });
  let code = '';
  for (let i = 0; i < 30 && !code; i++) {
    code = redis('GET', `otp:code:${phoneHashHex}`).replace(/[^0-9]/g, '');
    if (!code) await sleep(500);
  }
  if (!code) throw new Error('bot: OTP never appeared in Redis');
  log('OTP', code);
  const { account, tokens } = await api('/v1/auth/otp/verify', {
    method: 'POST',
    body: { phone: PHONE, code },
  });
  log('logged in as', account.id, account.alias);
  return { token: tokens.access_token, accountId: account.id };
}

// Find the active match request currently offered to us.
function findOffer(accountId) {
  const raw = redis('SMEMBERS', 'match_reqs:active');
  if (!raw) return null;
  for (const id of raw.split('\n').map((s) => s.trim()).filter(Boolean)) {
    const json = redis('GET', `match_req:${id}`);
    if (!json) continue;
    let req;
    try {
      req = JSON.parse(json);
    } catch {
      continue;
    }
    if (req.status === 'offered' && req.offered_to === accountId) return req;
  }
  return null;
}

async function main() {
  const { token, accountId } = await login();
  await api('/v1/listener/availability', { method: 'POST', token, body: { available: true } });
  // Presence heartbeat: stay in the matching pool (the server prunes listeners
  // that stop beating within PRESENCE_TTL_SEC). The 'presence_ghost' behavior
  // deliberately stops beating to simulate a killed app.
  if (BEHAVIOR !== 'presence_ghost') {
    setInterval(() => {
      api('/v1/listener/heartbeat', { method: 'POST', token }).catch(() => {});
    }, 15000).unref?.();
  }
  log(`available (behavior=${BEHAVIOR}), waiting for an offer...`);

  let session = null;
  for (let i = 0; i < 600 && !session; i++) {
    const offer = findOffer(accountId);
    if (offer) {
      if (BEHAVIOR === 'idle') {
        await sleep(500); // never respond; let the offer time out
        continue;
      }
      if (BEHAVIOR === 'decline') {
        log('offer received', offer.id, '-> DECLINING');
        try {
          await api(`/v1/requests/${offer.id}/decline`, { method: 'POST', token });
          log('declined; another listener can take it');
        } catch (e) {
          log('decline failed:', String(e));
        }
        await sleep(60000); // stay alive but don't take another offer
        return;
      }
      log('offer received', offer.id, 'topics:', offer.topics);
      try {
        const res = await api(`/v1/requests/${offer.id}/accept`, { method: 'POST', token });
        session = res.session;
        log('ACCEPTED -> session', session.id);
        if (BEHAVIOR === 'ghost') {
          // Accept but NEVER engage (no message, no call). The server's ghost
          // sweeper should refund the seeker after the engage window.
          log('GHOST: accepted but will not engage');
          await sleep(120000);
          return;
        }
      } catch (e) {
        log('accept failed (will retry):', String(e));
      }
    }
    if (!session) await sleep(500);
  }
  if (!session) {
    log('no session taken; exiting');
    return;
  }

  // Have a short, real conversation so the seeker sees inbound messages over
  // realtime, then tee up the call. Spaced out so the seeker is subscribed first.
  const say = async (body, n) => {
    try {
      await api(`/v1/sessions/${session.id}/messages`, {
        method: 'POST',
        token,
        body: { body, client_msg_id: `bot-${n}-${session.id}` },
      });
      log('said:', body);
    } catch (e) {
      log('message failed:', String(e));
    }
  };
  await sleep(4000);
  await say(REPLY, 1);
  await sleep(6000);
  await say("I'm free right now if you'd like to talk on a call.", 2);

  // If the seeker escalates to a voice call, JOIN the LiveKit room as a real
  // second participant so the call is verified two-way (the seeker's app then
  // shows "On call").
  let callRoom = null;
  for (let i = 0; i < 120 && !callRoom; i++) {
    try {
      const s = await api(`/v1/sessions/${session.id}`, { token });
      if (s.session && s.session.mode === 'call') {
        const ct = await api(`/v1/sessions/${session.id}/call-token`, { method: 'POST', token });
        callRoom = new Room();
        await callRoom.connect(ct.livekit_url, ct.token, { autoSubscribe: true, dynacast: false });
        log('JOINED CALL as', callRoom.localParticipant.identity, '(room', ct.room + ')');
      }
    } catch {
      /* not a call yet */
    }
    if (!callRoom) await sleep(1000);
  }
  if (!callRoom) log('seeker never started a call');

  // Stay alive so the session/call stays valid until the seeker ends it.
  log('done; idling');
  await sleep(60000);
  if (callRoom) await callRoom.disconnect();
}

main().catch((e) => {
  console.error('[bot] FATAL', e);
  process.exit(1);
});
