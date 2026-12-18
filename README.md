# Recovery Quiz App (Go + AWS Lambda + DynamoDB + React/TypeScript)

An adaptive **Training, Sleep, Feelings & Stress Recovery Check-In** web application deployed on **AWS Lambda** (`provided.al2023`) with **Amazon DynamoDB** storage, **AWS Secrets Manager** for AES-256-GCM payload encryption, a **React + TypeScript** frontend, and **Terraform + Makefile** automation.


## Architecture

- **Adaptive DAG Quiz (`internal/quiz`)**:
  - Questions, branching edges, score tiers, and recovery suggestions are configured in `internal/quiz/quiz.yaml` (embedded by default, or overridden via `QUIZ_YAML_PATH` / `--quiz-yaml`).
  - 8 core independent questions across **Training, Sleep, Feelings, and Stress** plus 3 conditional follow-up nodes (**11 questions total** in the DAG).
  - Example branch: *"Did you do a workout today?"* → **Yes** asks *"How would you rate your workout from 1–10?"* before rejoining *"How long did you sleep last night?"*; **No** skips directly to sleep duration.
  - Normalized **0–100 Recovery Score** with tier classification, tailored suggestions, and per-pillar breakdowns.
- **Encrypted DynamoDB Storage (`internal/storage`)**:
  - `ResultRepository` persists completed quiz results in **Amazon DynamoDB** (`PK: user_id`, `SK: result_sk = {timestamp}_{id}`), with optional transparent **AES-256-GCM** encryption of the binary `payload` attribute (`*AESGCMEncryptor`, loaded from **AWS Secrets Manager** in AWS or `LOCAL_ENCRYPTION_KEY` locally).
  - `cmd/local` targets **DynamoDB Local** (`http://localhost:8000`) by default and auto-creates the table (`recovery-quiz-local`) on startup.
- **Client-Side Draft Persistence (`web/`)**:
  - React + TypeScript (Vite) frontend persists mid-session answers in `localStorage` (avoiding mid-quiz database writes) and fetches/displays each user's previous check-ins from DynamoDB.
- **Centralized Errors (`internal/errors.go`)**:
  - All sentinel domain, storage, crypto, and API errors live in `internal/errors.go`.

## Quick Start (Local)

Local development runs against **DynamoDB Local** (default endpoint `http://localhost:8000`, table `recovery-quiz-local`, auto-created on startup).

```bash
# Install frontend deps, build UI, and run full Go test suite
make test

# Terminal 1: Start DynamoDB Local on :8000
make dev-db

# Terminal 2: Start local API (http://localhost:8080) + Vite frontend (http://localhost:5173)
make dev
```

Optional local encryption or custom endpoint/table:
```bash
LOCAL_ENCRYPTION_KEY="my-local-dev-passphrase" DYNAMODB_TABLE="recovery-quiz-local" make dev
```

To target AWS DynamoDB directly from `cmd/local`, clear `DYNAMODB_ENDPOINT`:
```bash
DYNAMODB_ENDPOINT="" DYNAMODB_TABLE="your-aws-table" make dev-api
```

## Deploying to AWS (Terraform)

```bash
# Build Go Linux Lambda binary (build/function.zip)
make build-lambda

# Provision DynamoDB table, Secrets Manager key, IAM role, Lambda, and API Gateway HTTP API
make tf-init
make tf-apply
```
