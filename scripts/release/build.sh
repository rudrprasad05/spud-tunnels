#!/usr/bin/env bash
# Build release artifacts reproducibly into dist/.
#   scripts/release/build.sh vX.Y.Z [platform ...]
# Platforms default to linux and darwin, amd64 and arm64. The dashboard must already be
# built and embedded (make ui). Output: dist/spudshell-<version>-<os>-<arch>.tar.gz
set -Eeuo pipefail
ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/../.." && pwd)"
cd "$ROOT"
version="${1:?usage: build.sh vX.Y.Z [os/arch ...]}"
shift || true
platforms=("$@")
[[ ${#platforms[@]} -gt 0 ]] || platforms=(linux/amd64 linux/arm64 darwin/amd64 darwin/arm64)
[[ "$version" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ ]] || { echo "invalid version: $version" >&2; exit 2; }
[[ -f internal/webui/dist/index.html ]] || { echo "the dashboard is not embedded; run make ui first" >&2; exit 1; }

commit="$(git rev-parse HEAD 2>/dev/null || echo unknown)"
epoch="${SOURCE_DATE_EPOCH:-$(git log -1 --format=%ct 2>/dev/null || date +%s)}"
build_time="$(date -u -d "@$epoch" +%Y-%m-%dT%H:%M:%SZ 2>/dev/null || date -u -r "$epoch" +%Y-%m-%dT%H:%M:%SZ)"
ldflags="-s -w -buildid= -X main.version=$version -X main.commit=$commit -X main.buildTime=$build_time"

rm -rf dist && mkdir -p dist
for p in "${platforms[@]}"; do
  os="${p%/*}"; arch="${p#*/}"
  stage="$(mktemp -d)"
  for cmd in spudshell spudshell-agent spudshell-helper; do
    tags=""; [[ $cmd == spudshell-agent ]] && tags="-tags release"
    # shellcheck disable=SC2086
    CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" go build -trimpath -buildvcs=false $tags -ldflags "$ldflags" -o "$stage/$cmd" "./cmd/$cmd"
  done
  case "$os" in
    linux) cp deploy/spudshell-agent.service deploy/spudshell-helper.service "$stage/" ;;
    darwin) cp deploy/com.spudshell.agent.plist deploy/com.spudshell.helper.plist "$stage/" ;;
  esac
  out="dist/spudshell-$version-$os-$arch.tar.gz"
  tar --sort=name --mtime="@$epoch" --owner=0 --group=0 --numeric-owner -C "$stage" -cf - . | gzip -n -9 > "$out"
  rm -rf "$stage"
  echo "built $out"
done
cp scripts/install-release.sh dist/install.sh
python3 scripts/release/manifest.py "$version" dist > dist/manifest.json
(cd dist && sha256sum ./*.tar.gz install.sh manifest.json | sed 's# \./# #' > SHA256SUMS)
echo "wrote dist/manifest.json and dist/SHA256SUMS"
