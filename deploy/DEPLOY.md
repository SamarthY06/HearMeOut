# HearMeOut — VM deployment runbook

Single-VM Docker deployment. Public surface is **only** `api.<domain>` (via
Caddy, auto-HTTPS). The **admin console is never public** — you reach it through
an SSH tunnel from your laptop.

```
Internet ──443──> Caddy ──> server:8080            (api.<domain>, /v1/admin/* DENIED)
                       └──> centrifugo:8000         (/connection/* websocket)

You (laptop) ──SSH tunnel──> VM 127.0.0.1:8080      (admin API)
                          └─> VM 127.0.0.1:9000      (MinIO, selfie images)
```

## 0. Prereqs
- A VM (Ubuntu 22.04+, **≥ 8 GB RAM**, 2+ vCPU, 40 GB disk). Docker + compose plugin installed.
- Domain on Cloudflare DNS. LiveKit Cloud project. Razorpay account.

## 1. DNS (Cloudflare)
Add one record (proxy **OFF / "DNS only"** so Caddy can get a Let's Encrypt cert):
- `A` · `api` · `<VM_PUBLIC_IP>`
- (optional) `A` · `@` · `<VM_PUBLIC_IP>` for the apex redirect.

> If you keep Cloudflare proxy ON (orange cloud), set SSL/TLS mode to **Full
> (strict)** and use Cloudflare Origin certs, or just leave `api` as DNS-only.

## 2. Get the code + secrets onto the VM
```bash
git clone https://github.com/SamarthY06/HearMeOut.git && cd HearMeOut/deploy
cp .env.production.example .env.production
# Fill every blank. Generate secrets with:  openssl rand -hex 32
#                CONVERSATION_ENCRYPTION_KEY:  openssl rand -base64 32
nano .env.production
# (optional) FCM push:
mkdir -p secrets && cp /path/to/fcm-service-account.json secrets/fcm.json
```

## 3. Bring it up
```bash
cd deploy
# Build + start core services
docker compose --env-file .env.production -f docker-compose.prod.yml up -d --build

# Run DB migrations (one-shot)
docker compose --env-file .env.production -f docker-compose.prod.yml run --rm migrate

# Pull the moderation model into Ollama (once)
docker compose --env-file .env.production -f docker-compose.prod.yml exec ollama \
  ollama pull qwen2.5:3b-instruct

# (optional) AI companion agent — needs AI_ENABLED=true + OpenAI Realtime
docker compose --env-file .env.production -f docker-compose.prod.yml --profile ai up -d agent
```
Verify: `curl https://api.<domain>/healthz` → `200`.

## 4. Razorpay webhook (live credit loop)
Dashboard → **Settings → Webhooks → Add**:
- URL: `https://api.<domain>/v1/webhooks/razorpay`
- Secret: the value of `RAZORPAY_WEBHOOK_SECRET` in `.env.production`
- Active event: **`payment.captured`** → Save.

## 5. Point the mobile app at prod
Build the app with:
```
EXPO_PUBLIC_API_URL=https://api.<domain>
EXPO_PUBLIC_CENTRIFUGO_URL=wss://api.<domain>/connection/websocket
```

## 6. Admin console (SSH tunnel — never public)
From your laptop:
```bash
# Forward the admin API (8080) and MinIO/selfie images (9000) over SSH.
ssh -L 8080:localhost:8080 -L 9000:localhost:9000 user@<VM_PUBLIC_IP>
```
Then, in another laptop terminal:
```bash
cd HearMeOut/apps/admin
npm install && npm run dev      # opens http://localhost:5174
```
The admin dev server **proxies `/v1` to `localhost:8080`** by default (its
`VITE_API_TARGET`), which is exactly your SSH tunnel — so no extra config and no
cross-origin call. Log in with `ADMIN_BOOTSTRAP_USER` / `ADMIN_BOOTSTRAP_PASSWORD`,
then **enable 2FA and change the password** immediately.

> In Cursor: "Remote-SSH: Connect to Host" → the VM, then the Ports panel →
> Forward 8080 and 9000. Same effect, GUI-driven.

## 7. UI end-to-end tests (on the VM)
See `apps/mobile/maestro/README.md`. Run the smoke suite on the VM's emulator
(the laptop is too weak). Start with `scenario_flow.yaml`, then the feature flows.

## Operations
- **Logs:** `docker compose --env-file .env.production -f docker-compose.prod.yml logs -f server`
- **DB backup:** `docker compose ... exec postgres pg_dump -U hmo hearmeout | gzip > backup_$(date +%F).sql.gz`
- **Update:** `git pull && docker compose --env-file .env.production -f docker-compose.prod.yml up -d --build` then run `migrate`.
- **Secrets rotation:** changing `PHONE_HMAC_SECRET` invalidates existing phone→hash lookups (users re-link); rotate others freely + restart.

## Security checklist
- [ ] `ENV=prod`, `DEV_ENDPOINTS_ENABLED=false` (default here).
- [ ] All `*_KEY`/`*_SECRET`/passwords changed from the examples.
- [ ] `/v1/admin/*` returns 404 publicly: `curl -i https://api.<domain>/v1/admin/stats`.
- [ ] Server + MinIO bound to `127.0.0.1` on the VM (compose does this).
- [ ] VM firewall: allow only 22, 80, 443. (`ufw allow 22,80,443/tcp`)
- [ ] Admin 2FA enabled after first login.
