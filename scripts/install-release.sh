#!/usr/bin/env bash
set -Eeuo pipefail

# End-user installer. Developer bootstrap is scripts/setup.sh.
version="${SPUDSHELL_VERSION:-}"
base="${SPUDSHELL_RELEASE_BASE:-https://github.com/spud/spudshell/releases/download}"
if [[ -z "$version" ]]; then echo "SPUDSHELL_VERSION is required (for example v0.1.0)" >&2; exit 2; fi
[[ $EUID -eq 0 ]] || { echo "run as root" >&2; exit 1; }
[[ -r /etc/os-release ]] || { echo "unsupported OS" >&2; exit 1; }
. /etc/os-release
case "$ID" in fedora|debian) ;; *) echo "unsupported OS: $ID" >&2; exit 1;; esac
arch="$(uname -m)"; case "$arch" in x86_64) artifact_arch=amd64;; aarch64|arm64) artifact_arch=arm64;; *) echo "unsupported architecture: $arch" >&2; exit 1;; esac
command -v systemctl >/dev/null || { echo "systemd is required" >&2; exit 1; }
command -v tailscale >/dev/null || { echo "Tailscale is required; install and sign in, then rerun" >&2; exit 1; }
for tool in sha256sum curl tar; do command -v "$tool" >/dev/null || { echo "$tool is required" >&2; exit 1; }; done
artifact="spudshell-${version}-linux-${artifact_arch}.tar.gz"
tmp="$(mktemp -d)"; trap 'rm -rf "$tmp"' EXIT
curl --fail --proto '=https' --tlsv1.2 --location "$base/$version/$artifact" -o "$tmp/$artifact"
curl --fail --proto '=https' --tlsv1.2 --location "$base/$version/SHA256SUMS" -o "$tmp/SHA256SUMS"
(cd "$tmp" && grep "  $artifact$" SHA256SUMS | sha256sum -c -)
tar -xzf "$tmp/$artifact" -C "$tmp"
install -d -m 0755 /usr/local/bin /var/lib/spudshell /etc/spudshell
if ! getent passwd spudshell >/dev/null; then useradd --system --home-dir /var/lib/spudshell --shell /usr/sbin/nologin spudshell; fi
install -m 0755 "$tmp/spudshell" /usr/local/bin/spudshell
install -m 0755 "$tmp/spudshell-agent" /usr/local/bin/spudshell-agent
install -m 0755 "$tmp/spudshell-helper" /usr/local/bin/spudshell-helper
chown spudshell:spudshell /var/lib/spudshell; chown root:root /etc/spudshell; chmod 0700 /var/lib/spudshell; chmod 0755 /etc/spudshell
for unit in spudshell-agent spudshell-helper; do
  f="$tmp/$unit.service"; [[ -f "$f" ]] || f="$(dirname "$0")/../deploy/$unit.service"
  [[ -f "$f" ]] || { echo "release is missing $unit.service" >&2; exit 1; }
  install -m 0644 "$f" "/etc/systemd/system/$unit.service"
done
systemctl daemon-reload; systemctl enable --now spudshell-helper.service
echo "Next: run \`sudo -u spudshell spudshell init\` (first device) or \`sudo -u spudshell spudshell join <address>\`, then \`systemctl enable --now spudshell-agent\`."
echo "Installed $version. Identity is preserved across reruns."
