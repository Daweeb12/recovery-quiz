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
