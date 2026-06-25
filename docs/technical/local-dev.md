# Local Dev: docker-compose, Makefile, commands - exact

Brings up the full three-plane stack locally with prod parity.

## docker-compose.yml
```yaml
services:
  postgres:
    image: postgres:16
    environment:
      POSTGRES_USER: hmo
      POSTGRES_PASSWORD: hmo
      POSTGRES_DB: hearmeout
    ports: ["5432:5432"]
    volumes: ["pgdata:/var/lib/postgresql/data"]

  pgbouncer:
    image: bitnami/pgbouncer:latest
    environment:
      POSTGRESQL_HOST: postgres
      POSTGRESQL_USERNAME: hmo
      POSTGRESQL_PASSWORD: hmo
      PGBOUNCER_DATABASE: hearmeout
      PGBOUNCER_POOL_MODE: transaction
    ports: ["6432:6432"]
    depends_on: [postgres]

  redis:
    image: redis:7.4
    ports: ["6379:6379"]

  centrifugo:
    image: centrifugo/centrifugo:v5
    command: centrifugo -c /centrifugo/config.json
    volumes: ["./infra/centrifugo/config.json:/centrifugo/config.json:ro"]
    environment:
      CENTRIFUGO_TOKEN_HMAC: devsecret
      CENTRIFUGO_API_KEY: devapikey
    ports: ["8000:8000"]
    depends_on: [redis]

  livekit:
    image: livekit/livekit-server:v1
    command: --config /livekit.yaml
    network_mode: host                 # UDP/host networking parity with prod
    volumes: ["./infra/livekit/livekit.yaml:/livekit.yaml:ro"]
    depends_on: [redis]

  coturn:
    image: coturn/coturn:4.6
    network_mode: host                 # needs wide UDP range + public IP behavior
    volumes: ["./infra/coturn/turnserver.conf:/etc/coturn/turnserver.conf:ro"]

  server:
    build: ./services/server
    env_file: ./services/server/.env
    ports: ["8080:8080"]
    depends_on: [pgbouncer, redis, centrifugo, livekit, coturn]

  prometheus:
    image: prom/prometheus
    volumes: ["./infra/observability/prometheus.yml:/etc/prometheus/prometheus.yml:ro"]
    ports: ["9090:9090"]
  grafana:
    image: grafana/grafana
    ports: ["3001:3000"]
  loki:
    image: grafana/loki
    ports: ["3100:3100"]

volumes:
  pgdata:
```
Note: `network_mode: host` for livekit/coturn works on Linux. On macOS dev, run them with explicit UDP port mappings or via a Linux VM; document both in the repo README.

## Makefile (top-level)
```make
.PHONY: dev down logs migrate sqlc proto test lint seed

dev:            ## bring up the full stack
	docker compose up -d --build

down:
	docker compose down

logs:
	docker compose logs -f server

migrate:        ## run DB migrations
	migrate -path db/migrations -database "$(DATABASE_URL)" up

sqlc:           ## regenerate type-safe queries
	sqlc generate -f db/sqlc.yaml

proto:          ## regenerate gRPC + connect clients (Go + TS)
	buf generate

test:
	cd services/server && go test ./...

lint:
	golangci-lint run ./services/server/...
	cd apps/mobile && pnpm lint

seed:           ## seed dev listeners
	go run ./services/server/cmd/seed
```

## services/server/.env (dev example)
```env
HTTP_ADDR=:8080
DATABASE_URL=postgres://hmo:hmo@pgbouncer:6432/hearmeout?sslmode=disable
REDIS_ADDR=redis:6379
JWT_SIGNING_KEY=devsigningkey
PHONE_HMAC_SECRET=devhmacsecret
CENTRIFUGO_API_URL=http://centrifugo:8000/api
CENTRIFUGO_API_KEY=devapikey
CENTRIFUGO_TOKEN_HMAC=devsecret
LIVEKIT_URL=ws://livekit:7880
LIVEKIT_API_KEY=devkey
LIVEKIT_API_SECRET=devsecret
TURN_SHARED_SECRET=devturnsecret
TURN_HOST=turn.localhost
SMS_PROVIDER=mock        # mock prints OTP to logs in dev
FCM_CREDENTIALS_FILE=
```

## First-run commands
```bash
make dev                 # start everything
make migrate             # apply schema
make seed                # create a few verified listeners
make logs                # watch server logs (mock SMS prints the OTP)
# mobile
cd apps/mobile && pnpm install && pnpm expo run:ios   # or run:android (dev client)
```

## Mobile build note
Native modules (LiveKit WebRTC, callkeep, VoIP push) require a custom dev client / EAS build - NOT Expo Go. Use `expo run:ios` / `expo run:android` locally and EAS for distributable builds.
