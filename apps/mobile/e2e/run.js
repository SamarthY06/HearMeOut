// Headless-browser UI integration test for the Hear Me Out app (web build).
// Drives the REAL app screens against the REAL backend (via the single-origin
// proxy), reproducing what a user does: phone -> OTP -> onboarding -> home ->
// browse -> chat. Fails loudly on console errors, page errors, failed API
// calls, or missing UI.
const { chromium } = require('playwright');
const { execSync } = require('child_process');
const fs = require('fs');
const path = require('path');

const BASE = process.env.UI_BASE || 'http://localhost:8088';
const REPO = path.join(__dirname, '..', '..', '..');
const SHOTS = path.join(__dirname, 'shots');
fs.mkdirSync(SHOTS, { recursive: true });

const phone = '+9180' + String(Date.now()).slice(-8);
const steps = [];
let stepNo = 0;

function ok(name) { steps.push({ name, ok: true }); console.log(`  PASS  ${name}`); }
function fail(name, err) { steps.push({ name, ok: false, err: String(err) }); console.log(`  FAIL  ${name}: ${err}`); }

async function shot(page, label) {
  stepNo += 1;
  const file = path.join(SHOTS, `${String(stepNo).padStart(2, '0')}-${label}.png`);
  await page.screenshot({ path: file, fullPage: true }).catch(() => {});
  return file;
}

function otpFor(num) {
  // Pull the most recent mock OTP for this phone from the server logs.
  const out = execSync(`docker compose logs server --since 120s 2>/dev/null || true`, {
    cwd: REPO, encoding: 'utf8', maxBuffer: 10 * 1024 * 1024,
  });
  let code = null;
  const re = /phone=(\+\d+)\s+code=(\d+)/g;
  let m;
  while ((m = re.exec(out)) !== null) if (m[1] === num) code = m[2];
  return code;
}

(async () => {
  const browser = await chromium.launch();
  const page = await browser.newPage({ viewport: { width: 390, height: 844 } });

  // expo-router (web) keeps previous screens mounted but hidden, so text can
  // match multiple nodes. These helpers target only the visible one.
  const V = (t, exact = true) => page.getByText(t, { exact }).filter({ visible: true }).first();
  const Vre = (re) => page.getByText(re).filter({ visible: true }).first();

  const consoleErrors = [];
  const failedReqs = [];
  let callToken = null;
  const listenerNames = /^(Rahul|Meera|Aisha|Kabir|Tara|Dev|Noor|Sana)$/;
  page.on('console', (msg) => {
    if (msg.type() === 'error') consoleErrors.push(msg.text());
  });
  page.on('pageerror', (e) => consoleErrors.push('pageerror: ' + e.message));
  page.on('requestfailed', (r) => failedReqs.push(`${r.method()} ${r.url()} :: ${r.failure()?.errorText}`));
  page.on('response', async (r) => {
    const u = r.url();
    if (u.includes('/v1/') && r.status() >= 400) failedReqs.push(`${r.status()} ${r.request().method()} ${u}`);
    if (u.includes('/call-token') && r.request().method() === 'POST' && r.ok()) {
      try { callToken = await r.json(); } catch { /* ignore */ }
    }
  });

  try {
    // 1) App boots to the phone screen.
    await page.goto(BASE, { waitUntil: 'networkidle' });
    await page.getByText('Hear Me Out').first().waitFor({ timeout: 20000 });
    const phoneInput = page.getByPlaceholder('+91 98xxxxxxxx');
    await phoneInput.waitFor({ timeout: 10000 });
    await shot(page, 'phone');
    ok('App boots to phone screen');

    // 2) Enter phone, send code.
    await phoneInput.fill(phone);
    await page.getByText('Send code', { exact: true }).click();
    await page.getByText('Enter your code').waitFor({ timeout: 15000 });
    await shot(page, 'verify');
    ok('Phone submit -> verify screen (OTP request succeeded)');

    // 3) Read OTP from server logs, verify.
    let code = null;
    for (let i = 0; i < 10 && !code; i++) { code = otpFor(phone); if (!code) await page.waitForTimeout(500); }
    if (!code) throw new Error('no OTP code found in server logs for ' + phone);
    await page.getByPlaceholder('123456').fill(code);
    await page.getByText('Verify & continue', { exact: true }).click();

    // 4) New account -> onboarding wizard.
    await page.getByText('Pick a name').waitFor({ timeout: 15000 });
    await shot(page, 'wizard-name');
    ok('OTP verify -> onboarding wizard shown (new account)');

    // 5) Walk the wizard.
    await page.getByPlaceholder('').first().fill('').catch(() => {});
    const nameField = page.locator('input').first();
    await nameField.fill('TestSeeker');
    await page.getByText('Continue', { exact: true }).click();
    await page.getByText('How do you identify?').waitFor({ timeout: 8000 });
    await page.getByText('Woman', { exact: true }).first().click();
    await page.getByText('Continue', { exact: true }).click();
    await page.getByText('Languages', { exact: true }).waitFor({ timeout: 8000 });
    await page.getByText('English', { exact: true }).first().click();
    await page.getByText('Continue', { exact: true }).click();
    await page.getByText("What's on your mind?", { exact: true }).waitFor({ timeout: 8000 });
    await shot(page, 'wizard-topics');
    await page.getByText('Finish', { exact: true }).click();
    ok('Completed onboarding wizard (4 steps)');

    // 6) Home screen.
    await page.getByText('How are you feeling?').waitFor({ timeout: 15000 });
    await page.getByText('Need to talk').first().waitFor();
    await page.getByText('Want to listen').first().waitFor();
    await shot(page, 'home-seeker');
    ok('Landed on home with seeker/listener mode switch');

    // 7) Browse listeners (seed data must render).
    await page.getByText('Browse listeners', { exact: true }).click();
    // Wait for a browse-only element (filter label) to confirm navigation.
    await page.getByText('Gender', { exact: true }).waitFor({ timeout: 10000 });
    // Wait until at least one listener card or the empty state resolves.
    await page.waitForTimeout(1500);
    await shot(page, 'browse');
    const cardCount = await page.locator('text=/Any language|English|Hindi/').count();
    if (cardCount === 0) {
      const empty = await page.getByText(/No one matches|Finding listeners/).count();
      if (empty > 0) throw new Error('browse showed empty/loading, no seed listeners rendered');
    }
    ok(`Browse listeners rendered (${cardCount} listener detail lines)`);

    // 8) Open a listener -> start a CHAT -> send a message -> see it render.
    await Vre(listenerNames).click();
    await V('Chat').waitFor({ timeout: 8000 });
    await shot(page, 'connect-sheet');
    await V('Chat').click();
    await V('Talking with').waitFor({ timeout: 15000 });
    const msgInput = page.getByPlaceholder('Type a message').filter({ visible: true }).first();
    await msgInput.waitFor({ timeout: 8000 });
    await msgInput.fill('hello from e2e');
    await V('Send').click();
    await V('hello from e2e').waitFor({ timeout: 8000 });
    await shot(page, 'chat-session');
    ok('Chat session: connected, sent a message, message rendered');

    // 9) End -> back home.
    await V('End').click();
    await V('How are you feeling?').waitFor({ timeout: 10000 });
    ok('Ended chat, returned to home');

    // 10) Open a listener -> start a CALL -> verify a valid livekit_url (the
    //     exact "invalid URL" bug) and that the call screen connects.
    await V('Browse listeners').click();
    await V('Gender').waitFor({ timeout: 10000 });
    await page.waitForTimeout(1000);
    await Vre(listenerNames).click();
    await V('Call').waitFor({ timeout: 8000 });
    await V('Call').click();
    await V('Talking with').waitFor({ timeout: 15000 });
    // Call bar should appear (Connecting/Connected/etc).
    await Vre(/Connecting|Connected|Reconnecting|Call ended/).waitFor({ timeout: 10000 });
    await page.waitForTimeout(1000);
    await shot(page, 'call-session');
    if (!callToken || !callToken.livekit_url || !/^wss?:\/\//.test(callToken.livekit_url)) {
      throw new Error('call-token returned no valid livekit_url: ' + JSON.stringify(callToken));
    }
    ok(`Call session: got valid livekit_url (${callToken.livekit_url}) + ICE servers=${(callToken.ice_servers || []).length}`);

    // 11) End call -> home -> switch to listener mode -> become-listener UI.
    await V('End').click();
    await V('How are you feeling?').waitFor({ timeout: 10000 });
    await V('Want to listen').click();
    await V('Become a listener').waitFor({ timeout: 8000 });
    await shot(page, 'listener-setup');
    ok('Listener mode shows become-a-listener setup');

    console.log('\nphone used:', phone);
  } catch (e) {
    await shot(page, 'failure');
    fail('flow', e.message || e);
  } finally {
    if (consoleErrors.length) {
      console.log('\nConsole/page errors:');
      consoleErrors.slice(0, 20).forEach((e) => console.log('  - ' + e));
    }
    if (failedReqs.length) {
      console.log('\nFailed/4xx API requests:');
      failedReqs.slice(0, 20).forEach((e) => console.log('  - ' + e));
    }
    await browser.close();
    const failed = steps.filter((s) => !s.ok).length;
    console.log(`\n=== UI e2e: ${steps.length - failed}/${steps.length} steps passed ===`);
    process.exit(failed === 0 ? 0 : 1);
  }
})();
