# 03: Workspace & Harness Filtering + Peripheral Attention Alerts

**What to build:** Multi-Workspace filtering and quiet peripheral awareness on the single-screen Board. A compact header displays composable Workspace filter pills and Harness filter pills populated from active Sessions, updating all four Column views and per-Column Card counts live. While the user works in another window, the browser tab title dynamically displays the count of Sessions needing attention (e.g. `(2) Agent Board`), the favicon renders an attention dot whenever at least one Session is in `Needs Input`, and an opt-in Browser Notifications toggle in the header sends Web Notifications (defaulting to `Needs Input` only, with an option to include `Needs Review`).

**Blocked by:** 01: Walking Skeleton — Live Signal to 4-Column Board

**Status:** ready-for-agent

- [ ] `GET /api/sessions` returns active Sessions along with the distinct Workspaces and Harnesses needed for filter pills.
- [ ] Selecting one or more Workspace filter pills and/or Harness filter pills filters Cards across all four Columns cleanly and updates each Column header's Card count accurately.
- [ ] `document.title` automatically updates to show the count of Sessions currently in `Needs Input` and `Needs Review`, returning to `Agent Board` when zero need attention.
- [ ] The dynamic favicon displays a visible attention dot whenever at least one Session is in `Needs Input`, and clears it when `Needs Input` is empty.
- [ ] An opt-in Browser Notifications toggle in the Board header requests notification permission only when enabled and fires notifications on transitions into `Needs Input` by default (never spamming on `Needs Review` unless explicitly enabled).
- [ ] Embedded Board UI tests verify composable filtering, dynamic tab title counts, favicon state, and notification trigger rules.
