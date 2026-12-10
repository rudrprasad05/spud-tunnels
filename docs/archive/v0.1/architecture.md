# Spudshell networking MVP architecture

The MVP stores a versioned `identity.json` under `/var/lib/spudshell` (or
`SPUDSHELL_STATE_DIR` for tests and unprivileged development). It is written
atomically with mode `0600`. The first device creates an Ed25519 owner key and
device key. Device UUIDs are random and never derived from editable names.

Membership is a canonical JSON document signed by the owner. Coordinators may
store and distribute it, but devices verify the signature, version, network
ID, and revocation state before accepting it. Invitations contain only a
network scope, owner public key, random nonce, expiry, and owner signature;
the coordinator marks a nonce used while holding its redemption lock. Private
keys never leave a device and invitation values are read from a secret prompt.

The coordinator's enrollment API handles signed control state and never
receives WireGuard private keys or tunnel payloads. After enrollment, the Linux
agent idempotently creates `spud0`, assigns the device's stable `/32` address,
configures WireGuard peers, and installs peer `/32` routes. It sends signed
heartbeats to exchange observed endpoints and uses recent WireGuard handshakes
to distinguish `connecting` from `connected`. Last known endpoints are cached
locally so an agent restart does not require an available coordinator.

The agent needs `CAP_NET_ADMIN` and `CAP_NET_RAW`; the systemd unit grants only
those ambient capabilities to its dedicated service account. Development runs
without those capabilities fail explicitly instead of reporting enrollment as
connectivity. Overlay addresses are deterministically assigned inside the
RFC 6598 `100.64.0.0/10` range.

Run the coordinator as `cmd/control` behind a TLS reverse proxy. Set
`SPUDSHELL_CONTROL_ADDR` and `SPUDSHELL_CONTROL_STATE`; persistent state is
minimal and root-owned. The public service must not be used as a VPN
concentrator. Relay packets, when enabled by the transport layer, must remain
opaque encrypted WireGuard datagrams.

Kernel WireGuard interface programming and direct endpoint exchange are
implemented. Split-DNS installation, robust NAT discovery, and encrypted relay
forwarding remain future transport work. Direct connectivity therefore still
depends on the observed address and configured WireGuard port being reachable.
