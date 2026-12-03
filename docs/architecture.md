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

The current transport boundary is deliberately narrow: the coordinator's
enrollment API handles signed control state and never receives WireGuard
private keys or tunnel payloads. The Linux agent owns the future `CAP_NET_ADMIN`
WireGuard/DNS integration; it retains and reports cached state during a
coordination outage. The default stable overlay allocation is deterministic
from the immutable device ID and conflict checks are exposed to the privileged
integration layer.

Run the coordinator as `cmd/control` behind a TLS reverse proxy. Set
`SPUDSHELL_CONTROL_ADDR` and `SPUDSHELL_CONTROL_STATE`; persistent state is
minimal and root-owned. The public service must not be used as a VPN
concentrator. Relay packets, when enabled by the transport layer, must remain
opaque encrypted WireGuard datagrams.

This repository intentionally does not claim completion for kernel WireGuard
interface programming, NAT hole punching, split-DNS installation, or relay
forwarding until those privileged/integration tests are available. Those are
the remaining transport work, not mocked behavior hidden behind the CLI.
