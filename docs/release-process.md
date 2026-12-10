# Release process

**Source of truth:** [SRS v0.2](SRS.md) §5.13 and §6 (SUP-001 to SUP-009)
**Status:** target process. CI workflows and signing tooling are not set up yet.

Spudshell is open source, and every installation automatically installs what this process produces. The goal is that **compromising the GitHub account or CI alone cannot ship code that agents will install.**

## 1. Keys

- **Release key:** an Ed25519 key in minisign format.
  - The private key is held **offline** by the maintainer, preferably on a hardware token or an encrypted offline device.
  - It is never stored in GitHub, CI secrets, cloud storage or a password manager that syncs online.
- **Public key(s):** compiled into the agent and the installer, and published in the repository (`keys/release.pub`) and in the README, with fingerprints.
- **Backup:** keep an offline, encrypted backup of the private key in a second physical location. Losing it forces a full key replacement (§5).

## 2. Repository protections (SUP-007)

- 2FA required for every maintainer account.
- The default branch is protected and changes arrive by pull request.
- Release tags (`v*`) are protected, and only the maintainer may create them.
- Third-party GitHub Actions are pinned to full commit SHAs.
- Dependency review and vulnerability scanning (for example `govulncheck` and `npm audit`) run in CI.
- `SECURITY.md` names the vulnerability-reporting contact (SUP-008).

## 3. Release manifest (SUP-001, SUP-006)

Each release publishes `manifest.json`:

```json
{
  "schema": 1,
  "version": "v1.5.0",
  "channel": "stable",
  "released_at": "2027-01-10T12:00:00Z",
  "expires_at": "2027-04-10T12:00:00Z",
  "min_upgrade_from": "v1.2.0",
  "artifacts": {
    "linux-amd64":  { "file": "spudshell-v1.5.0-linux-amd64.tar.gz",  "sha256": "…" },
    "linux-arm64":  { "file": "spudshell-v1.5.0-linux-arm64.tar.gz",  "sha256": "…" },
    "darwin-amd64": { "file": "spudshell-v1.5.0-darwin-amd64.tar.gz", "sha256": "…" },
    "darwin-arm64": { "file": "spudshell-v1.5.0-darwin-arm64.tar.gz", "sha256": "…" }
  },
  "installer_sha256": "…"
}
```

Each release also publishes `manifest.json.minisig`.

- `expires_at` limits how long a validly signed but old manifest can be presented as current, which defends against freeze attacks. Releases are re-signed with a new expiry when needed.
- An agent that cannot obtain a fresh manifest for 14 days raises an alert.

## 4. Cutting a release

1. **Prepare.** Merge to the default branch, update `CHANGELOG.md`, and make sure CI is green.
2. **Tag.** The maintainer creates the protected tag `vX.Y.Z`. Prereleases use `vX.Y.Z-rc.N` and go to the `prerelease` channel.
3. **CI build.** The tag triggers the release workflow, which:
   - builds all four platform artifacts reproducibly (pinned toolchain, `-trimpath`, fixed build metadata, embedded UI);
   - generates build provenance attestations (SUP-004);
   - generates an **unsigned** `manifest.json`;
   - creates a **draft** GitHub release containing all of the above.
4. **Verify locally.** On a trusted machine, the maintainer:
   - downloads the draft artifacts and manifest;
   - checks provenance (`gh attestation verify …`);
   - rebuilds from the tag and compares hashes, where reproducibility allows;
   - checks the manifest's hashes, version, channel and expiry.
5. **Sign offline.** `minisign -S -s <offline key> -m manifest.json`.
6. **Publish.** Upload `manifest.json.minisig` to the draft and publish it.
7. **Staging soak.** The staging device on `prerelease` (SRS acceptance criterion 19) installs release candidates first. Promote to `stable` only after it has run cleanly.
8. **Rollout.** Agents on `stable` pick up the release in their next maintenance window, canary first.

CI never holds the signing key. A malicious or compromised workflow can therefore at most produce a draft that the maintainer then declines to sign.

## 5. Key rotation and compromise (SUP-005)

- **Planned rotation:**
  1. Generate the new key offline.
  2. Publish a *rotation statement* containing the new public key and an effective date, signed by the **current** key.
  3. Ship a release, signed by the current key, that trusts both keys.
  4. After the overlap period, ship a release signed by the new key that drops the old one.
- **Suspected compromise of the release key:**
  1. Announce it in `SECURITY.md` and the README.
  2. Publish a rotation statement if the old key is still under your control.
  3. Otherwise, owners must reinstall from a release verified out of band against the new key's published fingerprint.
  4. Document the incident.
- **Compromise of GitHub or CI only:** no key action is needed. Investigate, revoke tokens, and review drafts before signing anything further.

## 6. Installer verification (SUP-009, SRS OI-2)

The one-line installer must verify `manifest.json.minisig` before executing any downloaded binary. The approach is still open (SRS OI-2). Candidates:

- a tiny static verifier binary, published with its SHA-256 in the README and in the installer itself;
- requiring `minisign` to be installed, with clear instructions if it isn't;
- documented manual verification for owners who prefer it.

Checksum-only installation must require an explicit opt-out flag and must print a warning.
