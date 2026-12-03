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
