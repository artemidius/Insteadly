BIN      := bin/insteadly
VERSION  ?= dev

.PHONY: build build-go web web-build web-e2e run test test-postgres test-backup-restore live-test live-test-giggy live-test-deepseek live-test-m0 live-test-m0-phone live-test-m1 live-test-m1-phone lint fmt check-deps verify cover clean clean-data

# Release build: the real SPA is embedded. Requires Node/npm.
build: web-build
	CGO_ENABLED=0 go build -tags webembed -trimpath -ldflags "-X main.version=$(VERSION)" -o $(BIN) ./cmd/insteadly

# Backend-only build (no Node, placeholder SPA). Used by verify/CI lint+test.
build-go:
	CGO_ENABLED=0 go build -trimpath -ldflags "-X main.version=$(VERSION)" -o $(BIN) ./cmd/insteadly

# Frontend: install, typecheck/build the bundle, and run Vitest.
web:
	cd web && npm ci && npm run build && npm test

web-build:
	cd web && npm ci && npm run build

# Browser/accessibility checks against the embedded binary. The Playwright chromium
# browser is a one-time local install: (cd web && npx playwright install chromium).
web-e2e: build
	cd web && npm run test:e2e

run:
	go run ./cmd/insteadly

test:
	go test -race -count=1 ./...

# Postgres-gated tests (testcontainers). Requires Docker; NOT part of verify.
test-postgres:
	CGO_ENABLED=0 go test -tags postgres -count=1 ./...

# Stage 5B local restore drill: Docker/testcontainers dump -> fresh target -> verify.
# Synthetic local containers/credentials only; requires Docker; NOT part of verify.
test-backup-restore:
	CGO_ENABLED=0 go test -tags backuprestore -count=1 ./internal/ops/backuprestore/...

live-test:
	go test -tags live -count=1 -run TestLiveCall -v ./internal/app

live-test-giggy:
	go test -tags live -count=1 -run '^TestLiveGiggy$$' -v ./internal/app

live-test-deepseek:
	go test -tags live -count=1 -run '^TestLiveDeepSeek$$' -v ./internal/app

live-test-m0:
	go test -tags live -count=1 -run '^TestLiveM0NoPhone$$' -v ./internal/app

live-test-m0-phone:
	go test -tags live -count=1 -run '^TestLiveM0Phone$$' -v ./internal/app

live-test-m1:
	go test -tags live -count=1 -run '^TestLiveM1NoPhone$$' -v ./internal/app

live-test-m1-phone:
	go test -tags live -count=1 -run '^TestLiveM1Phone$$' -v ./internal/app

cover:
	go test -race -count=1 -coverprofile=coverage.out ./...
	go tool cover -func=coverage.out | tail -n 1

verify: lint test check-deps build-go

lint:
	@test -z "$$(gofmt -l .)" || (echo "gofmt needed:"; gofmt -l .; exit 1)
	go vet ./...
	@if command -v golangci-lint >/dev/null 2>&1; then golangci-lint run ./...; \
	else echo "golangci-lint not installed — skipped (optional: brew install golangci-lint)"; fi

check-deps:
	@if go list -deps ./internal/core/... | grep -q 'insteadly/internal/adapters'; then \
		echo "FAIL: internal/core imports an adapter — hexagon violated"; exit 1; \
	else echo "OK: core imports no adapters"; fi

fmt:
	gofmt -w .

clean:
	rm -rf bin web/dist

clean-data:
	rm -rf data
