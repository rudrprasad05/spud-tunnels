# Plan: storage map with deletion

A per-device, Filelight-style map of disk usage. The owner can move items to a
trash, restore them, or purge them. Linux only; other platforms report
_unsupported_.

## Decisions

- Deletion is allowed only inside folders on a root-owned allowlist. It starts empty.
- Delete moves the item to a trash. Space is freed only on purge. No auto-purge.
- The SRS is amended to permit this.

## SRS changes

- Add requirements STM-001 (map), STM-002 (trash, restore, purge) and STM-003 (guard rails).
- SEC-006: add the storage map operations to the helper's list.
- SEC-007: allow destructive filesystem operations only as defined by STM-002 and STM-003.
- ACT-002 and section 10: add file trash and purge to the permitted mutations.
- Update `security-model.md` and `architecture.md`, which state the helper writes no files.

## Opt-ins (both off by default)

- `storage_map`: scan and show folder and file names. Names can be sensitive.
- `delete_files`: trash, restore and purge.

## Helper operations

`storage.scan`, `storage.trash`, `storage.trash_list`, `storage.restore`, `storage.purge`.

The helper enforces every rule itself. The agent's checks only produce clear messages.

The helper unit changes from `ProtectHome=true` to `ProtectHome=false`, because
the helper cannot otherwise see `/home`. The agent unit does not change.
Self-update already installs changed unit files.

## Scan

- Runs in the background. The UI polls for progress.
- Stays on one filesystem and never follows symlinks.
- Counts allocated blocks and counts hard links once.
- Returns a few levels at a time. Small entries are grouped as "other".
- One scan at a time, with bounded memory (REL-003). Results are kept in memory only.

## Guard rails

Allowlist: `/etc/spudshell/delete-allowlist`, one absolute folder per line. It
is ignored if it is not owned by root or is group- or world-writable.

Refused even if listed:

- `/`, `/home`, `/root`, `/var`, `/srv`, `/mnt`, `/media`, `/opt` themselves.
  A folder below any of these may be listed.
- `/tmp`, `/var/tmp` and everything below them (the helper sees a private `/tmp`).
- `/bin`, `/boot`, `/dev`, `/etc`, `/lib*`, `/proc`, `/run`, `/sbin`, `/sys`,
  `/usr`, `/var/lib` and everything below them.
- Spudshell's and Tailscale's binaries, configuration and state.

Refused targets:

- An allowlisted folder itself. Only its contents can be deleted.
- Anything that is, or contains, a mount point.
- Any path that goes through a symlink. A symlink itself may be trashed; its target is untouched.
- A trash directory.
- An item whose device and inode no longer match the scan.

All path resolution uses `openat2` with `RESOLVE_NO_SYMLINKS` and
`RESOLVE_NO_XDEV`, then acts relative to the open parent directory, so a path
cannot be swapped between check and action. Kernels without `openat2` (before
5.6) are unsupported for deletion.

## Trash

- `<allowlisted folder>/.spudshell-trash/`, owned by root, mode 0700. The helper
  refuses a trash directory with any other owner or mode.
- Trashing is a rename on the same filesystem. Metadata records the original path.
- Restore never overwrites an existing item.
- Purge is permanent and applies only to items in the trash.
- Removing a folder from the allowlist hides its trash. The files stay on disk.

## API and UI

- `GET /storage/map`, `POST /storage/map/scan`, `GET /storage/trash`.
- `POST /actions/trash`, `POST /actions/trash-restore`, `POST /actions/trash-purge`.
- Trash and purge require the device ID and the typed item name. All actions are audited.
- Storage page: sunburst chart (SVG, no new dependency), a list beside it for
  phones, and a trash panel. The delete button appears only for deletable items.
- CLI: `spudshell actions allow-delete <folder> | deny-delete <folder>`.
- The installer creates an empty allowlist.

## Build order

1. SRS and security documents.
2. Guard-rail validation with tests: root, protected paths, symlinks, mounts, swapped paths.
3. Helper scan, then trash, restore and purge, with tests in temporary directories.
4. Settings, API, audit and CLI.
5. UI.
6. `make check`, `make test`, and a manual run.
