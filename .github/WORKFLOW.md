CI and workflows are not yet configured.

Required under SRS v0.2:

- Pull requests: run `make check` and `make test`, dependency review, and vulnerability scanning (`govulncheck`, `npm audit`). Pin all third-party actions to commit SHAs.
- Release tags (`v*`): reproducible cross-builds for linux/amd64, linux/arm64, darwin/amd64 and darwin/arm64; build provenance attestations; an unsigned `manifest.json`; and a **draft** release.
- CI never holds the release signing key. The maintainer signs the manifest offline and publishes the release.

See `docs/release-process.md`. The previous version of this file is in `docs/archive/v0.1/WORKFLOW.md`.
