# Recovery Quiz App (Go + AWS Lambda + S3 + React/TypeScript)

An adaptive **Training, Sleep, Feelings & Stress Recovery Check-In** web application deployed on **AWS Lambda** (`provided.al2023`) with **Amazon S3** storage, **AWS Secrets Manager** for AES-256-GCM payload encryption, a **React + TypeScript** frontend, and **Terraform + Makefile** automation.


## Architecture

- **Adaptive DAG Quiz (`internal/quiz`)**:
  - Questions, branching edges, score tiers, and recovery suggestions are configured in `internal/quiz/quiz.yaml` (embedded by default, or overridden via `QUIZ_YAML_PATH` / `--quiz-yaml`).
  - 8 core independent questions across **Training, Sleep, Feelings, and Stress** plus 3 conditional follow-up nodes (**11 questions total** in the DAG).
  - Example branch: *"Did you do a workout today?"* → **Yes** asks *"How would you rate your workout from 1–10?"* before rejoining *"How long did you sleep last night?"*; **No** skips directly to sleep duration.
  - Normalized **0–100 Recovery Score** with tier classification, tailored suggestions, and per-pillar breakdowns.
- **Generic Encrypted Object Storage (`internal/storage`)**:
  - `ObjectStorer` interface (`Upload`, `Download`, `Delete`, `List`) implemented by `S3ObjectStorer` (AWS), `LocalObjectStorer` (local filesystem), and `MemoryObjectStorer` (tests), each supporting optional transparent **AES-256-GCM** encryption/decryption (`*AESGCMEncryptor`, loaded from **AWS Secrets Manager** in AWS or `LOCAL_ENCRYPTION_KEY` locally).
  - `ResultRepository` stores completed quiz results under `users/{userId}/results/{timestamp}_{id}.json`.
- **Client-Side Draft Persistence (`web/`)**:
  - React + TypeScript (Vite) frontend persists mid-session answers in `localStorage` (avoiding mid-quiz S3 writes) and fetches/displays each user's previous check-ins from S3.
- **Centralized Errors (`internal/errors.go`)**:
  - All sentinel domain, storage, crypto, and API errors live in `internal/errors.go`.

## Quick Start (Local)

Local development stores quiz results directly on the local filesystem under `./data` (via `LocalObjectStorer`) — no AWS account or LocalStack setup required.

```bash
# Install frontend deps, build UI, and run full Go test suite
make test

# Start local API (http://localhost:8080) + Vite frontend (http://localhost:5173)
# Results are stored on the filesystem under ./data (override with DATA_DIR or --data-dir)
make dev
```

Optional local encryption:
```bash
LOCAL_ENCRYPTION_KEY="my-local-dev-passphrase" make dev
```

## Deploying to AWS (Terraform)

```bash
# Build Go Linux Lambda binary (build/function.zip)
make build-lambda

# Provision S3 bucket, Secrets Manager key, IAM role, Lambda, and API Gateway HTTP API
make tf-init
make tf-apply
```
