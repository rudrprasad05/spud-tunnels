#!/usr/bin/env bash
# Two real agents on loopback (separate state dirs and ports) plus the Vite dev
# server. Dev-only: SPUDSHELL_DEV_INSECURE_LISTEN is refused by release builds.
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"
WORK="${SPUDSHELL_DEV_DIR:-$ROOT/.dev}"
PW="${SPUDSHELL_DEV_PASSWORD:-correct horse battery staple}"
mkdir -p "$WORK" bin
go build -o bin/dev-agent ./cmd/spudshell-agent
go build -o bin/dev-cli ./cmd/spudshell
export SPUDSHELL_DEV_INSECURE_LISTEN=1 SPUDSHELL_ALLOW_NONROOT=1
A="$WORK/a"; B="$WORK/b"
if [[ ! -f "$A/device.json" ]]; then
	printf '%s\n%s\n' "$PW" "$PW" | SPUDSHELL_STATE_DIR="$A" bin/dev-cli init --name dev-a --enable metrics,logs,processes,ports > "$WORK/init-a.txt"
	echo "Owner password: $PW. TOTP secret and recovery codes: $WORK/init-a.txt"
fi
pids=()
cleanup() { for p in "${pids[@]}"; do kill "$p" 2>/dev/null || true; done; wait 2>/dev/null || true; }
trap cleanup EXIT INT TERM
SPUDSHELL_STATE_DIR="$A" SPUDSHELL_LISTEN=127.0.0.1:7443 bin/dev-agent 2>&1 | sed 's/^/[a] /' & pids+=($!)
sleep 2
if [[ ! -f "$B/device.json" ]]; then
	code="$(SPUDSHELL_STATE_DIR="$A" bin/dev-cli pair | grep -E '^ +[A-Z0-9]{2}(-[A-Z0-9]{2}){7}' | tr -d ' ')"
	printf '%s\n' "$code" | SPUDSHELL_STATE_DIR="$B" bin/dev-cli join --name dev-b --endpoint 127.0.0.1:7444 127.0.0.1:7443 >/dev/null
fi
SPUDSHELL_STATE_DIR="$B" SPUDSHELL_LISTEN=127.0.0.1:7444 bin/dev-agent 2>&1 | sed 's/^/[b] /' & pids+=($!)
(cd web/dashboard && npm run dev -- --host 127.0.0.1 --port "${DASHBOARD_PORT:-5173}") 2>&1 | sed 's/^/[web] /' & pids+=($!)
wait -n
