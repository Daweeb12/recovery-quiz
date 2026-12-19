# Recovery Quiz

A short training and recovery check-in web app (8–11 questions, 2–3 minutes, no registration, no PII, with a medical disclaimer). The backend is written in Go and runs on AWS Lambda (`provided.al2023`) with DynamoDB for storage and Secrets Manager for AES-256-GCM payload encryption. The frontend is a React + TypeScript app hosted on Vercel.

- Live app: https://recovery-quiz.vercel.app
- API docs (Swagger UI): https://daweeb12.github.io/recovery-quiz/ ([docs/swagger.yaml](docs/swagger.yaml))

## Architecture

![Recovery Quiz AWS Architecture](docs/aws-architecture.jpg)

## Design

### Quiz Engine (`internal/quiz`)

Questions, branching rules, scoring weights, and tier suggestions all live in `internal/quiz/quiz.yaml` as a directed acyclic graph (DAG).

The backend serves the quiz definition via `GET /api/quiz`, and the frontend walks through the graph locally so transitions are instant. When the user finishes and submits (`POST /api/users/{userId}/submit`), the server validates the full path and selected options against the DAG and calculates the 0–100 recovery score, per-category scores (`training`, `sleep`, `feelings`, `stress`), and tier suggestions.

Example branch: *"Did you do a workout today?"* → **Yes** asks *"How would you rate your workout from 1–10?"* before continuing to sleep duration; **No** skips the workout rating.

Users get an anonymous session (`POST /api/session` returns a random `userId` + signed JWT) so they can submit multiple check-ins and see their past results without creating an account.

### Resilience & Error Handling

- **Page refresh**: In-progress answers and the anonymous session are saved in `localStorage` (`web/src/api.ts`), so refreshing mid-quiz keeps your progress.
- **Invalid input & auth**: Errors in `internal/errors.go` map bad JSON, invalid `userId`, or invalid quiz paths/options to `400`, missing/bad tokens to `401`, and token/user mismatches to `403`.
- **Internal errors**: Storage or decryption failures are logged to CloudWatch on the server, while the client only gets a generic `"internal server error"` (500) so table names or AWS errors don't leak.
- **Frontend**: Network/API errors show an inline alert without clearing the user's draft. A `401` clears the stale local session (`clearSession()`), and the submit button is disabled while a request is in flight.

### Storage (`internal/storage`)

`ResultRepository` stores results in DynamoDB using `user_id` as the partition key and `result_sk` (`{timestamp}_{id}`) as the sort key so history queries come back newest-first. Locally, `cmd/local` points at DynamoDB Local (`http://localhost:8000`, table `recovery-quiz-local`).

## Quick Start (Local)

### Requirements

- Go 1.27+ (local API and tests)
- Node.js 20+ and npm (frontend in `web/`)
- Docker (for DynamoDB Local on `:8000` via `make dev-db`)
- AWS CLI (used by `scripts/dev.sh` to create the local table, no real AWS credentials needed)
- Make and Bash
- Terraform >= 1.10 and `zip` (only needed for deploying to AWS)

```bash
# Install frontend deps, build UI, and run Go tests
make test

# Terminal 1: start DynamoDB Local on :8000
make dev-db

# Terminal 2: start local API (http://localhost:8080) and Vite frontend (http://localhost:5173)
make dev
```

Optional local encryption or custom table:
```bash
LOCAL_ENCRYPTION_KEY="my-local-dev-passphrase" DYNAMODB_TABLE="recovery-quiz-local" make dev
```

To point `cmd/local` at a real AWS DynamoDB table instead, clear `DYNAMODB_ENDPOINT`:
```bash
DYNAMODB_ENDPOINT="" DYNAMODB_TABLE="your-aws-table" make dev-api
```

## Deploying to AWS (Terraform)

```bash
# Build Linux Lambda zip (build/function.zip)
make build-lambda

# Provision DynamoDB, Secrets Manager key, IAM role, Lambda, and Function URL
make tf-init
make tf-apply
```

## Testing

```bash
go test -v -race ./...
```

- `internal/quiz/engine_test.go` runs a DFS over all 11 questions in `quiz.yaml` (checking for cycles, broken edges, path lengths 8–11, and 0–100 score bounds), tests tier boundaries, invalid paths/options, repeatable scoring, and YAML validation.
- `internal/api/integration_test.go` spins up an `httptest.NewServer` with the real `quiz.yaml`, JWT auth, and AES-256-GCM encryption, and runs through `GET /api/quiz` → `POST /api/session` → `POST /api/users/{userId}/submit` → `GET /api/users/{userId}/results` for 4 paths:

| Scenario | Questions | `training` | `sleep` | `feelings` | `stress` | Total | Tier |
| :--- | :---: | :---: | :---: | :---: | :---: | :---: | :--- |
| `primed_shortest_path_8_questions` | 8 | 100 | 100 | 100 | 100 | **100** | `primed` |
| `steady_with_workout_rating_branch_9_questions` | 9 | 77 | 80 | 70 | 70 | **75** | `steady` |
| `light_with_sleep_and_stress_branches_10_questions` | 10 | 30 | 54 | 35 | 38 | **39** | `light` |
| `rest_all_conditional_branches_11_questions` | 11 | 25 | 0 | 0 | 0 | **10** | `rest` |

## Key Decisions & Storage Choice

- **Why DynamoDB over PostgreSQL or S3**: Lambda doesn't play nicely with relational connection pooling without adding RDS Proxy and VPC overhead, and RDS isn't Always Free. DynamoDB fits the access pattern well (`PK: user_id`, `SK: result_sk` for ordered history), has no joins to worry about, and stays in the Always Free tier (`PROVISIONED` 5 RCU / 5 WCU, 25 GB storage). S3 would be awkward for querying and sorting per-user history.
- **Why Lambda Function URL over API Gateway**: No extra gateway cost or setup while still giving HTTPS, CORS, and the API Gateway v2 event format.
- **Why YAML-driven DAG**: Keeping questions, branches, weights, and suggestions in `internal/quiz/quiz.yaml` makes it easy to change quiz content without touching Go code.
- **Payload encryption**: Quiz payloads are encrypted in Go with AES-256-GCM using a 32-byte key from Secrets Manager (`storageMode: dynamodb+encrypted`).

## What Would Change for Real Health Data (HIPAA)

Right now the app collects no PII or medical data (just anonymous UUID sessions) and displays a medical disclaimer. If it were storing real PHI under HIPAA, I would change the following:

1. **AWS BAA & eligible services**: AWS Lambda and DynamoDB are already HIPAA-eligible, so the account would need a signed AWS BAA and only HIPAA-eligible service configurations.
2. **Encryption & key management**: Enable DynamoDB server-side encryption with a KMS Customer-Managed Key (CMK), automatic key rotation, tight key policies, and CloudTrail auditing on KMS usage.
3. **Audit logging & log hygiene**: Turn on CloudTrail and DynamoDB audit logging, scrub any PHI before writing to CloudWatch Logs, and archive logs to immutable S3 (Object Lock) with longer retention.
4. **Network & rate limiting**: Put API Gateway and AWS WAF (per-IP rate limiting and OWASP rules) in front of Lambda, and use VPC endpoints / PrivateLink where needed.
5. **Backups & lifecycle**: Turn on DynamoDB Point-in-Time Recovery (PITR), encrypted backups, proper data retention/deletion flows, and separate `dev`/`staging`/`prod` environments.

## Unfinished Parts & Possible Improvements

- **Linking each suggestion to specific answers (unfinished)**: Right now suggestions come from the overall score tier in `quiz.yaml` rather than showing which exact answers led to each suggestion, and scoring is a straightforward weighted sum. This could be extended in `quiz.yaml` by adding per-category suggestion rules or attaching suggestions to individual options (`options[].suggestion`), so `Engine.Evaluate` returns each suggestion together with the specific answers that triggered it.
- **Server-side idempotency**: Double-submitting is currently blocked on the frontend by disabling the button while a request is in flight. To also handle duplicate network retries on the backend, I'd add a client-generated `submissionId` and use a DynamoDB conditional write (`attribute_not_exists`).
- **Infra trade-offs**: See [docs/possible_improvements.md](docs/possible_improvements.md) for things skipped to stay on AWS Free Tier (KMS SSE on DynamoDB, staging/prod environments, API Gateway throttling).
