# Recovery Quiz App (Go + AWS Lambda + DynamoDB + React/TypeScript)

An adaptive **Training, Sleep, Feelings & Stress Recovery Check-In** web application (8–11 questions, 2–3 minutes, no registration, no PII, with a medical disclaimer) deployed on **AWS Lambda** (`provided.al2023`) with **Amazon DynamoDB** storage, **AWS Secrets Manager** for AES-256-GCM payload encryption, a **React + TypeScript** frontend, and **Terraform + Makefile** automation.

- **Live App**: https://recovery-quiz.vercel.app
- **API Docs (Swagger UI)**: https://daweeb12.github.io/recovery-quiz/ ([docs/swagger.yaml](docs/swagger.yaml))

## Architecture

![Recovery Quiz AWS Architecture](docs/aws-architecture.jpg)

## Design

- **Quiz Engine (`internal/quiz`)**:
  - Questions, branching edges, scoring criteria, and recovery tier suggestions are configured in `internal/quiz/quiz.yaml` as a directed acyclic graph (DAG).
  - The server owns `quiz.yaml` (`GET /api/quiz`), while the frontend steps through the DAG locally for zero-latency UX; on submission (`POST /api/users/{userId}/submit`), the server strictly re-validates the full DAG path and options and deterministically recomputes the normalized **0–100 Recovery Score**, per-pillar breakdowns (`training`, `sleep`, `feelings`, `stress`), and tier suggestions.
  - Example branch: *"Did you do a workout today?"* → **Yes** asks *"How would you rate your workout from 1–10?"* before rejoining *"How long did you sleep last night?"*; **No** skips directly to sleep duration.
  - Users can submit multiple check-ins under an anonymous session and view their history without registering or providing personal data.
- **Resilience & Failure Handling**:
  - **Page refresh**: In-progress draft answers and the anonymous session are persisted in `localStorage` (`web/src/api.ts`), so refreshing mid-quiz preserves progress.
  - **Invalid input & auth errors**: Centralized sentinel errors (`internal/errors.go`) map bad JSON, invalid `userId`, or invalid DAG paths/options to `400 Bad Request`, missing/invalid JWT tokens to `401 Unauthorized`, and mismatched user tokens to `403 Forbidden`.
  - **Sanitized internal failures**: Storage, decryption, or unexpected server errors (`500`) are logged server-side (CloudWatch Logs) while returning a generic `"internal server error"` response so internal details (such as DynamoDB table names or AWS errors) are never exposed to clients.
  - **Frontend error recovery**: API and network failures display an inline error message without wiping the user's draft answers, `401` responses automatically clear stale local sessions (`clearSession()`), and the submit button is disabled while a request is in flight (see *Possible Improvements & Trade-offs* for backend idempotency).
- **Encrypted DynamoDB Storage (`internal/storage`)**:
  - `ResultRepository` persists completed quiz results in **Amazon DynamoDB** (`PK: user_id`, `SK: result_sk = {timestamp}_{id}`).
  - Local development (`cmd/local`) targets **DynamoDB Local** (`http://localhost:8000`, table `recovery-quiz-local`) by default.

## Quick Start (Local)

### Requirements

- **Go 1.27+** — local API server (`cmd/local`) and test suite
- **Node.js 20+ & npm** — React + TypeScript frontend (`web/`)
- **Docker** — runs DynamoDB Local (`amazon/dynamodb-local` on `:8000` via `make dev-db`)
- **AWS CLI** — used by `scripts/dev.sh` to create the `recovery-quiz-local` table in DynamoDB Local (no real AWS credentials required)
- **GNU Make & Bash** — task runner (`Makefile`, `scripts/dev.sh`)
- **Terraform >= 1.10 & `zip`** *(optional — only needed for AWS deployment)*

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

# Provision DynamoDB table, Secrets Manager key, IAM role, Lambda, and Lambda Function URL
make tf-init
make tf-apply
```

## Testing

Run the full Go unit + integration test suite with the race detector:

```bash
go test -v -race ./...
```

- **Unit tests (`internal/quiz/engine_test.go`)**: DFS integrity check over all 11 questions in `quiz.yaml` (no cycles, no broken edges, path lengths 8–11, score bounds `0..100`), tier classification boundaries, invalid path/option/termination rejection, deterministic repeated scoring, and YAML config validation.
- **Integration tests (`internal/api/integration_test.go`)**: Spins up an `httptest.NewServer` backed by the real `quiz.yaml` engine, JWT session auth, and AES-256-GCM encrypted storage, exercising `GET /api/quiz` → `POST /api/session` → `POST /api/users/{userId}/submit` → `GET /api/users/{userId}/results` and asserting exact per-category and total scores on both the submit response and decrypted read-back:

| Scenario | Questions | `training` | `sleep` | `feelings` | `stress` | Total | Tier |
| :--- | :---: | :---: | :---: | :---: | :---: | :---: | :--- |
| `primed_shortest_path_8_questions` | 8 | 100 | 100 | 100 | 100 | **100** | `primed` |
| `steady_with_workout_rating_branch_9_questions` | 9 | 77 | 80 | 70 | 70 | **75** | `steady` |
| `light_with_sleep_and_stress_branches_10_questions` | 10 | 30 | 54 | 35 | 38 | **39** | `light` |
| `rest_all_conditional_branches_11_questions` | 11 | 25 | 0 | 0 | 0 | **10** | `rest` |

## Key Decisions & Storage Justification

- **Why Amazon DynamoDB (over PostgreSQL or S3)**:
  - **Serverless fit**: Zero connection-pooling issues from AWS Lambda (unlike RDS/PostgreSQL, which needs RDS Proxy or VPC cold-start overhead), single-digit ms latency, and stays within the AWS Always Free tier (`PROVISIONED` 5 RCU / 5 WCU, 25 GB storage).
  - **Access pattern match**: Every query is a simple key lookup (`PK: user_id`, `SK: result_sk = {timestamp}_{id}` for newest-first history) — no complex joins needed, and far cleaner for ordered per-user queries than listing objects in S3.
- **Why Lambda Function URL (over API Gateway)**: Zero extra gateway cost or latency while still providing HTTPS, native CORS, and the exact API Gateway v2 event payload format.
- **Why YAML-driven DAG (`internal/quiz/quiz.yaml`)**: Questions, branching edges, scoring weights, and tier suggestions are decoupled from Go code so content can evolve without code changes.
- **Application-level encryption**: Quiz payloads are encrypted in Go with **AES-256-GCM** using a 32-byte key stored in AWS Secrets Manager (`storageMode: dynamodb+encrypted`).

## What Would Change for Real Health Data (HIPAA)

This app intentionally collects **no PII or medical data** (anonymous UUID sessions only) and includes a medical disclaimer. Handling real Protected Health Information (PHI) under HIPAA would require:

1. **AWS BAA & eligible services**: Execute an AWS Business Associate Agreement (BAA) and use only HIPAA-eligible AWS services/configurations.
2. **Encryption & key management**: Enable DynamoDB server-side encryption with a **KMS Customer-Managed Key (CMK)** with automatic rotation, strict key policies, and CloudTrail KMS access auditing (in addition to TLS 1.2+ in transit and app-level encryption).
3. **Authentication & authorization**: Replace anonymous UUID + JWT sessions with proper user authentication and MFA (e.g., Amazon Cognito / OIDC), short-lived tokens, and role-based access control.
4. **Audit logging & zero PHI in logs**: Enable AWS CloudTrail, DynamoDB audit trails, and strict log scrubbing so PHI never appears in CloudWatch Logs; increase log retention and archive to immutable S3 (Object Lock).
5. **Network & perimeter security**: Place API Gateway + AWS WAF (per-IP rate limiting and OWASP rules) in front of Lambda, and use VPC endpoints / PrivateLink where applicable.
6. **Durability & compliance lifecycle**: Enable DynamoDB Point-in-Time Recovery (PITR), encrypted backups, explicit data retention/deletion workflows (right to erasure), and separate `dev`/`staging`/`prod` AWS accounts.

## Possible Improvements & Trade-offs

- **Per-suggestion answer attribution (unfinished)**: Suggestions are currently selected from score tier thresholds configured in `quiz.yaml` (alongside per-category scores) rather than linking each suggestion to the exact answers that triggered it, and scoring uses simple weighted summation without a more complex model. This can be extended directly in `quiz.yaml` by adding category-based suggestion rules and/or attaching suggestions to individual answer choices (`options[].suggestion`), so `Engine.Evaluate` can return each suggestion paired with the specific `contributingAnswers` that produced it.
- **Backend idempotency for double submission**: Double-submission is currently prevented on the frontend via in-flight button disabling; adding a client-generated `submissionId` idempotency key with a DynamoDB conditional write (`attribute_not_exists`) would also protect against duplicate network retries.
- See [docs/possible_improvements.md](docs/possible_improvements.md) for infrastructure trade-offs made to stay within AWS Free Tier limits (KMS SSE, staging/prod environments, API Gateway throttling).
