#!/usr/bin/env bash
# Sign dist/manifest.json with the Ed25519 release key and verify the result
# against the public key embedded in the agent (internal/release/keys/release.pub).
#   scripts/release/sign.sh <private-key.pem>
# In CI the key comes from the RELEASE_SIGNING_KEY secret.
set -Eeuo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
key="${1:?usage: sign.sh <private-key.pem>}"
key_abs="$(realpath "$key")"
cd "$ROOT/dist"
tmp="$(mktemp)"; trap 'rm -f "$tmp"' EXIT
openssl pkeyutl -sign -rawin -inkey "$key_abs" -in manifest.json -out "$tmp"
base64 -w0 < "$tmp" > manifest.json.sig
echo >> manifest.json.sig
openssl pkeyutl -verify -rawin -pubin -inkey "$ROOT/internal/release/keys/release.pub" -in manifest.json -sigfile "$tmp" >/dev/null \
  || { echo "the signing key does not match internal/release/keys/release.pub" >&2; exit 1; }
# The installer embeds the same public key.
grep -qF "$(sed -n 2p "$ROOT/internal/release/keys/release.pub")" install.sh \
  || { echo "install.sh does not embed the release public key" >&2; exit 1; }
python3 -I "$ROOT/scripts/release/sshsig.py" "$key_abs" manifest.json
echo "signed dist/manifest.json"
