# Archive: v0.1 documentation

These files are the documentation as it stood under **SRS v0.1** (the
networking-first MVP). They are kept for reference and must not be used as the
current source of truth. The current documents live in `docs/` and follow
[SRS v0.2](../../SRS.md).

| File | What it described | Status under v0.2 |
| --- | --- | --- |
| `SRS.md` | v0.1 requirements: own WireGuard network, coordination/relay, management UI | Superseded by SRS v0.2. Tunnel requirements are condensed into v0.2 Appendix A (deferred to Phase 2). |
| `architecture.md` | Owner/device keys, signed membership, coordinator, `spud0` WireGuard interface | Phase 2 reference. Phase 1 architecture is in `docs/architecture.md`. |
| `networking-runbook.md` | Install, `network init`, invitations, `.spud` DNS, data-plane checks | Phase 2 reference. Phase 1 uses Tailscale; see `docs/networking-runbook.md`. |
| `management-runbook.md` | Management portal backed by the control plane and PostgreSQL | Superseded. v0.2 has no central telemetry store; see `docs/management-runbook.md`. |
| `development.md` | PostgreSQL plus Vite proxy development flow | Superseded by `docs/development.md`. |
| `prompts/build-networking-mvp.md` | Implementation prompt for the networking MVP | Phase 2 reference. Phase 1 prompt is `docs/prompts/build-management-phase1.md`. |
| `README.md` | Repository README at v0.1 | Superseded by the root `README.md`. |
| `WORKFLOW.md` | `.github/WORKFLOW.md` at v0.1 | Superseded. |

Git history also contains these versions (commit `1d1aca3` and earlier).
