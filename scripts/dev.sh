#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"
eval "$("$ROOT/scripts/load-env.sh")"
api_log="$(mktemp)"; web_log="$(mktemp)"
api_pid=""; web_pid=""; api_tail=""; web_tail=""
cleanup() { [[ -n "$api_pid" ]] && kill "$api_pid" 2>/dev/null || true; [[ -n "$web_pid" ]] && kill "$web_pid" 2>/dev/null || true; [[ -n "$api_tail" ]] && kill "$api_tail" 2>/dev/null || true; [[ -n "$web_tail" ]] && kill "$web_tail" 2>/dev/null || true; wait 2>/dev/null || true; rm -f "$api_log" "$web_log"; }
trap cleanup EXIT INT TERM
go run ./cmd/api >"$api_log" 2>&1 & api_pid=$!
(cd web/dashboard && npm run dev -- --host 127.0.0.1 --port "${DASHBOARD_PORT:-5173}") >"$web_log" 2>&1 & web_pid=$!
tail -f "$api_log" | sed 's/^/[api] /' & api_tail=$!
tail -f "$web_log" | sed 's/^/[web] /' & web_tail=$!
while :; do
	if ! kill -0 "$api_pid" 2>/dev/null; then echo "API exited unexpectedly." >&2; exit 1; fi
	if ! kill -0 "$web_pid" 2>/dev/null; then echo "Dashboard exited unexpectedly." >&2; exit 1; fi
	sleep 1
done
