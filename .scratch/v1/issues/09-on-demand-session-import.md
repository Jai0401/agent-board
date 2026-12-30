# 09: On-Demand Session Import (UI Picker & `import` CLI)

**What to build:** Opt-in Session discovery and selective import without automatic startup scraping. Clicking "Import" in the Board header opens a lightweight picker backed by `GET /api/import/discover`, which scans recent local Antigravity and Claude Code Sessions (e.g. modified in the last 72 hours) that are not already visible on the Board and lets the user pick which ones to pull in via `POST /api/import`, broadcasting imported Cards live over SSE. The `agent-board import` CLI subcommand exposes the same on-demand discovery and import workflow from the terminal.

**Blocked by:** 06: Read-Only Peek Drawer (Lazy On-Disk Transcripts)

**Status:** ready-for-agent

- [ ] `GET /api/import/discover` scans recent local Antigravity and Claude Code Sessions via their Adapters, excludes Sessions already active on the Board, and returns candidate metadata (Title/summary, Harness, Workspace, last activity time, inferred initial Attention State).
- [ ] `POST /api/import` persists only the user-selected Sessions into SQLite and immediately broadcasts them as `session_upserted` SSE events so they appear on the Board.
- [ ] Clicking "Import" in the Board header displays the candidate picker with checkboxes, supports selecting all or a subset, and shows a clean empty state when nothing new is found.
- [ ] Running `agent-board import` from the terminal discovers and imports selected recent local Sessions through the same Adapter discovery logic.
- [ ] Daemon startup performs zero automatic Harness directory scraping; discovery runs strictly on explicit user action.
- [ ] Daemon HTTP+SSE tests (against temporary Harness fixture directories), CLI tests, and Embedded Board UI tests verify discovery exclusion, selective import, and live Board appearance.
