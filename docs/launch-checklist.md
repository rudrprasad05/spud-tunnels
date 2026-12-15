# Launch checklist (owner steps)

Everything below needs your accounts or your hardware. Do it in order. Commands assume the repository `rudrprasad05/spud-tunnels` and the GitHub CLI (`gh auth login` done).

## 1. Push the code

```bash
cd tunnels
git push -u origin phase1-management
gh pr create --base main --head phase1-management --title "Phase 1: self-update, release pipeline, alert email" --fill
# wait for CI to pass, then
gh pr merge --merge
git checkout main && git pull
```

## 2. Decide repository visibility

Devices download releases anonymously, which only works if the repository is **public**.

- **Public (recommended):** `gh repo edit rudrprasad05/spud-tunnels --visibility public --accept-visibility-change-consequences`
  Check first that the history holds no secrets (`.env` is git-ignored; `git log -p | grep -i -E "re_|password|secret"` to be sure).
- **Private:** create a fine-grained token (GitHub → Settings → Developer settings → Fine-grained tokens) with access to this one repository and **Contents: Read-only**. Pass it to the installer as `SPUDSHELL_GITHUB_TOKEN=<token>` (step 6). It is saved to `/etc/spudshell/github-token` (root:spudshell, 0640) and used for update checks. Tokens expire; renew it and rewrite that file on each device before expiry.

## 3. Add the signing key to GitHub

The key was generated on your machine at `~/.config/spudshell-release/release.key` (its public half is committed as `internal/release/keys/release.pub`).

```bash
gh api -X PUT repos/rudrprasad05/spud-tunnels/environments/release
gh secret set RELEASE_SIGNING_KEY --env release --repo rudrprasad05/spud-tunnels < ~/.config/spudshell-release/release.key
```

Then in GitHub → Settings → Environments → `release` → Deployment branches and tags → **Selected branches and tags** → add rule `v*` (type: tag). Optionally add yourself under *Required reviewers* for a one-click approval per release.

**Back up the key offline** (encrypted USB or password manager vault). If it is lost, devices cannot be updated until each one is reinstalled with a new key.

## 4. Protect release tags

GitHub → Settings → Rules → Rulesets → New tag ruleset: target `v*`, restrict creations, updates and deletions, bypass list: only you. Turn on 2FA on your account if it is not on.

## 5. Tailscale

1. Admin console (login.tailscale.com) → DNS: enable **MagicDNS** and **HTTPS Certificates**.
2. On each device: install Tailscale and run `sudo tailscale up`.
3. Machines page → each always-on device → **Disable key expiry**.

## 6. Cut the first release

```bash
git tag v0.3.0
git push origin v0.3.0
gh run watch          # the Release workflow; about 5 minutes
gh release view v0.3.0
```

## 7. Install

First device:

```bash
curl -fsSL https://github.com/rudrprasad05/spud-tunnels/releases/latest/download/install.sh | sudo bash
sudo spudshell init          # password, authenticator QR, recovery codes, data sources
```

Open `https://<device>.<tailnet>.ts.net:7443` from your phone or laptop (on the tailnet) and sign in. Get a pairing code on the Devices page (or `sudo spudshell pair`).

Each other device:

```bash
curl -fsSL https://github.com/rudrprasad05/spud-tunnels/releases/latest/download/install.sh | sudo bash
sudo spudshell join <first-device>.<tailnet>.ts.net      # enter the pairing code
```

Turn data sources on per device in Device → Settings (metrics give CPU, memory, disks and temperatures).

Run `sudo spudshell doctor` on any device that misbehaves.

## 8. Alert email (optional)

1. resend.com: verify a sending domain, create an API key with **Sending access** only.
2. Fleet → Settings → Alert delivery: paste the key, sender (on the verified domain), your address, Save, turn Email alerts on, **Send test alert**.
3. Real-alert check: power off one device for ~10 minutes. You should get exactly one "offline" email, and a "resolved" email after it is back.

## 9. Canary

Pick one device as the canary: Device → Settings → Updates → Wait before installing → *No wait*. Set the others to 6 or 24 hours.

## 10. Every release after that

```bash
git tag v0.3.1 && git push origin v0.3.1
```

Devices install it within about an hour (plus their wait). Watch Fleet → Settings → Update policy, or `spudshell update status` on a device.

## 11. Fill in

- `SECURITY.md`: your security contact address.
