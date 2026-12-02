#!/usr/bin/env bash
set -euo pipefail
deadline=$((SECONDS + 60))
while (( SECONDS < deadline )); do
	status="$(docker compose ps --format '{{.Service}} {{.Health}} {{.State}}' postgres 2>/dev/null || true)"
	if [[ "$status" == *"healthy"* ]]; then echo "PostgreSQL is healthy."; exit 0; fi
	sleep 2
done
echo "PostgreSQL did not become healthy within 60 seconds." >&2
docker compose ps postgres >&2 || true
exit 1
