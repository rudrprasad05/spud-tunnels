Workflows:

- `workflows/ci.yml` — every push to `main`/`phase1-management` and every pull request: gofmt, `go vet`, `tsc`, `eslint`, unit tests, dashboard build, cross-builds for linux/darwin × amd64/arm64, an unsigned release-build rehearsal, `govulncheck` and `npm audit`.
- `workflows/release.yml` — a pushed `v*.*.*` tag: test, build, sign `manifest.json` with the `RELEASE_SIGNING_KEY` secret (environment `release`), provenance attestation, publish the GitHub release. Installed devices pick it up automatically.

All third-party actions are pinned to commit SHAs. See `docs/release-process.md`.
