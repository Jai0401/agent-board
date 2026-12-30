# 01: Walking Skeleton — Live Signal to 4-Column Board

**What to build:** Running `agent-board serve` starts a single lightweight Go binary bound strictly to loopback (`127.0.0.1:4242`, configurable port) serving an embedded minimal Preact/TypeScript single-screen 4-column Board (`Needs Input`, `Working`, `Needs Review`, `Done`). Posting a canonical Signal to `POST /api/signals` persists the Session in local pure-Go SQLite, broadcasts the update over SSE (`GET /api/events`), and immediately renders or moves that Session's 5-field Card (Title, Harness badge, Workspace pill, 1-line status/active tool + live elapsed timer, Time-in-state) across the Columns without a page reload. Subagent Signals roll up as a live badge/count on their parent Session's Card rather than spawning separate Cards, and Sessions only enter `Needs Input` on explicit input/error Signals (never via tool-duration heuristics).

**Blocked by:** None (can start immediately)

**Status:** ready-for-agent

- [ ] Running `agent-board serve` binds strictly to `127.0.0.1` (default port `4242`) and serves the embedded minimal 4-column Board UI with zero runtime Node.js dependency.
- [ ] Posting canonical Signals (`session_started`, `turn_started`, `tool_started`, `tool_finished`, `input_needed`, `turn_stopped`, `subagent_started`, `subagent_finished`, `session_ended`) to `POST /api/signals` transitions the Session's Attention State according to the spec and persists metadata in local SQLite across daemon restarts.
- [ ] A long-running tool call between `tool_started` and `tool_finished` stays in `Working` with its tool name and live ticking elapsed timer, and never auto-promotes to `Needs Input`.
- [ ] Repeated turns on the same `(harness, external_session_id)` update the existing Card rather than creating duplicate Cards.
- [ ] Subagent Signals increment/decrement a rolled-up Subagent badge on the parent Session's Card without creating standalone Cards.
- [ ] Connected Board browser tabs receive live SSE updates (`GET /api/events`) and move Cards across `Needs Input`, `Working`, `Needs Review`, and `Done` automatically, showing per-Column Card counts.
- [ ] Establishes the Daemon HTTP+SSE test seam (real temp SQLite, external HTTP/SSE assertions) and the Embedded Board UI test seam (stubbed HTTP+SSE transport), with all tests passing.
