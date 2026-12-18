# AGENTS.md

Guidance for AI coding agents working in this repository.

## Project Overview

Recovery Quiz is an adaptive **Training, Sleep, Feelings & Stress Recovery Check-In** web application:
- **Backend**: Go (`go 1.26`), deployed as an AWS Lambda (`provided.al2023`, API Gateway HTTP API v2) with Amazon S3 storage and optional AES-256-GCM payload encryption via AWS Secrets Manager.
- **Local Dev**: `cmd/local` serves the exact same `api.Handler` over HTTP (`:8080`) and persists results to the **local filesystem** (`./data`) via `LocalObjectStorer` (no LocalStack/AWS required).
- **Frontend**: React + TypeScript (Vite) in `web/`, persisted draft state in `localStorage`, deployed separately (e.g., Vercel via `web/vercel.json`).

## Repository Layout

- `main.go` & `cmd/lambda/main.go` — AWS Lambda entrypoints.
- `cmd/local/main.go` — Local HTTP server entrypoint (flags + env vars).
- `internal/quiz/` — DAG quiz engine (`engine.go`), YAML schema/models (`models.go`), YAML loader (`questions.go`), and embedded quiz definition (`quiz.yaml`).
- `internal/storage/` — `ObjectStorer` interface + `ResultRepository` (`store.go`), `S3ObjectStorer` (`s3_object_storer.go`), `LocalObjectStorer` & `MemoryObjectStorer` (`local_object_storer.go`), `AESGCMEncryptor` (`crypto.go`), and Secrets Manager helper (`secrets.go`).
- `internal/api/` — Lambda / HTTP handler (`handler.go`) and tests (`handler_test.go`).
- `internal/errors.go` — Centralized sentinel errors across quiz, storage, crypto, and API.
- `web/` — React + TypeScript Vite frontend (`src/`, `package.json`, `eslint.config.js`).
- `scripts/dev.sh` — Runs local Go API + Vite dev server together (`make dev`).
- `terraform/` — Infrastructure as Code (kept untracked in git unless explicitly requested).

## Common Commands

```bash
# Run Go unit tests with race detector
go test -v -race ./...

# Lint Go (gofmt, go vet, golangci-lint)
make lint-go

# Lint & build frontend
cd web && npm run lint && npm run build

# Full test + lint
make lint
make test

# Start local API + frontend (filesystem storage in ./data)
make dev

# Build AWS Lambda zip (build/function.zip)
make build-lambda
```

## Coding Conventions

- **Idiomatic Go over Java-style abstractions**:
  - Do **not** introduce single-implementation interfaces, `*Provider` wrappers, or decorator structs unless there are genuinely multiple implementations or an external SDK boundary to mock.
  - Keep `ObjectStorer` (3 real implementations: S3, local disk, in-memory) and minimal AWS SDK consumer interfaces (`S3API`, `SecretsManagerAPI`) for unit testing.
  - Pass concrete types (`*storage.ResultRepository`, `*storage.AESGCMEncryptor`) directly.
- **YAML-driven quiz content**:
  - All questions, DAG edges, score tiers (`minScore`, `label`, `summary`), and recovery `suggestions` live in `internal/quiz/quiz.yaml` — do not hardcode quiz copy or tier suggestions in Go.
- **Centralized sentinel errors**:
  - Add new domain, storage, crypto, and API sentinel errors to `internal/errors.go` and match them with `errors.Is`.
- **Encryption**:
  - Application-level AES-256-GCM encryption is handled directly inside each `ObjectStorer` implementation via an optional `*AESGCMEncryptor` and the `isEncrypted ...bool` flag on `Upload` / `Download`.
- **Git hygiene**:
  - Do **not** commit `terraform/` files or build artifacts (`build/`, `data/`, `web/dist/`, `web/tsconfig.tsbuildinfo`) unless explicitly asked.
