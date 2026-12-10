# Implementation prompt: rebuild the management UI on the Kana-derived design system

You are working in the Spudshell repository. Replace the current SvelteKit dashboard in `web/dashboard` with a React 19 + Vite single-page app that follows `docs/ui-design.md` exactly. Do not stop at a design, a scaffold, a style guide page or a list of suggestions. Implement, verify and document a working UI.

Read these first:
- `docs/ui-design.md`: the look, components, interaction rules and stack. **This is the spec for this task.**
- `docs/SRS.md` §5.4, §5.5 and §9: UI requirements, including UI-001 to UI-012 and WID-001 to WID-008.
- `docs/architecture.md` §2: the hub-and-proxy model and the target API shape.
- `web/dashboard/src/lib/api.ts` and `internal/httpapi/management.go`: the API that exists today.

If the owner gives you a path to their Kana platform repository, treat its `frontend/src/components/ui`, `components/kana` and `components/shell` as the visual reference, and port those primitives directly. Port them; don't import them. Spudshell must not depend on the Kana repository. Otherwise, build them from `docs/ui-design.md` alone.

## Scope

This is a **frontend-only** change.
- Do not modify Go code, the API, migrations or the networking code.
- Where the UI needs data the backend does not provide yet, use typed fixtures (see "Unbuilt features").
- Keep Makefile and script compatibility. If something must change there, make the smallest change possible.

## Required outcome

1. **Stack:** as in `docs/ui-design.md` §12.
   - React 19, Vite and TypeScript (strict).
   - Tailwind CSS 4, with the tokens from §1.1 defined once in the global stylesheet.
   - shadcn/ui components on Radix primitives.
   - TanStack Query and TanStack Table; React Hook Form and Zod; `cmdk`, `lucide-react`, `sonner`, `@dnd-kit`, `qrcode.react`.
   - Client-side routing with React Router (no SSR, no Next.js).
   - Remove SvelteKit, its adapter and config, `svelte-check`, and `chart.js`.
2. **Build contract:**
   - Keep npm, `package-lock.json`, `.nvmrc` and the existing Node and npm engine versions.
   - Keep these npm script names working, because `Makefile` and `scripts/dev.sh` call them: `dev`, `build`, `check` (type-check plus lint), `format`.
   - The static output still goes to `web/dashboard/build/`, with an `index.html` that also works as the SPA fallback.
   - The Vite dev server still proxies `/api` and `/health` to `DASHBOARD_API_PROXY_TARGET`, defaulting to `http://127.0.0.1:8080`.
   - `make build`, `make lint`, `make check`, `make dev` and `make dev-web` keep working.
3. **Self-hosted assets (UI-012):**
   - Fraunces, Inter and JetBrains Mono come from npm font packages (for example `@fontsource-variable/*`) and are bundled into the build.
   - No request to Google Fonts, any CDN, analytics or any other third-party origin, at build time or at runtime.
4. **Design system:**
   - Implement the tokens, the `container-page`, `eyebrow`, `figures` and `leader` utilities, and the type scale from `docs/ui-design.md` §1.
   - Implement the primitives: `Page`, `PageHeader`, `Panel`, `StatCard`, `Segmented`, `EmptyState`, `LoadingRows`, `ErrorBanner`, `Initials`, the brand mark and wordmark (§11, using the plate-mark construction as the placeholder), and the shadcn components listed in §12.
   - No raw hex colours outside the token definitions.
5. **Shell (§2):**
   - Fixed 232px sidebar with grouped navigation (Overview; Device; Fleet) and the active-item treatment.
   - Below 1024px, the sidebar becomes a left drawer.
   - Top bar with breadcrumbs, a ⌘K/Ctrl+K command palette and an alerts bell with a count.
   - State banners under the top bar.
   - Account menu showing "Owner" and "via `<hub>`". The hub name comes from `/api/v1/system/info` or the local device.
6. **Device switcher (§3):**
   - Command-list popover with a "Fleet overview" entry plus every device, each with initials, a status dot and a check mark on the current one.
   - Asks before discarding unsaved edits.
   - The device is in the URL: `/` is the fleet overview and `/d/:deviceId/<page>` are device pages.
   - Remembers the last device in `localStorage` (non-sensitive IDs only).
   - Redirect the old `/management/devices` and `/management/devices/:deviceId` routes to the new ones.
7. **Pages (§4).** Every device page uses the same layout, with a PageHeader carrying the `DEVICE · OS/ARCH` eyebrow.
   - **Fleet overview** (`/`):
     - StatCards: online count, active alerts, updates pending, reboots required.
     - An exceptions panel (offline, stale, high CPU, memory or storage, failed items), followed by the device `DataTable`, which becomes cards on mobile.
   - **Device → Dashboard:** the default widget layout built from real metrics, plus fixture-backed widgets. Includes the edit mode from §8: drag and resize with dnd-kit, an Add widget sheet, guarded Save/Cancel and Reset to default. In this task the layout persists to `localStorage` and is marked as a fixture, because WID-004 storage on the device is backend work.
   - **Metrics:** `Segmented` range (`1h 6h 24h 7d 30d`, mapped to the existing `range` parameter), a StatCard row, and charts per §7.
     - Use uPlot themed with tokens, or token-styled SVG.
     - Draw time axes, a hover or tap crosshair, and gaps as breaks.
     - Never plot missing values as zero.
     - Show unsupported sensors (temperature, fans) as *unsupported* (MET-005).
   - **Logs:**
     - A filter bar with source, search, limit and time range, whose state lives in the URL. On mobile the filters collapse into a "Filters" sheet.
     - Mono 12px lines with timestamp and source columns and severity badges.
     - Data comes from the existing logs endpoint.
   - **Docker, Services & checks, OS status, Updates, Links, Diagnostics, Settings:** these follow §4 and §6. They are fixture-backed except where real data exists. Diagnostics shows the real system info and agent version in `leader` spec lines.
   - **Fleet → Alerts, Fleet → Updates, Fleet → Settings** (alerts, security, update policy): fixture-backed.
   - **Login and TOTP screens (§10):** build them as routes. They are fixture-backed and **do not gate the app yet**, because the session API does not exist. Put all authentication-state logic behind one module, so that gating can be switched on later without touching pages.
8. **Status language (§5):**
   - One `status.ts` mapping is used by badges, dots, the switcher, tables and widgets.
   - Map the existing `DeviceStatus` values:
     - `online` → success;
     - `degraded` → warning;
     - `offline` and `error` → destructive;
     - `provisioning` → accent ("Provisioning");
     - `enrolled` → muted ("Enrolled · no data").
   - `stale: true` overrides the base state with a warning "Stale · <age>", using `lastSeenAt`.
   - Ages are relative, and hovering or tapping shows the absolute time.
9. **Interaction rules (§6):**
   - Edits open in right-side sheets; dialogs are only for confirmations.
   - Guarded Save, and a confirmation before discarding changes.
   - Toggles save optimistically and roll back with a toast on failure.
   - Results are reported with Sonner toasts.
   - `DataTable` keeps filters in the URL, has "Clear all filters" and "Refresh", and shows a "Showing X–Y of N records" footer with 10/20/50/100 page sizes.
   - **Reboot:** a destructive AlertDialog showing the device name and ID, with **Reboot** enabled only when the typed name matches. It calls the existing `POST /api/v1/devices/:id/actions/reboot` with exactly `{"action":"reboot"}`. Afterwards the device shows the maintenance state until it reports back.
   - The command palette jumps to every device and to every page of the current device, and offers "Check for updates" and "Send test alert" (fixture or toast until those APIs exist).
10. **Data layer:**
    - Every request goes through one `src/lib/api.ts` module: typed, with relative URLs, timeouts, and `credentials: "same-origin"`. Carry over the existing types.
    - Use TanStack Query, polling the fleet and the selected device every 15 seconds and pausing while the tab is hidden.
    - Every panel shows the age of its data and a stale indicator (UI-008).
    - API failure shows the "Can't reach the Spudshell agent" banner and keeps the last data visible, marked stale.
    - Do not store tokens or secrets in the browser. Development runs without `SPUDSHELL_MANAGEMENT_TOKEN`. Note this in the docs.
11. **Mobile (§9):**
    - Everything in SRS UI-009 works at 360px wide.
    - Touch targets are at least 40px, nothing requires hover, and tables turn into cards.
    - Respect `prefers-reduced-motion`.
12. **Accessibility:**
    - Semantic landmarks and labelled icon buttons.
    - Visible focus rings using the `ring` token.
    - Keyboard-reachable navigation, switcher, palette and dialogs.
    - Status is never conveyed by colour alone; always pair it with text.

## Unbuilt features

Follow Kana's convention:
- Put fixture data in `src/fixtures/*.json`, typed against the same TypeScript types the real API will use.
- Wrap fixture-fed areas in a visible `DummyBanner` or `DummyZone` ("Sample data — not connected yet").
- Fixtures must contain no real hostnames, IPs, tailnet names, email addresses, keys or tokens. Use names like `pi-home`, `nas` and `macbook`, and documentation IP ranges.
- When an endpoint later exists, switching from the fixture to the real data must only change `api.ts`.

## Required verification

Run and report the exact commands and results:
- `npm ci` (or `npm install` when the lock file changes), `npm run check` and `npm run build` in `web/dashboard`;
- `make lint` and `make build` from the repository root.

Also verify:
- **No external requests:** search `build/` for `fonts.googleapis`, `fonts.gstatic`, `cdn` and absolute `http(s)://` asset URLs. Report anything found.
- **No raw colours:** search `src/` for hex colours outside the token stylesheet.
- **Against a running API** (`make dev`, without a management token):
  - the fleet overview, a device's metrics and logs load real data;
  - a stopped API shows the unreachable banner while keeping stale data;
  - reboot is refused until the name matches. Use a dry run or a development device; never reboot the development machine.
- **Screenshots:** capture the fleet overview, a device dashboard, metrics, logs, the switcher open, the reboot dialog and login at 360px, 768px and 1280px wide, using a headless browser if one is available. List them in the handoff. If no browser is available, say so; do not claim visual verification.
- `git diff --check` passes.

## Documentation

- Update `README.md`: the layout entry for `web/dashboard/`, and any npm or dev commands that changed.
- Update `docs/development.md`: UI development workflow, fixtures, and running without a management token.
- Update `docs/ui-design.md`: change its **Status** line to reflect what is implemented, and record any deviation from the spec with the reason.
- List changed files, dependencies added (with versions), what is real and what is fixture-backed, and remaining gaps.

Do not broaden scope into backend features. The task is complete when the new UI builds, serves the existing real data in the Kana-derived design, works on a phone-width screen, and clearly marks everything that is still sample data.
