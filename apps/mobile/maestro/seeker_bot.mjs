#!/usr/bin/env node
// Headless SEEKER bot for testing the LISTENER side on the emulator (role
// reversal). It waits until a listener is online (the emulator user going
// available), requests a session, waits to be accepted, chats, and — if the
// listener escalates to a call — joins the LiveKit room so the listener's app
// reaches "On call".
import { createHmac } from 'node:crypto';
import { execFileSync } from 'node:child_process';
import { Room } from '@livekit/rtc-node';

const API = process.env.API_BASE ?? 'http://localhost:8080';
const PHONE = process.env.SEEKER_PHONE ?? '+918099900050';
const HMAC_SECRET = process.env.HMAC_SECRET ?? 'devhmacsecret';
const REDIS = process.env.REDIS_CONTAINER ?? 'hearmeout-redis-1';
const MODE = process.env.SEEKER_MODE ?? 'chat';
const TOPICS = (process.env.SEEKER_TOPICS ?? 'Stress').split(',');

const phoneHashHex = createHmac('sha256', HMAC_SECRET).update(PHONE).digest('hex');
const sleep = (ms) => new Promise((r) => setTimeout(r, ms));
const log = (...a) => console.log('[seeker]', ...a);
const redis = (...args) => execFileSync('docker', ['exec', REDIS, 'redis-cli', ...args], { encoding: 'utf8' }).trim();

async function api(path, { method = 'GET', token, body } = {}) {
  const headers = { 'Content-Type': 'application/json' };
  if (token) headers.Authorization = `Bearer ${token}`;
  const res = await fetch(`${API}${path}`, { method, headers, body: body === undefined ? undefined : JSON.stringify(body) });
  const text = await res.text();
  const data = text ? JSON.parse(text) : {};
  if (!res.ok) throw new Error(`${method} ${path} -> ${res.status} ${text}`);
  return data;
}

async function login() {
  await api('/v1/auth/otp/request', { method: 'POST', body: { phone: PHONE } });
  let code = '';
  for (let i = 0; i < 30 && !code; i++) {
    code = redis('GET', `otp:code:${phoneHashHex}`).replace(/[^0-9]/g, '');
    if (!code) await sleep(500);
  }
  if (!code) throw new Error('seeker: OTP never appeared');
  const { account, tokens } = await api('/v1/auth/otp/verify', { method: 'POST', body: { phone: PHONE, code } });
  log('logged in as', account.id, account.alias);
  return { token: tokens.access_token };
}

async function main() {
  const { token } = await login();

  // Wait until a listener is online (the emulator user goes available).
  log('waiting for a listener to come online...');
  let online = false;
  for (let i = 0; i < 300 && !online; i++) {
    const members = redis('SMEMBERS', 'listeners:available');
    if (members && members.trim().length > 0) online = true;
    else await sleep(1000);
  }
  if (!online) throw new Error('seeker: no listener came online');
  // Request immediately — this recreates the subscription race on purpose; the
  // listener's poll fallback (GET /v1/listener/offer) must still surface the offer.
  log('a listener is online -> requesting');

  const req = await api('/v1/sessions', { method: 'POST', token, body: { mode: MODE, gender_pref: 'any', topics: TOPICS, intent: 'work has been overwhelming lately' } });
  log('request', req.request_id, req.status);

  // Wait for the listener (emulator) to accept.
  let sessionId = null;
  for (let i = 0; i < 120 && !sessionId; i++) {
    const v = await api(`/v1/requests/${req.request_id}`, { token });
    if (v.status === 'matched' && v.session_id) sessionId = v.session_id;
    else if (v.status === 'failed' || v.status === 'cancelled') throw new Error('seeker: request ' + v.status);
    else await sleep(1000);
  }
  if (!sessionId) throw new Error('seeker: never accepted');
  log('ACCEPTED -> session', sessionId);

  // Chat: the listener should see these inbound.
  const say = async (body, n) => {
    try {
      await api(`/v1/sessions/${sessionId}/messages`, { method: 'POST', token, body: { body, client_msg_id: `seeker-${n}-${sessionId}` } });
      log('said:', body);
    } catch (e) { log('say failed:', String(e)); }
  };
  await sleep(3000);
  await say('Hi, thank you for picking up. I really needed someone to talk to.', 1);

  // If the listener escalates to a call, join the room so they reach "On call".
  let callRoom = null;
  for (let i = 0; i < 120; i++) {
    try {
      const s = await api(`/v1/sessions/${sessionId}`, { token });
      if (s.session && s.session.mode === 'call') {
        const ct = await api(`/v1/sessions/${sessionId}/call-token`, { method: 'POST', token });
        callRoom = new Room();
        await callRoom.connect(ct.livekit_url, ct.token, { autoSubscribe: true, dynacast: false });
        log('JOINED CALL as', callRoom.localParticipant.identity);
        break;
      }
    } catch { /* not yet */ }
    await sleep(1000);
  }

  await sleep(60000);
  if (callRoom) await callRoom.disconnect();
}

main().catch((e) => { console.error('[seeker] FATAL', e); process.exit(1); });
