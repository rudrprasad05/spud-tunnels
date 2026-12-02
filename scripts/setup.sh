#!/usr/bin/env bash
set -euo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
cd "$ROOT"
command -v go >/dev/null || { echo "Go is required but not found in PATH." >&2; exit 1; }
command -v npm >/dev/null || { echo "npm is required but not found in PATH." >&2; exit 1; }
command -v python3 >/dev/null || { echo "Python 3 is required for safe dotenv loading." >&2; exit 1; }
if [[ ! -f "$ROOT/.env" ]]; then cp -n "$ROOT/.env.example" "$ROOT/.env"; echo "Created $ROOT/.env from .env.example"; else echo "$ROOT/.env already exists; leaving it unchanged."; fi
mkdir -p "$ROOT/bin"
if [[ ! -x "$ROOT/bin/goose" ]]; then
  GOBIN="$ROOT/bin" go install github.com/pressly/goose/v3/cmd/goose@v3.24.3
else
  echo "Pinned Goose already present at $ROOT/bin/goose"
fi
(cd "$ROOT/web/dashboard" && npm install)
echo "Setup complete."
