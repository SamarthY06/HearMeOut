# M0 - Foundations

## Objective
Stand up the skeleton - monorepo, infrastructure, CI/CD, observability, and local dev - so every later milestone has a place to land and a deploy path. No product features yet; this is the ground everything stands on.

## Why it matters
Getting the structure, deploy pipeline, and observability right first avoids costly rework and "works on my machine" later. Every milestone after this assumes M0 exists.

## Dependencies
- Cloud provider account (India region), Cloudflare account, domain, GitHub repo. (M0 sets these up.)

## Scope
In: repo scaffold, IaC baseline, container stack, CI skeleton, observability, config/secrets, health endpoints.
Out: any auth/domain/calling logic (those are M1+).

## Task breakdown
1. Monorepo scaffold per repo-structure doc: `apps/`, `services/server`, `libs/`, `db/`, `infra/`, `proto/`, `deploy/`, `docs/`, plus `go.work`, `pnpm-workspace.yaml`, `Makefile`, root `README`.
2. Go server skeleton: `cmd/server/main.go`, `internal/platform/{config,httpserver,observability}`, `/healthz` + `/readyz` endpoints, structured JSON logging.
3. `docker-compose.yml` with: server, postgres, redis, centrifugo, livekit, coturn, plus Prometheus, Grafana, Loki, OTel collector.
4. Terraform baseline (`infra/terraform`): provider (DO/AWS ap-south-1), VPC/network, 2 VMs (app + media), managed Postgres + Redis, Cloudflare zone/DNS, R2 bucket, secrets store. Environments dev/staging/prod.
5. CI skeleton (`.github/workflows/ci.yml`): path-filtered lint + typecheck + test for backend and mobile; build placeholder images.
6. Config & secrets: 12-factor config loader, `.env.example` per service, secret wiring (no secrets in repo).
7. Observability baseline: Prometheus scrape config, Grafana datasources + a starter dashboard, Loki log shipping, OTel tracing scaffold.

## Technical design notes
- Keep the server import graph clean from day one: domain modules under `internal/<module>`, cross-cutting under `internal/platform` with zero domain logic.
- docker-compose mirrors prod topology (three planes) for parity.
- Media plane (LiveKit/coturn) configured with host networking even locally to mirror prod UDP behavior.

## Deliverables
- A running empty stack locally (`make dev`).
- A deployable staging environment via `terraform apply`.
- Green CI on a trivial PR.
- Grafana showing server metrics + logs.

## Exit criteria
- `make dev` brings up all containers healthy.
- CI passes on a no-op PR.
- `/healthz` and `/readyz` respond; metrics and logs visible in Grafana/Loki.
- `terraform apply` provisions staging successfully.

## Risks
- Media-plane networking (UDP/host networking) is fiddly - validate early.
- Terraform/cloud quotas - confirm region capacity in ap-south-1.
