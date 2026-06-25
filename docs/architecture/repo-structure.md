# Repository Structure & Conventions

## Strategy decisions
- Single monorepo: atomic cross-cutting changes (API contract + mobile client together), one CI, shared tooling.
- Backend = modular monolith now, microservices-ready later: one deployable Go binary with strict internal module boundaries.
- Infra-as-code lives in the same repo so environments and app versions stay in lockstep.
- Tooling: Go workspaces (`go.work`) for backend + libs; pnpm for the mobile app (and future admin web); top-level `Makefile` for tasks.

## Top-level layout
```text
hearmeout/
  apps/
    mobile/                 # Expo React Native app (Seeker + Listener)
    admin/                  # Phase 2: moderation/verification web (Next.js)
  services/
    server/                 # Go modular monolith (the one deployable backend)
  libs/                     # shared Go packages (imported by services/*)
  db/                       # migrations + sqlc queries (single source of truth)
  infra/                    # IaC + runtime configs for self-hosted components
  proto/                    # Protobuf contracts (Connect-Go: gRPC + HTTP)
  deploy/                   # CI/CD pipelines, release + ops scripts
  docs/                     # this documentation
  .github/workflows/        # GitHub Actions
  go.work                   # Go workspace (services + libs)
  pnpm-workspace.yaml       # JS workspace (apps/*)
  Makefile                  # make dev / test / lint / migrate / deploy
  docker-compose.yml        # local full stack: server, centrifugo, livekit, coturn, redis, pg
  README.md
```

## Backend: services/server (modular monolith)
```text
services/server/
  cmd/
    server/main.go          # single entrypoint wiring all modules
    # later: cmd/matching/main.go to extract a module into its own service
  internal/
    auth/                   # OTP request/verify, JWT issue/refresh, anonymous identity
    profiles/               # alias, languages, topics
    listeners/              # listener catalog, availability, ratings
    sessions/               # session lifecycle + state machine
    matching/               # presence + candidate ranking + ring/timeout
    calls/                  # LiveKit room + relay-only token + TURN cred minting
    reports/                # reporting/blocking
    verification/           # listener verification workflow
    moderation/             # chat moderation + crisis keyword detection
  internal/platform/        # cross-cutting, no domain logic
    config/  httpserver/  db/  redis/  jwt/  events/  livekit/  push/  sms/  observability/
  Dockerfile
```
Module rules: modules talk via Go interfaces, never reach into each other's internals; `platform/*` holds no domain logic; cross-module calls go through exported service interfaces (so extraction = swap an in-process call for an RPC client).

## Shared libs and DB
```text
libs/
  apperr/        # typed errors -> HTTP/gRPC mapping
  validation/    # input validation helpers
  ids/           # uuid + alias generation
  contracts/     # shared DTOs / event payload types
db/
  migrations/    # numbered, forward-only (golang-migrate)
  queries/       # .sql for sqlc -> generated Go
  sqlc.yaml
```

## Mobile app: apps/mobile (Expo Router)
```text
apps/mobile/
  app/                      # expo-router routes (file-based)
    (auth)/   (seeker)/   (listener)/   session/[id]/   _layout.tsx
  src/
    api/        # typed API client (generated) + hooks
    features/   # chat/  call/  presence/  auth/  matching/
    components/ # shared UI
    lib/        # livekit, centrifugo, secure storage, jwt, push
    store/      # Zustand stores
    theme/
  app.config.ts             # env-driven (dev/staging/prod), dev client
  eas.json                  # EAS build/submit profiles
  package.json
```

## Infra and deploy
```text
infra/
  terraform/   modules/  envs/dev/  envs/staging/  envs/prod/
  centrifugo/config.json    # channels, JWT, Redis broker
  livekit/livekit.yaml      # SFU config, relay-only / TURN
  coturn/turnserver.conf    # forced-relay TURN
  docker/                   # per-service Dockerfiles + prod compose
  k8s/                      # Phase 3 manifests/Helm
deploy/
  scripts/                  # migrate, seed, backup/restore, rotate-secrets
  release/                  # versioning, changelog
```

## Conventions
- Branching: trunk-based; short-lived feature branches; PR + CI required; protected `main`; release tags `vMAJOR.MINOR.PATCH`.
- Commits: Conventional Commits (feat/fix/chore/...) -> automated changelog.
- Config: 12-factor, env-only secrets (none in repo); `.env.example` per app/service; real secrets via Cloudflare/SSM/Vault.
- Contracts: Protobuf is the source of truth -> generate the mobile API client.
- Testing: Go unit tests beside code; integration tests with ephemeral Postgres/Redis (testcontainers); mobile via Jest + RN Testing Library; minimal e2e (Detox) for the auth->call happy path.
- CI quality gates: lint (golangci-lint, eslint), typecheck, tests, vuln scan, build images.
- Code ownership: `CODEOWNERS` per top-level dir.

## CI/CD pipelines (.github/workflows)
- ci.yml: lint + typecheck + unit/integration tests on every PR (path-filtered: backend vs mobile).
- build-backend.yml: build + scan + push server image on merge to main.
- deploy.yml: Terraform plan/apply (manual approve for prod) + rolling/blue-green deploy + DB migrations.
- mobile.yml: EAS build (preview on PR, production on tag) + submit.
