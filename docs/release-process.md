# Release process

**Status:** implemented. Pushing a version tag is the only step.

## How a release happens

1. Merge to `main` with CI green.
2. Tag and push:
   ```bash
   git tag v0.3.0 && git push origin v0.3.0      # stable
   git tag v0.4.0-rc.1 && git push origin v0.4.0-rc.1   # pre-release channel
   ```
3. `.github/workflows/release.yml` runs on the tag. It:
   - runs vet, type-check, lint and unit tests;
   - builds the dashboard and `linux/amd64` + `linux/arm64` artifacts reproducibly (`scripts/release/build.sh`: `-trimpath`, `CGO_ENABLED=0`, fixed `SOURCE_DATE_EPOCH`, sorted tarballs, `gzip -n`);
   - writes `manifest.json` (version, channel, expiry one year out, SHA-256 and size per artifact);
   - signs the manifest with the Ed25519 key in the `RELEASE_SIGNING_KEY` secret (`scripts/release/sign.sh`) and refuses to continue if that key does not match the public key compiled into the agent and the installer;
   - attests build provenance;
   - publishes the GitHub release with the artifacts, `manifest.json`, `manifest.json.sig`, `install.sh` and `SHA256SUMS`.
4. Every installed device checks for releases about once an hour. When a newer release on its channel has been out for the device's configured wait (Settings → Updates; 0 by default), it installs it.

## What a device does with a release

The agent only decides *when*. The root helper (`internal/helper/update.go`) does the work and trusts nothing the agent says except the version number:

1. Downloads `manifest.json` and `manifest.json.sig`, verifies the signature against the embedded keys (`internal/release/keys/*.pub`), checks the expiry, and checks that the manifest names the requested version.
2. Refuses anything not newer than the installed version (no downgrades).
3. Downloads the artifact for its platform and checks its SHA-256 and size against the signed manifest.
4. Backs up the current binaries and units to `/var/lib/spudshell-update/prev`, then atomically replaces them.
5. Health gate: each new binary must run and report the new version; the agent is restarted and must report ready within 2 minutes and still be running 15 seconds later.
6. Pass: records the update and restarts itself into the new helper. Fail: restores the backup, restarts the agent, marks the version *held back* on that device (never retried automatically) and raises the `update_failed` alert (emailed if alert email is on).

The owner can also check, install, retry (`--force`) and roll back from the device's Updates page or with `spudshell update`.

## Canary rollout

Give one device a wait of 0 hours (the canary) and the others 6–24 hours (Settings → Updates → Wait before installing). A broken release then fails its health gate on the canary, rolls back there and emails you before the others install it. Delete the bad release on GitHub (or tag a fixed one) within the wait.

## Keys

- The signing key is an Ed25519 key in PEM (PKCS#8), made with `openssl genpkey -algorithm ed25519`. The matching public key is `internal/release/keys/release.pub` and is also embedded in `scripts/install-release.sh`. CI checks they agree.
- **Trade-off:** the private key is a GitHub Actions secret in the `release` environment so a tag alone produces a release. Anyone who can push a tag (or change the workflow on a branch the environment allows) can therefore ship code your devices will install. Protect it:
  - 2FA on your GitHub account;
  - a tag protection rule (ruleset) for `v*` so only you can create them;
  - the `release` environment limited to tags `v*`; optionally add yourself as a required reviewer there for a one-click approval per release.
- **Rotation:** add the new public key as another file in `internal/release/keys/` (agents accept any embedded key), release, then switch the secret to the new private key and remove the old public key in a later release. Update the key in `scripts/install-release.sh` at the switch.
- **Compromise:** rotate as above immediately, and reinstall with the new installer on any device you think installed a malicious release.

## Rehearsing locally

```bash
make release-local VERSION=v0.0.1-test          # unsigned artifacts in dist/
scripts/release/sign.sh /path/to/release.key     # signs and checks against the embedded key
```

A full device rehearsal (install, automatic update, deliberate broken release and rollback) was run in a systemd container against a local release server; the installer and agents accept `SPUDSHELL_RELEASE_BASE=<url>` for that (`<url>/<tag>/<asset>` and `<url>/releases.json`).
