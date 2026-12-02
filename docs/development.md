# Development notes

The standard local flow is documented in the root [README](../README.md). PostgreSQL is deliberately started and migrated as separate commands so connection failures remain visible. `migrate-down` changes the schema and rolls back one migration only.

The dashboard is a static SvelteKit build. During development, Vite proxies `/api` and `/health` to the Go API using `DASHBOARD_API_PROXY_TARGET`; no backend secrets are exposed to the browser bundle.
