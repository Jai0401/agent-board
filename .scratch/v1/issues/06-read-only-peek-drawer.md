# 06: Read-Only Peek Drawer (Lazy On-Disk Transcripts)

**What to build:** Clicking any Card opens a minimal read-only slide-over Peek Drawer so the user can instantly recall what a Session was working on before switching windows. The drawer fetches `GET /api/sessions/{id}/peek`, which uses the Session's Harness Adapter to lazily read the initial user prompt and latest assistant response snippet directly from the Harness's on-disk transcript (with a bounded read cap and zero transcript mirroring in SQLite). The drawer also shows the active tool, Subagent summary, full Workspace path, one-click Copy buttons for Session ID and Workspace path, and a "Remove from Board" action, degrading gracefully when the transcript file is missing or unreadable.

**Blocked by:** 04: Antigravity Adapter & Fail-Open Hook Emitter (`hook antigravity`), 05: Claude Code Adapter (`hook claude`)

**Status:** ready-for-agent

- [ ] Clicking a Card opens the read-only Peek Drawer (without acknowledging or changing the Session's Attention State) and loads `GET /api/sessions/{id}/peek`.
- [ ] Antigravity and Claude Code Adapters lazily parse their respective JSONL transcript formats on disk to return the initial user prompt and latest assistant response snippet, bounded safely for large files.
- [ ] Full transcript text is never stored in SQLite; if the transcript file is missing, empty, or malformed, `GET /api/sessions/{id}/peek` returns available Session metadata and a graceful fallback notice instead of an error.
- [ ] The Peek Drawer displays Session metadata, active tool, Subagents, Workspace path, one-click Copy buttons for Session ID and Workspace path, and "Remove from Board".
- [ ] Daemon HTTP+SSE tests (using realistic temporary Antigravity and Claude Code transcript fixtures) and Embedded Board UI tests verify lazy loading, missing-file resilience, copy actions, and removal.
