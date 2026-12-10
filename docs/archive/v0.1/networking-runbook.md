# Networking MVP runbook

Build release artifacts on a trusted builder and publish the tarball plus
`SHA256SUMS` to a versioned GitHub release. On each Fedora or Debian host,
install WireGuard tools and ensure `/dev/net/tun` exists, then run the release
installer with `SPUDSHELL_VERSION` set. The installer verifies the checksum,
uses a dedicated `spudshell` system user, and preserves `/var/lib/spudshell`.

On the first host:

```text
spudshell network init --name spud --device-name fedora --control https://control.example
spudshell invite create --expires 10m
```

Paste the printed value into the second host's secret prompt:

```text
spudshell join --device-name debian --control https://control.example
spudshell status
spudshell peers
```

The expected checks are `getent hosts debian.spud`, `ping -c 3 debian.spud`,
`ssh user@debian.spud`, and `curl http://debian.spud:<test-port>/`, followed by
the reciprocal checks from Debian. Do not record real invitations, keys,
usernames, addresses, or public domains in test output.

During a coordination outage, already cached signed membership remains
available locally; new enrollment, undiscovered endpoints, and new revocations
wait for coordination. A reachable peer must receive a revocation before it
can enforce it. Rename with `spudshell device rename debian debian-lab` and
revoke with `spudshell device revoke <device-id>`.

The current service is intentionally conservative: its readiness endpoint
reveals only liveness, and its enrollment endpoint accepts signed invitations
and public device keys only. Production deployment requires a TLS reverse
proxy with certificate validation and a firewall allowing only the chosen
coordination/relay ports; never expose the dashboard or SSH solely for
Spudshell.

## Starting the Linux data plane

Install `iproute`/`iproute2` and `wireguard-tools`. The agent requires
`CAP_NET_ADMIN` and `CAP_NET_RAW`. The supplied systemd service grants those
capabilities to the `spudshell` service account and sets:

```text
SPUDSHELL_STATE_DIR=/var/lib/spudshell
SPUDSHELL_INTERFACE=spud0
SPUDSHELL_WG_PORT=51820
```

For repository development, build first and start the binary with sufficient
privileges while retaining the same state directory as the CLI and API:

```bash
make build
sudo env SPUDSHELL_STATE_DIR=/tmp/spudshell-fedora \
  SPUDSHELL_INTERFACE=spud0 SPUDSHELL_WG_PORT=51820 \
  ./bin/agent
```

Restart the API after changing its environment. `make dev` starts the API and
dashboard but deliberately does not start the privileged networking agent.

Verify the local data plane with:

```bash
ip -brief address show spud0
OVERLAY=$(SPUDSHELL_STATE_DIR=/var/lib/spudshell spudshell status | sed -n 's/^overlay=//p')
ip route get "$OVERLAY"
sudo wg show spud0
curl http://127.0.0.1:8080/api/v1/network/status
curl http://127.0.0.1:8080/api/v1/network/peers
```

The assigned address must appear on `spud0`; it must not route through the
ordinary default gateway. Linux may display the device's own overlay address as
`local ... dev lo`; that is also correct once the address is assigned to
`spud0`. A remote peer's address must resolve through `spud0`. A peer becomes
`connected/direct` only after a recent WireGuard handshake. Before that it is
reported as `waiting_for_endpoint` or `connecting`, and an agent/configuration
failure is reported as `error`.

The current MVP rendezvous advertises the heartbeat's observed public IP with
the configured WireGuard UDP port. At least one side must therefore have that
UDP port reachable (for example through a firewall rule/port forward), or both
NATs must preserve a usable mapping. STUN-style UDP endpoint discovery and an
encrypted relay are not implemented yet, so two restrictive/symmetric NATs may
remain in `connecting` even though local interface setup is healthy.

When TLS is terminated by a reverse proxy on the coordinator host, set
`SPUDSHELL_TRUST_PROXY=true` only if the coordinator cannot be reached without
that proxy and the proxy overwrites `X-Forwarded-For`. Otherwise endpoint
discovery will record the proxy address or accept spoofed forwarding headers.
