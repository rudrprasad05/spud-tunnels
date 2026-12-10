# Spudshell UI design system

**Source of truth for requirements:** [SRS v0.2](SRS.md) §5.4, §5.5 and §9. This document is the source of truth for **how the UI looks and behaves**. Change a rule here before changing it in code.

**Origin:** Spudshell adopts the design system of the owner's Kana platform ("Mise en place"): the same tokens, type, spacing, shell, components and interaction rules. They are adapted from a restaurant product to a fleet-monitoring product. Everything Spudshell needs is copied into this document, so the Kana repository is not a dependency.

**Status:** implemented as a first version in `web/dashboard` (React 19 + Vite + Tailwind 4, December 2026): tokens, shell, device switcher, status language, command palette, DataTable, charts, widget editor, and all pages in §4. Real data: fleet, device summary, metrics and history, logs, reboot. Fixture-backed and marked as sample data: alerts, Docker, services and checks, OS status, updates, links, settings, dashboard layout storage, and sign-in. See "Deviations" at the end of this document.

## 1. Look

- **Light theme only,** the same as Kana. Dark mode is a possible later addition (§13) and is not in Phase 1.
- **Fonts:**
  - **Fraunces** (display: headings and stat values);
  - **Inter** (UI text);
  - **JetBrains Mono** (figures, IDs, versions, log lines).

  All three are **self-hosted** in the agent binary. The UI must make no requests to Google Fonts or any CDN (SRS §4.2: no third-party calls, and it works on a tailnet without internet). All three fonts are under the SIL Open Font License, which is compatible with open-source distribution.
- **Base text:** 14px with 22px line height, antialiased. `h1`–`h3` use the display font at weight 600 with `text-wrap: balance`.
- **Icons:** Lucide, with a stroke width of 1.75.

### 1.1 Tokens

These are copied from Kana unchanged. Spudshell deliberately keeps Kana's palette (decided 2026-12-10), so the two products share one visual identity. Define the tokens once in the global stylesheet; components never use raw hex values.

| Token | Value | Use |
| --- | --- | --- |
| `background` | `#fbf8f3` | Page |
| `foreground` | `#1c1917` | Text |
| `card` / `popover` | `#ffffff` | Surfaces |
| `primary` | `#b5452a` | Brand, active nav, primary buttons, chart line |
| `primary-foreground` | `#ffffff` | |
| `secondary` / `muted` | `#f4eee4` | Quiet surfaces, segmented controls |
| `muted-foreground` | `#78716c` | Secondary text |
| `accent` | `#fbede7` | Active nav background, chart fill |
| `accent-foreground` | `#8f3520` | |
| `destructive` / `-soft` | `#b91c1c` / `#fdecec` | Offline, failed, critical |
| `success` / `-soft` | `#4d7c0f` / `#eef6e0` | Online, healthy, passed |
| `warning` / `-soft` | `#a16207` / `#fdf3dc` | Stale, degraded, pressure, relayed |
| `border` / `input` | `#e8e0d2` | Lines |
| `ring` | `#b5452a` | Focus |
| `crust` / `crust-line` | `#eadfcf` / `#c9b99a` | Placeholder art |

Radii: `sm` 6px, `md` 8px, `lg` 12px (cards), `2xl` 22px.

### 1.2 Spacing and layout

| Variable | Value |
| --- | --- |
| Sidebar width | 232px |
| Top bar height | 56px |
| Content width | 1040px. Fleet overview and dashboards may use a wider width (up to 1280px) to fit the widget grid |
| Gutter | 32px (16px below 768px) |
| Page padding | 32px top, 48px bottom |
| Card padding | 20px |
| Gap between blocks | 24px |

Utilities, as in Kana:

| Utility | Purpose |
| --- | --- |
| `container-page` | Page width and padding |
| `eyebrow` | 10.5px, bold, 0.08em tracking, uppercase |
| `figures` | Mono, weight 500, tabular numbers. Use for every metric value, percentage, byte count, version and ID |
| `leader` | Dotted leader line. Spudshell uses it for key/value spec lines (`Kernel ······ 6.18.8`) instead of menu prices |

Every screen uses the `Page`, `PageHeader` and `Panel` primitives instead of per-screen spacing.

## 2. Shell

The shell has the same structure as Kana's `AppShell`:

```
┌────────────┬──────────────────────────────────────────────────────┐
│ ◉ spudshell│ Fleet / pi-home / Logs            [⌘K]  [🔔 3]       │  ← top bar 56px
│ ┌────────┐ ├──────────────────────────────────────────────────────┤
│ │PH pi-h…│ │ ⚠ Viewing cached data from 4 min ago — pi-home is   │  ← state banner
│ │linux/a…│ │   unreachable from nas                               │
│ └────────┘ │                                                      │
│ Overview   │  DEVICE · LINUX/ARM64                                │
│ DEVICE     │  pi-home                       [Reboot] [⋯]          │  ← PageHeader
│  Dashboard │  Raspberry Pi 4 · up 12d · v1.4.0                    │
│  Metrics   │                                                      │
│  Logs      │  ┌Panel┐ ┌Panel┐ ┌Panel┐                             │
│  Docker    │  └─────┘ └─────┘ └─────┘                             │
│  Services  │                                                      │
│  OS status │                                                      │
│  Updates   │                                                      │
│  Links     │                                                      │
│  Diagnost… │                                                      │
│  Settings  │                                                      │
│ FLEET      │                                                      │
│  Alerts    │                                                      │
│  Updates   │                                                      │
│  Settings  │                                                      │
│────────────│                                                      │
│ (O) Owner  │                                                      │
│  via nas   │                                                      │
└────────────┴──────────────────────────────────────────────────────┘
```

- **Sidebar:** card surface with a right border, fixed on screens 1024px and wider. Below that it becomes a left drawer (a Sheet) opened from a menu button in the top bar.
- **Nav items:**
  - Each item is 36px tall with 13px text and a 16px icon.
  - The active item has an `accent` background, `accent-foreground` text, a primary-coloured icon, and a 3px primary bar on its left edge.
  - Groups have `eyebrow` headings.
- **Device switcher:** this is the SRS UI-004 scope selector, Kana's workspace switcher repurposed (§3).
- **Account menu** at the bottom of the sidebar:
  - shows initials, "Owner", and "via `<hub name>`" (the device you are logged into);
  - contains **Security** (password, TOTP, recovery codes) and **Sign out**.
- **Top bar:**
  - breadcrumbs (`Fleet / <device> / <page>`);
  - the command palette;
  - an **alerts bell** with an active-alert count. In Spudshell the bell is real: it opens a popover listing active alerts that links to Fleet → Alerts.
- **Banners** go directly under the top bar, full width, 12px bold text, using the soft tone colours:
  - *Hub unreachable* (warning): Kana's offline banner, reworded as "Can't reach the Spudshell agent on `<hub>`."
  - *Device stale or unreachable from this hub* (warning), with the data's age.
  - *Listening outside Tailscale* (destructive, persistent; UI-002).
  - *Update failed or rollout halted* (destructive), linking to Updates.

## 3. Device switcher

This is Kana's workspace switcher, adapted:

- **Trigger:** a bordered row containing the device's initials, its display name, a subtitle (`os/arch · state`) and a chevron.
- **Popover:** a Command list (`Find a device…`).
  - The **Fleet** group has a single "Fleet overview" entry, like Kana's platform entry. It uses dark initials.
  - The **Devices** group lists every paired device with initials, name, a coloured status dot (§5) and a check mark on the current device.
  - Offline and unreachable devices stay selectable, and open in their stale or offline state.
- **Footnote:** "Switching keeps you signed in. Data always comes from the selected device."
- **Unsaved edits:** switching asks before discarding them (Kana's `useConfirmDiscard`).
- **URL scheme:** the selected device lives in the URL (`/d/<deviceId>/logs`), so links and bookmarks name a device. Spudshell remembers the last device per browser, as Kana remembers the last workspace.

## 4. Pages

All device pages share one layout (SRS §9.4):

- **PageHeader:** the eyebrow shows `DEVICE · OS/ARCH`. The title is the display name. The description shows hardware, uptime and version. Actions are on the right.
- **Body:** a grid of `Panel`s with 24px gaps.
- **Fleet overview:**
  - Exceptions come first (UI-010): a row of `StatCard`s (devices online, active alerts, updates pending, reboots required).
  - Below them is an exceptions panel, then the device table (`DataTable`). It becomes cards on phones.
- **Metrics:** `Segmented` time range (`1h 6h 24h 7d 30d`), a `StatCard` row for current values, and chart panels.
- **Logs:**
  - A full-width filter bar (source, unit or container, severity, time range, search). Filters live in the URL.
  - Log lines use the mono font at 12px with timestamp and source columns, and severity uses the badge tones.
- **Docker, Services & checks, Updates:** `DataTable` with row details opened in a right-side sheet.
- **Diagnostics:** key/value spec lists using the `leader` style.

## 5. Status language

Status uses one mapping everywhere: badge, dot, switcher, table and widget. It implements SRS UI-007 and §9.3.

| State | Badge variant | Dot | Wording |
| --- | --- | --- | --- |
| Online / healthy / passing | `success` | green | "Online" |
| Degraded / resource pressure / stale | `warning` | amber | "Stale · 4 min" |
| Relayed connection | `warning` | amber | "Relayed" |
| Direct connection | `success` | green | "Direct" |
| Offline / failed / critical | `destructive` | red | "Offline · 12 min" |
| Unreachable from this hub | `warning` | amber outline | "Unreachable from nas" |
| Management disabled | `muted` | grey | "Collection off" |
| Unsupported | `outline` | none | "Unsupported on macOS" |
| Updating / rebooting (maintenance) | `default` (accent) | pulsing primary | "Updating to v1.5.0" |

- Never show `0`, `—` or an empty chart for disabled, unsupported or unreachable data (MET-005, WID-007). Use the empty-state primitive with the state's wording instead.
- Ages are always shown as relative times ("4 min ago"). Hovering, or tapping on a phone, shows the absolute time.

## 6. Interaction rules (from Kana)

- **Sheets and dialogs:**
  - Create and edit open a **right-side sheet**: health checks, service links, alert rules, watched units, peer address.
  - **Dialogs** are only for confirmations and one- or two-field actions: pairing code, mute duration, keep or delete data.
- **Guarded saving:**
  - Save is disabled until the form has changes.
  - Leaving with unsaved edits asks whether to discard them.
- **Toggles** (collection opt-ins, alert rules, auto-update) **save immediately** and roll back with a toast if saving fails.
- **Reboot confirmation:** a destructive `AlertDialog` showing the device name and ID, with a text field that must match the display name before **Reboot** is enabled (ACT-003).
- **Command palette** (⌘K / Ctrl+K): jump to any device, to any page for the current device, and run "check for updates" or "send test alert".
- **Toasts** (Sonner) for results of background actions: update queued, test alert sent, saved.
- **Forms:** React Hook Form with Zod schemas, plus the shared form-field components.
- **Tables:**
  - `DataTable` with a table config (columns, search, filters, row actions, empty state).
  - Filters live in the URL, and every table has "Clear all filters" and "Refresh".
  - Footer: "Showing 1–20 of 128 records", with 10/20/50/100 rows per page.
  - Logs page in the API, never in the browser.

## 7. Charts

- **Visual language:** the same as Kana's `LineChart`.
  - Light gridlines in `border`, a 2px `primary` line, and an `accent` area fill at 70% opacity.
  - Axis labels use `figures` at 10px in `muted-foreground`.
  - Bars use `accent`, with the peak bar in `primary`.
- **What monitoring adds:**
  - time axes;
  - a hover or tap crosshair showing value and time;
  - threshold lines (dashed, `warning` or `destructive`, labelled from alert rules);
  - gaps drawn as breaks, never interpolated to zero.
- **Multiple series** (for example per-core CPU or several filesystems): primary first, then `warning`, `success` and `muted-foreground`, with a legend. Keep to four or fewer series per chart.
- **Implementation:** a small library is allowed (for example uPlot) if it is styled entirely through the tokens and ships inside the binary. `chart.js` with default styling is not acceptable.

## 8. Dashboard widgets (SRS §5.5)

- **Widgets are `Panel`s:** title, optional description, and a `⋯` menu with Configure, Duplicate and Remove. All share the same 20px padding and 12px radius.
- **Grid:** 12 columns on wide screens, 6 on tablets, 1 on phones. Widgets snap to column spans and row units. On a phone, widgets stack in reading order.
- **Edit mode:**
  - Page action **Edit dashboard** shows drag handles and resize corners, with an **Add widget** button that opens a sheet listing the catalog with previews.
  - **Save** and **Cancel** follow the guarded-saving rule.
  - Drag and drop uses dnd-kit, as Kana's sortable list does.
- **Empty dashboard:** an `EmptyState` with an **Add widget** action and a **Use default layout** action.

## 9. Mobile (SRS UI-009)

- **Breakpoints:** gutters are 16px below 768px. Below 1024px the sidebar becomes a drawer.
- **Tables become cards:** each row turns into a card with the primary field, a status badge and two or three key values.
- **Touch targets** are at least 40px. Hover is never required; every tooltip is also reachable by tap.
- **Must work at 360px wide:**
  - login and TOTP;
  - fleet overview;
  - device switcher;
  - alerts;
  - logs (filters collapse into a "Filters" sheet);
  - updates;
  - reboot confirmation.

## 10. Authentication screens

These follow Kana's full-page pattern: a centred brand mark above a single card at most 400px wide, on the `background` colour.

- **Login:** password field, then a TOTP step (a six-box code input that accepts paste), with a link to "Use a recovery code".
- **First-run TOTP enrolment** in the UI (if `init` deferred it): QR code (`qrcode.react`), the secret in `figures`, a confirmation code field, and recovery codes shown once with **Copy** and **Download** buttons.
- **Session expired:** returns to login and then back to the page you were on (Kana's `?next=` pattern).

## 11. Brand

- **Wordmark:** "spudshell" in Fraunces at 22px, weight 600, lowercase, the same treatment as "kana".
- **Mark:** a simple geometric mark in the same style as Kana's plate mark: a small rounded *spud* outline in `primary` with an inner dot. The exact mark is an open design item. Until it exists, use Kana's plate-mark construction.
- **Copy tone:** short, plain and calm. Kana's kitchen metaphors ("That dish isn't on our pass") are **not** reused. Spudshell's 404 reads "That page isn't on this device".

## 12. Frontend stack

Matching Kana's look is far cheaper if Spudshell uses **the same component stack**. The Kana primitives can then be ported almost unchanged instead of re-created.

| Concern | Choice (same as Kana unless noted) |
| --- | --- |
| Framework | **React 19 + Vite** as a static single-page app with client-side routing. *Not Next.js*: the build must be a static bundle embedded in the Go binary, with no Node server and no build-time pages per device |
| Styling | Tailwind CSS 4 with the tokens in §1.1 |
| Components | shadcn/ui on Radix primitives (button, card, badge, sheet, dialog, alert-dialog, dropdown, popover, command, select, switch, tabs, tooltip, table, skeleton) |
| Data | TanStack Query (polling and stale indicators), TanStack Table |
| Forms | React Hook Form and Zod |
| Other | `cmdk` (palette), `lucide-react`, `sonner`, `@dnd-kit` (widget grid), `qrcode.react` (TOTP) |

**Decided 2026-12-10.** This replaces the current SvelteKit dashboard, which is about 500 lines with nothing worth preserving visually.

**Fallback:** if staying on Svelte is preferred, the same tokens and rules apply with `shadcn-svelte` and Bits UI. Every primitive would need re-creating rather than porting, and the two products would drift more easily.

The decision is recorded in SRS Appendix C.

## 13. Out of scope for Phase 1

- Dark mode. Kana is light-only too. Revisit once both products want it.
- A component library shared between Kana and Spudshell as a package. Phase 1 copies the primitives. Extract a shared package only if drift becomes a problem.
- Custom themes or presets (Kana's restaurant theme presets do not apply).

## 14. Deviations in the first implementation

| Spec | Implementation | Reason |
| --- | --- | --- |
| §7 charts: uPlot or token-styled SVG | Token-styled SVG (`line-chart.tsx`) | Fewer dependencies, full control of gaps and crosshair |
| §4 logs: filters for unit, container, severity and time range | Source, search and limit go to the API. Severity and time range filter in the browser | The logs endpoint accepts only `source`, `limit` and `search`. A browser filter only narrows the lines already fetched, so move it to the API with the next log endpoint change |
| §2 banners: "Listening outside Tailscale", "Update failed" | Not shown | No endpoint reports these yet |
| §5 "Unreachable from `<hub>`" | Reported as "Stale · age" or "Offline" | The API has no hub-reachability field |
| §8 widget layout stored on the device (WID-004), fleet layout on the hub (WID-005) | Device layouts in `localStorage`, marked as sample data. Fleet overview layout and export/import are not built | Needs backend storage |
| §10 session expiry and `?next=` | `?next=` is honoured on the login page. Nothing sets it, because no route is gated | The session API does not exist. Flip `GATING_ENABLED` in `src/lib/auth.ts` |
| §5 stale | `stale: true` always wins over the base state, as specified | The API leaves `stale` set when telemetry later proves the device online, so a freshly reporting device can read "Stale · 13 sec". That is an API issue, not a UI one |
| Reboot "maintenance until it reports back" | The UI marks the device as rebooting until a heartbeat arrives more than 30 s after the request, or 15 minutes pass | The API has no maintenance state |
| Table component | TanStack Table v8 | v9 is a different API and is not required |
