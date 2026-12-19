#!/usr/bin/env bash
set -euo pipefail

ROOT_DIR="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT_DIR"

API_PID=""
WEB_PID=""

cleanup() {
  echo ""
  echo "Shutting down Recovery Quiz dev servers..."
  if [[ -n "$WEB_PID" ]]; then
    kill "$WEB_PID" 2>/dev/null || true
  fi
  if [[ -n "$API_PID" ]]; then
    kill "$API_PID" 2>/dev/null || true
  fi
  wait 2>/dev/null || true
}

trap cleanup EXIT INT TERM

DYNAMODB_ENDPOINT="${DYNAMODB_ENDPOINT-http://localhost:8000}"
DYNAMODB_TABLE="${DYNAMODB_TABLE:-recovery-quiz-local}"
if [[ -n "$DYNAMODB_ENDPOINT" ]] && command -v aws >/dev/null 2>&1; then
  AWS_ACCESS_KEY_ID="${AWS_ACCESS_KEY_ID:-local}" \
  AWS_SECRET_ACCESS_KEY="${AWS_SECRET_ACCESS_KEY:-local}" \
  AWS_DEFAULT_REGION="${AWS_REGION:-us-east-1}" \
  aws dynamodb create-table \
    --endpoint-url "$DYNAMODB_ENDPOINT" \
    --table-name "$DYNAMODB_TABLE" \
    --attribute-definitions AttributeName=user_id,AttributeType=S AttributeName=result_sk,AttributeType=S \
    --key-schema AttributeName=user_id,KeyType=HASH AttributeName=result_sk,KeyType=RANGE \
    --billing-mode PROVISIONED \
    --provisioned-throughput ReadCapacityUnits=5,WriteCapacityUnits=5 >/dev/null 2>&1 || true
fi

echo "Starting Go local API (http://localhost:8080)..."
go run ./cmd/local "$@" &
API_PID=$!

echo "Starting React + TypeScript frontend (http://localhost:5173)..."
(cd web && npm run dev) &
WEB_PID=$!

echo ""
echo "Recovery Quiz running:"
echo "  Frontend: http://localhost:5173"
echo "  API:      http://localhost:8080"
echo "Press Ctrl+C to stop both."
echo ""

wait -n "$API_PID" "$WEB_PID"
