#!/usr/bin/env bash
# Spudshell installer (Linux with systemd, macOS with launchd).
#
#   curl -fsSL https://github.com/rudrprasad05/spud-tunnels/releases/latest/download/install.sh | sudo bash
#
# Environment (all optional):
#   SPUDSHELL_VERSION=vX.Y.Z     install this version instead of the latest
#   SPUDSHELL_CHANNEL=prerelease  allow pre-releases when picking the latest
#   SPUDSHELL_REPO=owner/name     release repository
#   SPUDSHELL_GITHUB_TOKEN=...    read-only token, only for a private repository;
#                                 saved to /etc/spudshell/github-token for updates
#   SPUDSHELL_RELEASE_BASE=url    local release server (testing; needs SPUDSHELL_VERSION)
#
# The installer verifies the Ed25519 signature on manifest.json with the key
# below, then checks the artifact's SHA-256 against the signed manifest before
# installing anything. Rerunning it upgrades in place and keeps all state.
set -Eeuo pipefail

REPO="${SPUDSHELL_REPO:-rudrprasad05/spud-tunnels}"
TOKEN="${SPUDSHELL_GITHUB_TOKEN:-}"
VERSION="${SPUDSHELL_VERSION:-}"
CHANNEL="${SPUDSHELL_CHANNEL:-stable}"
RELEASE_PUBKEY='-----BEGIN PUBLIC KEY-----
MCowBQYDK2VwAyEA1Ov2azTK/18+KzvWaQdZeylOqor0Q8edKLtEqRm628M=
-----END PUBLIC KEY-----'

say() { printf '\033[1m==>\033[0m %s\n' "$*"; }
die() { printf 'error: %s\n' "$*" >&2; exit 1; }

[[ $EUID -eq 0 ]] || die "run as root (pipe to 'sudo bash')"
case "$(uname -s)" in
  Linux)
    OS=linux; STATE=/var/lib/spudshell; UPDATE_DIR=/var/lib/spudshell-update; UNIT_DIR=/etc/systemd/system
    UNITS=(spudshell-agent.service spudshell-helper.service)
    command -v systemctl >/dev/null || die "systemd is required"
    tools=(openssl sha256sum) ;;
  Darwin)
    OS=darwin; STATE=/usr/local/var/spudshell; UPDATE_DIR=/usr/local/var/spudshell-update; UNIT_DIR=/Library/LaunchDaemons
    UNITS=(com.spudshell.agent.plist com.spudshell.helper.plist)
    export PATH="$PATH:/usr/bin:/bin:/usr/sbin:/sbin"
    tools=(ssh-keygen shasum launchctl dscl) ;;
  *) die "unsupported operating system: $(uname -s)" ;;
esac
for t in curl tar gzip base64 install "${tools[@]}"; do command -v "$t" >/dev/null || die "$t is required"; done
case "$(uname -m)" in
  x86_64|amd64) ARCH=amd64 ;;
  aarch64|arm64) ARCH=arm64 ;;
  *) die "unsupported architecture: $(uname -m)" ;;
esac
TS="$(command -v tailscale || true)"
if [[ -z "$TS" && $OS == darwin ]]; then
  for p in /opt/homebrew/bin/tailscale /usr/local/bin/tailscale /Applications/Tailscale.app/Contents/MacOS/Tailscale; do
    [[ -x "$p" ]] && { TS="$p"; break; }
  done
fi
if [[ -z "$TS" ]]; then
  echo "warning: Tailscale is not installed. Spudshell only listens on Tailscale addresses." >&2
  echo "         Install it (https://tailscale.com/download) and run 'sudo tailscale up'." >&2
fi

# Disk health needs smartctl (smartmontools); Wake-on-LAN needs ethtool.
# Install them when missing; a failure only disables that feature, so it warns
# and carries on. The helper retries at startup for devices installed earlier.
install_pkg() {
  if command -v apt-get >/dev/null; then
    # --no-install-recommends: Debian recommends a mail server with smartmontools.
    { apt-get update -qq && DEBIAN_FRONTEND=noninteractive apt-get install -y -qq --no-install-recommends "$1"; } >/dev/null
  elif command -v dnf >/dev/null; then dnf install -y -q "$1"
  elif command -v yum >/dev/null; then yum install -y -q "$1"
  elif command -v zypper >/dev/null; then zypper --non-interactive -q install "$1"
  elif command -v pacman >/dev/null; then pacman -S --noconfirm --needed "$1"
  elif command -v apk >/dev/null; then apk add -q "$1"
  else false
  fi
}
pairs=(smartctl:smartmontools:"disk health" ethtool:ethtool:Wake-on-LAN)
[[ $OS == linux ]] || pairs=()
for pair in ${pairs[@]+"${pairs[@]}"}; do
  tool="${pair%%:*}"; rest="${pair#*:}"; pkg="${rest%%:*}"; why="${rest#*:}"
  if ! command -v "$tool" >/dev/null && [[ ! -x "/usr/sbin/$tool" && ! -x "/sbin/$tool" ]]; then
    say "Installing $pkg ($why)"
    install_pkg "$pkg" || echo "warning: could not install $pkg; $why stays off until you install it." >&2
  fi
done

TMP="$(mktemp -d)"; trap 'rm -rf "$TMP"' EXIT
api() { curl -fsSL --proto '=https' --tlsv1.2 -H "Authorization: Bearer $TOKEN" -H "Accept: application/vnd.github+json" "https://api.github.com/repos/$REPO$1"; }

# Resolve the version.
[[ -z "${SPUDSHELL_RELEASE_BASE:-}" || -n "$VERSION" ]] || die "SPUDSHELL_RELEASE_BASE needs SPUDSHELL_VERSION"
if [[ -z "$VERSION" ]]; then
  if [[ -n "$TOKEN" ]]; then
    command -v python3 >/dev/null || die "python3 is required with SPUDSHELL_GITHUB_TOKEN"
    VERSION="$(api "/releases?per_page=30" | CHANNEL="$CHANNEL" python3 -c '
import json, os, sys
rs = [r for r in json.load(sys.stdin) if not r["draft"] and (os.environ["CHANNEL"] == "prerelease" or not r["prerelease"])]
print(rs[0]["tag_name"] if rs else "")')"
  elif [[ "$CHANNEL" == stable ]]; then
    url="$(curl -fsSLI --proto '=https' -o /dev/null -w '%{url_effective}' "https://github.com/$REPO/releases/latest")" \
      || die "cannot reach GitHub releases for $REPO (if the repository is private, set SPUDSHELL_GITHUB_TOKEN)"
    VERSION="${url##*/}"
  else
    VERSION="$(curl -fsSL --proto '=https' "https://api.github.com/repos/$REPO/releases?per_page=30" | grep -m1 '"tag_name"' | sed -E 's/.*"tag_name": *"([^"]+)".*/\1/')"
  fi
fi
[[ "$VERSION" =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z.]+)?$ ]] || die "could not determine a release version (got '$VERSION')"

fetch() { # fetch <asset> <dest>
  if [[ -n "${SPUDSHELL_RELEASE_BASE:-}" ]]; then # local release server (testing)
    curl -fsSL -o "$2" "$SPUDSHELL_RELEASE_BASE/$VERSION/$1" || die "download failed: $1"
  elif [[ -z "$TOKEN" ]]; then
    curl -fsSL --proto '=https' --tlsv1.2 -o "$2" "https://github.com/$REPO/releases/download/$VERSION/$1" || die "download failed: $1"
  else
    local id
    id="$(api "/releases/tags/$VERSION" | NAME="$1" python3 -c '
import json, os, sys
print(next((a["id"] for a in json.load(sys.stdin)["assets"] if a["name"] == os.environ["NAME"]), ""))')"
    [[ -n "$id" ]] || die "release $VERSION has no $1"
    curl -fsSL --proto '=https' --tlsv1.2 -H "Authorization: Bearer $TOKEN" -H "Accept: application/octet-stream" \
      -o "$2" "https://api.github.com/repos/$REPO/releases/assets/$id" || die "download failed: $1"
  fi
}

say "Installing Spudshell $VERSION ($OS-$ARCH) from $REPO"
fetch manifest.json "$TMP/manifest.json"
fetch manifest.json.sig "$TMP/manifest.json.sig"
printf '%s\n' "$RELEASE_PUBKEY" > "$TMP/release.pub"
verify_signature() {
  if [[ $OS == linux ]]; then
    base64 -d < "$TMP/manifest.json.sig" > "$TMP/manifest.sig.bin" 2>/dev/null || die "the manifest signature is malformed"
    openssl pkeyutl -verify -rawin -pubin -inkey "$TMP/release.pub" -in "$TMP/manifest.json" -sigfile "$TMP/manifest.sig.bin" >/dev/null 2>&1
  else
    # macOS's LibreSSL cannot verify Ed25519; its ssh-keygen can. Same key, in
    # SSH form: a fixed header plus the last 32 bytes of the public key.
    local pub
    fetch manifest.json.sshsig "$TMP/manifest.json.sshsig"
    pub="$({ printf '\0\0\0\013ssh-ed25519\0\0\0\040'; sed '/-----/d' "$TMP/release.pub" | base64 -d | tail -c 32; } | base64 | tr -d '\n')"
    printf 'release namespaces="spudshell" ssh-ed25519 %s\n' "$pub" > "$TMP/allowed_signers"
    ssh-keygen -Y verify -f "$TMP/allowed_signers" -I release -n spudshell -s "$TMP/manifest.json.sshsig" < "$TMP/manifest.json" >/dev/null 2>&1
  fi
}
verify_signature || die "the release signature is INVALID; refusing to install"
say "Release signature verified"

grep -q "\"version\": \"$VERSION\"" "$TMP/manifest.json" || die "the signed manifest is for a different version"
expires="$(sed -nE 's/.*"expires": *"([^"]+)".*/\1/p' "$TMP/manifest.json")"
epoch_of() {
  if [[ $OS == linux ]]; then date -d "$1" +%s; else date -j -u -f %Y-%m-%dT%H:%M:%SZ "$1" +%s; fi
}
if [[ -n "$expires" ]] && exp_s="$(epoch_of "$expires" 2>/dev/null)" && (( exp_s < $(date +%s) )); then
  die "the release manifest expired on $expires"
fi
line="$(grep "\"$OS-$ARCH\"" "$TMP/manifest.json" || true)"
[[ -n "$line" ]] || die "release $VERSION has no build for $OS-$ARCH"
file="$(sed -E 's/.*"file": *"([^"]+)".*/\1/' <<<"$line")"
sha="$(sed -E 's/.*"sha256": *"([0-9a-f]{64})".*/\1/' <<<"$line")"
[[ "$file" =~ ^[A-Za-z0-9._-]+$ && ${#sha} -eq 64 ]] || die "the manifest entry for $OS-$ARCH is malformed"
fetch "$file" "$TMP/$file"
if [[ $OS == linux ]]; then sums=(sha256sum); else sums=(shasum -a 256); fi
[[ "$("${sums[@]}" "$TMP/$file" | cut -d' ' -f1)" == "$sha" ]] || die "the artifact does not match the signed checksum; refusing to install"
say "Artifact checksum verified"

mkdir "$TMP/x"
tar -xzf "$TMP/$file" -C "$TMP/x" --no-same-owner
for b in spudshell spudshell-agent spudshell-helper; do [[ -f "$TMP/x/$b" ]] || die "the artifact is missing $b"; done

create_darwin_account() {
  local id=""
  if ! dscl . -read /Groups/spudshell >/dev/null 2>&1; then
    # A free id in the system range, unused by both users and groups.
    for ((id = 300; id < 500; id++)); do
      dscl . -list /Users UniqueID | awk '{print $2}' | grep -qx "$id" && continue
      dscl . -list /Groups PrimaryGroupID | awk '{print $2}' | grep -qx "$id" && continue
      break
    done
    (( id < 500 )) || die "no free system user id"
    dscl . -create /Groups/spudshell
    dscl . -create /Groups/spudshell PrimaryGroupID "$id"
    dscl . -create /Groups/spudshell Password '*'
  fi
  id="$(dscl . -read /Groups/spudshell PrimaryGroupID | awk '{print $2}')"
  dscl . -create /Users/spudshell
  dscl . -create /Users/spudshell UniqueID "$id"
  dscl . -create /Users/spudshell PrimaryGroupID "$id"
  dscl . -create /Users/spudshell UserShell /usr/bin/false
  dscl . -create /Users/spudshell NFSHomeDirectory /var/empty
  dscl . -create /Users/spudshell IsHidden 1
  dscl . -create /Users/spudshell Password '*'
}
if ! id -u spudshell >/dev/null 2>&1; then
  if [[ $OS == linux ]]; then
    nologin="$(command -v nologin || echo /usr/sbin/nologin)"
    useradd --system --home-dir "$STATE" --no-create-home --shell "$nologin" spudshell
  else
    create_darwin_account
  fi
  say "Created the spudshell service account"
fi
install -d -m 0755 /usr/local/bin /etc/spudshell
install -d -m 0755 "$(dirname "$STATE")"
install -d -m 0700 -o spudshell -g spudshell "$STATE"
install -d -m 0755 "$UPDATE_DIR"
[[ -f /etc/spudshell/restart-allowlist ]] || install -m 0644 /dev/null /etc/spudshell/restart-allowlist
[[ -f /etc/spudshell/delete-allowlist ]] || install -m 0644 /dev/null /etc/spudshell/delete-allowlist
if [[ -n "$TOKEN" ]]; then
  umask 027; printf '%s\n' "$TOKEN" > /etc/spudshell/github-token; umask 022
  chown root:spudshell /etc/spudshell/github-token; chmod 0640 /etc/spudshell/github-token
fi
for b in spudshell spudshell-agent spudshell-helper; do
  install -m 0755 "$TMP/x/$b" "/usr/local/bin/.$b.new" && mv -f "/usr/local/bin/.$b.new" "/usr/local/bin/$b"
done
for u in "${UNITS[@]}"; do
  [[ -f "$TMP/x/$u" ]] || die "the artifact is missing $u"
  install -m 0644 "$TMP/x/$u" "$UNIT_DIR/$u"
done
# Let the agent (user spudshell) fetch its HTTPS certificate with `tailscale cert`.
if [[ -n "$TS" ]]; then
  op="$("$TS" debug prefs 2>/dev/null | sed -nE 's/.*"OperatorUser": *"([^"]*)".*/\1/p' | head -1)"
  if [[ -z "$op" ]]; then
    "$TS" set --operator=spudshell >/dev/null 2>&1 && say "Tailscale operator set to spudshell (for HTTPS certificates)" \
      || echo "warning: could not set the Tailscale operator; the UI will use a self-signed certificate" >&2
  elif [[ "$op" != spudshell ]]; then
    echo "warning: Tailscale's operator is already '$op'; the UI will use a self-signed certificate." >&2
    echo "         To use a trusted certificate: sudo tailscale set --operator=spudshell" >&2
  fi
fi
start_services() {
  if [[ $OS == linux ]]; then
    systemctl daemon-reload
    systemctl enable spudshell-helper.service >/dev/null 2>&1
    systemctl restart spudshell-helper.service
    [[ -f "$STATE/device.json" ]] || return 0
    systemctl enable spudshell-agent.service >/dev/null 2>&1
    systemctl restart spudshell-agent.service
  else
    install -d -m 0755 -o spudshell -g spudshell /usr/local/var/log/spudshell
    install -d -m 0755 /etc/newsyslog.d
    printf '%s\n' '/usr/local/var/log/spudshell/agent.log spudshell:spudshell 640 3 1024 * JN' \
      '/var/log/spudshell-helper.log root:wheel 640 3 1024 * JN' > /etc/newsyslog.d/spudshell.conf
    load_daemon com.spudshell.helper
    if [[ -f "$STATE/device.json" ]]; then
      load_daemon com.spudshell.agent
    else
      launchctl disable system/com.spudshell.agent # enabled by init or join
    fi
  fi
}
load_daemon() {
  local i
  launchctl enable "system/$1"
  launchctl bootout "system/$1" >/dev/null 2>&1 || true
  # bootout returns before launchd has finished removing the service.
  for ((i = 0; i < 20; i++)); do
    launchctl bootstrap system "$UNIT_DIR/$1.plist" >/dev/null 2>&1 && return 0
    sleep 0.5
  done
  die "could not start $1; see: sudo launchctl print system/$1"
}
start_services
# On macOS the agent can only listen if its account can query Tailscale.
if [[ $OS == darwin && -n "$TS" ]] && ! sudo -u spudshell env TAILSCALE_BE_CLI=1 "$TS" status --json >/dev/null 2>&1; then
  echo "warning: the spudshell account cannot read Tailscale's status with $TS," >&2
  echo "         or Tailscale is not connected. The agent will not listen until it can." >&2
  echo "         The open-source tailscaled (brew install tailscale) allows this." >&2
fi

if [[ -f "$STATE/device.json" ]]; then
  say "Spudshell $VERSION installed and restarted. Device data was kept."
else
  say "Spudshell $VERSION installed."
  echo
  echo "Next, on this device run ONE of:"
  echo "  sudo spudshell init              # first device: creates your fleet and login"
  echo "  sudo spudshell join <address>    # other devices: joins an existing fleet"
  echo
  echo "The agent starts automatically afterwards. Updates install themselves."
fi
