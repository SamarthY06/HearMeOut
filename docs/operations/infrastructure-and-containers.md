# Infrastructure & Containers

## Containerization
- Everything containerized: multi-stage builds, distroless/minimal base images, non-root users, pinned versions, SBOM + image scan in CI.
- Local + MVP: `docker-compose.yml` runs the full stack (server, centrifugo, livekit, coturn, redis, postgres) for dev/prod parity.

## Orchestration
- Control plane (Go server + Centrifugo): managed Kubernetes (DOKS/EKS, ap-south-1) at scale - HPA autoscaling, PodDisruptionBudgets, rolling/blue-green deploys, secrets via SSM/Vault. At MVP these can run on a VM via docker-compose.
- Media plane (LiveKit + coturn): stays on dedicated VMs (or K8s with hostNetwork). Reason: they need wide UDP port ranges and public IPs; host networking avoids NAT-in-NAT and port-mapping pain. This is a deliberate split.

## Environments
- dev (local docker-compose), staging, prod - isolated via Terraform workspaces/dirs.
- Immutable, versioned image deploys tied to git tags.

## Infrastructure as code
- Terraform for all infra: VPC/network, VMs (app + media), managed Postgres + Redis, Cloudflare zone/DNS/WAF, R2 buckets, DNS records, secrets store.
- `infra/terraform/envs/{dev,staging,prod}` with shared `modules/`.

## Region & networking
- Single region: India (DigitalOcean Bangalore / AWS Mumbai / E2E Networks) for lowest RTT.
- Cloudflare in front: TLS termination, CDN, WAF, DDoS, hides origin IPs; R2 for object storage (zero egress).
- coturn/LiveKit need public IPs and open UDP ranges; firewall rules scoped accordingly.

## Observability
- Metrics: Prometheus + Grafana (self-host). Logs: Loki (structured JSON). Tracing: OpenTelemetry across server -> Centrifugo -> LiveKit.
- Golden signals + domain SLOs: OTP success rate, match time, call setup time, call MOS/drops, WS reconnects.
- Alerts on error rate, queue depth, LiveKit node load, Redis memory, Postgres connections, ICE failure rate.

## Backups & DR
- Postgres: automated backups + point-in-time recovery; tested restore runbook.
- Redis: persistence/replica as needed (most data is ephemeral by design).
- Documented runbooks for node failure, region degradation, and provider outage.
