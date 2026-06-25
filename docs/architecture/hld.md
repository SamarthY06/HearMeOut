# High-Level Design (HLD)

## Goal and principles
A native mobile app where a Seeker anonymously chats and voice-calls a verified Listener, same-day. Both are anonymous to each other.

Design priorities (in order): anonymity/privacy -> low latency for India -> low hosting cost -> horizontal scalability -> developer velocity.

Principles:
- Anonymity by construction: clients never receive PII; even peers' IPs are hidden (all media relayed, never P2P).
- India-first single-region deployment (lowest latency + cost). Add regions only when demand requires.
- Self-host open-source for expensive real-time paths (WebRTC, chat); use managed services only where ops risk is high (Postgres).
- Stateless, horizontally scalable services behind a load balancer; all session/presence state in Redis.
- Privacy-as-cost-saving: messages are ephemeral (short TTL), so we store almost nothing - cheaper and safer.

## System context
```mermaid
flowchart TB
    subgraph clients [Clients]
        SeekerApp[Seeker mobile app]
        ListenerApp[Listener mobile app]
        AdminWeb[Admin/moderation web]
    end
    CF[Cloudflare edge: TLS, CDN, WAF, R2]
    subgraph india [India region VPC]
        LB[Load balancer]
        SERVER[Go server - modular monolith]
        CENT[Centrifugo - chat/presence/signaling]
        LK[LiveKit SFU]
        TURN[coturn forced relay]
        REDIS[(Redis)]
        PG[(PostgreSQL + PgBouncer)]
        OBS[Prometheus/Grafana/Loki]
    end
    SMS[MSG91/Twilio OTP]
    PUSH[FCM + APNs]
    clients --> CF --> LB
    LB --> SERVER
    LB --> CENT
    clients -. WSS .-> CENT
    clients -. SRTP relay .-> TURN --> LK
    SERVER --> REDIS
    SERVER --> PG
    SERVER --> SMS
    SERVER --> PUSH
    SERVER --> LK
    CENT --> REDIS
    SERVER --> OBS
```

## Component responsibilities
- Cloudflare: TLS at edge, static caching, WAF/rate-limit/DDoS, R2 storage, hides origin IPs.
- Load balancer: routes to stateless services; health-checked.
- Go server (modular monolith): auth/OTP, profiles, listener catalog, session lifecycle, matching/dispatch, call token + TURN credential minting, reports, verification, moderation, push orchestration.
- Centrifugo: persistent WebSocket layer for chat, presence, and session signaling (request/accept/ring). JWT-authenticated channels.
- LiveKit SFU + coturn: WebRTC audio rooms; forced relay so neither peer learns the other's IP. Audio-only to minimize bandwidth/cost.
- Redis: presence sets, matching queues, ephemeral messages (TTL), rate limiters, async job streams.
- PostgreSQL: durable but minimal data (accounts hashed, listener profiles, session metadata, reports, verification). No long-term message storage.

## Three planes
The system is split into three independently scalable planes from day one (even though the control plane is a single binary):
- Control plane: the Go server (REST/gRPC). Stateless, scales horizontally.
- Signaling/chat plane: Centrifugo + Redis. Scales by adding nodes sharing the Redis broker.
- Media plane: LiveKit + coturn. Scales by adding media nodes; runs on dedicated VMs.

## Deployment topology (MVP)
- VM-1 (app): Go server + Centrifugo (Docker Compose).
- VM-2 (media): LiveKit + coturn (public UDP ports, more CPU/bandwidth).
- Managed Postgres (small) + managed Redis (small).
- Cloudflare free tier in front; R2 for storage.

Scale path: stateless services -> add replicas behind LB; Centrifugo -> N nodes on Redis broker; LiveKit -> multiple nodes with load-aware placement; Postgres -> read replicas + partitioning.

## Cost model (order-of-magnitude monthly, MVP, India region)
- 2 small/medium VMs: ~$30-60.
- Managed Postgres + Redis (small): ~$25-40 (or self-host to cut cost at higher ops risk).
- Cloudflare: $0 (free) + R2 pennies.
- SMS OTP: variable (the main marginal cost) - rate-limit aggressively. FCM/APNs: free.
- Total infra at MVP: roughly $60-120/month + SMS usage. Managed SaaS chat/video would be multiples of this at scale - this is the cost win.
