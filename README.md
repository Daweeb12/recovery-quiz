# Recovery Quiz App (Go + AWS Lambda + DynamoDB + React/TypeScript)

An adaptive **Training, Sleep, Feelings & Stress Recovery Check-In** web application deployed on **AWS Lambda** (`provided.al2023`) with **Amazon DynamoDB** storage, **AWS Secrets Manager** for AES-256-GCM payload encryption, a **React + TypeScript** frontend, and **Terraform + Makefile** automation.

## Architecture

![Recovery Quiz AWS Architecture](docs/aws-architecture.jpg)

## Design

- **Quiz (`internal/quiz`)**:
- The questions are configured using  internal/quiz/quiz.yaml . They are in the form of a directed acyclic graph . Each question is multi choice so no answer validation is needed . Scoring criteria can be configured using the config file . The only requirement is to be an acyclic directed graph . Suggestions are made based on the scores for different criterias , the user gets different scores and based on that if the user is above a certain threshold he receives the suggestion . 
- Users can submit multiple results 
  - Example branch: *"Did you do a workout today?"* → **Yes** asks *"How would you rate your workout from 1–10?"* before rejoining *"How long did you sleep last night?"*; **No** skips directly to sleep duration.
  - Normalized **0–100 Recovery Score** with tier classification, tailored suggestions, and per-pillar breakdowns.
- **Encrypted DynamoDB Storage (`internal/storage`)**:
  - `ResultRepository` persists completed quiz results in **Amazon DynamoDB** (`PK: user_id`, `SK: result_sk = {timestamp}_{id}`).
  - `cmd/local` targets **DynamoDB Local** (`http://localhost:8000`) by default and auto-creates the table (`recovery-quiz-local`) on startup.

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

# Provision DynamoDB table, Secrets Manager key, IAM role, Lambda, and Lambda Function URL
make tf-init
make tf-apply
```

## Possible Improvements

See [docs/possible_improvements.md](docs/possible_improvements.md) for trade-offs made to stay within AWS Free Tier limits and planned production improvements.
