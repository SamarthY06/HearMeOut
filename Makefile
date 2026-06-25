# Hear Me Out - developer tasks
# Go cache is kept inside the workspace so it works in restricted sandboxes.
export GOPATH    := $(CURDIR)/.tools/gopath
export GOMODCACHE:= $(CURDIR)/.tools/gopath/pkg/mod
export GOCACHE   := $(CURDIR)/.tools/gocache
export GOSUMDB   := off
export GOTOOLCHAIN := local
export PATH      := /opt/homebrew/bin:$(PATH)

DATABASE_URL ?= postgres://hmo:hmo@localhost:5432/hearmeout?sslmode=disable

.PHONY: dev down logs tidy build test cover lint migrate-up migrate-down seed seed-clear admin admin-build analysis-test sim ui-test ui-test-setup

dev: ## bring up the full local stack
	docker compose up -d --build

down:
	docker compose down

logs:
	docker compose logs -f server

tidy:
	go mod tidy

build:
	go build ./...

test:
	go test ./... -race -count=1

cover:
	go test ./... -coverprofile=coverage.out && go tool cover -func=coverage.out | tail -1

lint:
	go vet ./...

migrate-up:
	migrate -path db/migrations -database "$(DATABASE_URL)" up

migrate-down:
	migrate -path db/migrations -database "$(DATABASE_URL)" down 1

seed: ## create/update dummy verified listeners (test data)
	docker compose exec -T server /seed

seed-clear: ## remove the dummy listeners
	docker compose exec -T server /seed -clear

admin: ## run the admin + safety dashboard (http://localhost:5174)
	cd apps/admin && npm install && npm run dev

admin-build: ## typecheck + production build of the admin dashboard
	cd apps/admin && npm install && npm run build

analysis-test: ## run the analysis-plane (transcription) python tests
	cd services/analysis && python3 -m venv .venv && .venv/bin/pip -q install httpx pytest && .venv/bin/python -m pytest -q

sim: ## post a dummy call transcript (vars: SESSION= SEEKER= LISTENER= TOKEN=)
	cd services/analysis && python3 -m venv .venv && .venv/bin/pip -q install "httpx>=0.27,<0.29" && \
		.venv/bin/python -m app.simulate --session $(SESSION) --seeker $(SEEKER) --listener $(LISTENER) --token $(TOKEN)

ui-test-setup: ## install the headless-browser UI test deps (run once)
	cd apps/mobile/e2e && npm install && npx playwright install chromium

ui-test: ## drive the REAL app UI in a headless browser against the running backend
	bash apps/mobile/e2e/ui-test.sh
