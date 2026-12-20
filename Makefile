.PHONY: web web-dev db run test integration e2e e2e-kind cover eval lint build proto proto-lint proto-breaking

BUF = go tool -modfile=tools/go.mod buf

# The web app (React + shadcn/ui) builds into internal/web/static, which the Go
# program embeds. Commit the result: "go build" needs no Node.
web:
	cd web && npm ci && npm run build

# The app on http://localhost:5173, talking to a local "make run" on :8080.
web-dev:
	cd web && npm run dev

db:
	docker compose up -d postgres

run:
	set -a && . ./.env && set +a && go run ./cmd/rupi

test:
	go test ./...

# Starts a postgres:16-alpine container per package via Testcontainers (needs Docker).
integration:
	go test -tags integration -count=1 ./...

# Needs a running Postgres (make db). Telegram is replaced by a fake server.
e2e:
	RUPI_TEST_DATABASE_URL=postgres://rupi:rupi@localhost:5432/rupi?sslmode=disable go test -tags e2e -count=1 -v ./internal/e2e/

# The Phase 2 end-to-end scenarios against the chart on kind. Needs
# scripts/kind-up.sh and USE_FAKES=1 scripts/kind-deploy.sh rupi-dev first.
# The same scenarios run in process with "make integration".
e2e-kind:
	go test -tags kind -count=1 -v ./internal/e2e/stack

cover:
	go test -coverprofile=coverage.out ./internal/parser/... && go tool cover -func=coverage.out

eval:
	go run ./cmd/eval -v

lint:
	test -z "$$(gofmt -l .)"
	go vet ./...
	golangci-lint run ./...

build:
	go build -o bin/rupi ./cmd/rupi

# Regenerate gen/ from proto/ (buf and the protoc plugins are pinned in tools/go.mod).
proto:
	$(BUF) generate

proto-lint:
	$(BUF) lint

# Fails when a change breaks compatibility with main, e.g. renumbering a field.
proto-breaking:
	$(BUF) breaking --against '.git#branch=main'
