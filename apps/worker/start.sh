#!/usr/bin/env sh
set -eu

python -m app.voice.agent start &
AGENT_PID=$!

uvicorn app.main:app --host 0.0.0.0 --port "${PORT:-8000}" &
API_PID=$!

cleanup() {
  kill -TERM "$AGENT_PID" "$API_PID" 2>/dev/null || true
  wait "$AGENT_PID" "$API_PID" 2>/dev/null || true
}

trap cleanup INT TERM

wait -n "$AGENT_PID" "$API_PID" 2>/dev/null || wait "$API_PID"
cleanup
