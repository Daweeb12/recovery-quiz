# Recovery Quiz App (Go + AWS Lambda + S3 + React/TypeScript)

An adaptive **Training, Sleep, Feelings & Stress Recovery Check-In** web application deployed on **AWS Lambda** (`provided.al2023`) with **Amazon S3** storage, **AWS Secrets Manager** for AES-256-GCM payload encryption, a **React + TypeScript** frontend embedded into the Go binary, and **Terraform + Makefile** automation.


## Architecture

- **Adaptive DAG Quiz (`internal/quiz`)**:
  - 8 core independent questions across **Training, Sleep, Feelings, and Stress** plus 3 conditional follow-up nodes (**11 questions total** in the DAG).
  - Example branch: *"Did you do a workout today?"* → **Yes** asks *"How would you rate your workout from 1–10?"* before rejoining *"How long did you sleep last night?"*; **No** skips directly to sleep duration.
  - Normalized **0–100 Recovery Score** with tier classification and per-pillar breakdowns.
- **Generic Encrypted Object Storage (`internal/storage`)**:
  - `ObjectStorer` interface (`Upload`, `Download`, `Delete`, `List`) implemented by `S3ObjectStorer`, `LocalObjectStorer`, and `MemoryObjectStorer`.
  - `EncryptedObjectStorer` decorator applies transparent **AES-256-GCM** encryption/decryption using keys loaded from **AWS Secrets Manager** (`SecretsManagerProvider`).
  - `ResultRepository` stores completed quiz results under `users/{userId}/results/{timestamp}_{id}.json`.
- **Client-Side Draft Persistence (`web/`)**:
  - React + TypeScript (Vite) frontend persists mid-session answers in `localStorage` (avoiding mid-quiz S3 writes) and fetches/displays each user's previous check-ins from S3.
- **Centralized Errors (`internal/errors.go`)**:
  - All sentinel domain, storage, crypto, and API errors live in `internal/errors.go`.

## Quick Start (Local)

```bash
# Install frontend deps, build UI, and run full Go test suite
make test

# Start local server on http://localhost:8080 (stores results in ./data)
make dev
```

Optional local encryption:
```bash
LOCAL_ENCRYPTION_KEY="my-local-dev-passphrase" make dev
```

## Deploying to AWS (Terraform)

```bash
# Build React+TS bundle + Go Linux Lambda binary (build/function.zip)
make build-lambda

# Provision S3 bucket, Secrets Manager key, IAM role, Lambda, and API Gateway HTTP API
make tf-init
make tf-apply
```
