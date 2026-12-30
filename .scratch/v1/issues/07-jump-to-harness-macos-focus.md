# 07: Jump-to-Harness (macOS App & Terminal Focus)

**What to build:** One-click "Open in Harness" from both the Card face and the Peek Drawer. Clicking Jump invokes `POST /api/sessions/{id}/focus`, which delegates to an injected OS-abstracted `WindowFocuser` port. On macOS, it activates the Antigravity app for Antigravity Sessions or the captured parent terminal application for Claude Code Sessions; when focus is unsupported or unavailable, the API returns a clean fallback status and the UI surfaces copy feedback so the user is never left at a dead end.

**Blocked by:** 05: Claude Code Adapter (`hook claude`), 06: Read-Only Peek Drawer (Lazy On-Disk Transcripts)

**Status:** ready-for-agent

- [ ] Both the Card face (direct Jump icon) and the Peek Drawer ("Open in Harness" button) call `POST /api/sessions/{id}/focus`.
- [ ] The HTTP server delegates focus requests to an injected `WindowFocuser` port passing Harness, captured parent app hint, Session ID, and Workspace path.
- [ ] The macOS `WindowFocuser` implementation activates Antigravity for Antigravity Sessions and the captured parent terminal app for Claude Code Sessions; non-macOS or unknown targets return a structured fallback status without erroring.
- [ ] When focus falls back, the UI gives clear inline feedback directing the user to the Session ID / Workspace path copy action.
- [ ] Daemon HTTP+SSE tests (with a spy `WindowFocuser`) and Embedded Board UI tests verify focus dispatch and fallback feedback.
