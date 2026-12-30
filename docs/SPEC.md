# Agent Board v1 Specification

## Problem Statement

Developers running multiple AI coding Sessions in parallel across one or more Harnesses (such as Antigravity and Claude Code) suffer from severe context-switching overhead and "session amnesia." Chat-based interfaces and terminal tabs hide which Sessions are actively Working, which are blocked waiting for human input, and which have finished and are waiting for review. Existing Kanban tools for coding agents force the user to abandon their preferred Harnesses and adopt a heavy new orchestrator that spawns processes, manages git worktrees, and hosts its own chat UI — which leaves GUI Harnesses like Antigravity behind and adds unwanted complexity and resource overhead.

## Solution

Agent Board is a dead-minimal, single-screen Kanban Board that passively observes active Sessions across external Harnesses and organizes them into four Attention State Columns: **Working**, **Needs Input**, **Needs Review**, and **Done**. Users keep launching and conversing with Sessions in their native Harnesses while Agent Board provides an instant bird's-eye triage view: a lightweight read-only Peek Drawer to recall what any Session was doing, one-click Jump-to-Harness activation, one-click acknowledgment, and optional on-demand Session import/removal. Shipped as a single lightweight Go binary with an embedded minimal web UI, it adds negligible latency to synchronous Harness hooks and minimal idle memory overhead.

## User Stories

1. As a developer running parallel AI coding Sessions, I want a single-screen Kanban Board with four Columns (`Working`, `Needs Input`, `Needs Review`, `Done`), so that I can see at a glance which Sessions require my attention right now.
2. As a developer, I want each Card on the Board to represent one top-level Session rather than an individual prompt or manual ticket, so that my Board stays automatically synchronized with my open conversations without Jira-style overhead.
3. As a developer, I want Subagents spawned by a Session to roll up as a live badge and count on their parent Session's Card, so that parallel helper work does not clutter the Board with duplicate Cards.
4. As a developer, I want the Board to update in real time as Harnesses emit lifecycle Signals, so that Cards move across Columns immediately without manual refreshes.
5. As a developer, I want Sessions that are actively executing model or tool steps to appear in `Working` with the current tool name and a live elapsed timer, so that I can distinguish healthy progress from a stuck or slow tool call.
6. As a developer, I want Sessions to enter `Needs Input` only when a Harness emits an explicit input, approval, or error Signal, so that long-running builds or test suites never trigger false-positive interruptions.
7. As a developer, I want Sessions that finish a turn normally to land in `Needs Review`, so that completed work waits visibly for my inspection.
8. As a developer, I want an explicit one-click acknowledge (`✓`) action on `Needs Review` Cards that moves them to `Done`, so that glancing at a Card never accidentally clears it before I have finished reviewing the output.
9. As a developer, I want a `Working` Session that goes silent for more than 30 minutes without a stop Signal to automatically recover into `Done` with a stale indicator, so that crashed or killed Harnesses do not leave zombie Cards stuck in `Working` forever.
10. As a developer, I want `Done` Cards to automatically hide from the Board after 24 hours and also provide a manual "Clear Done" action, so that the Board stays clean without manual housekeeping.
11. As a developer, I want a `Done` or previously removed Session to automatically reappear in `Working` if I resume chatting in it, so that the Board always reflects currently active work.
12. As a developer, I want every Card face to display exactly five scannable elements — Title/summary, Harness badge, Workspace pill, a one-line live status or last-message preview, and time-in-state — so that I can identify every Session in under a second.
13. As a developer, I want direct Jump and acknowledge (`✓`) icons right on the Card face, so that I can triage obvious Cards without opening any drawer.
14. As a developer working across multiple repositories, I want a flat Board with top-level Workspace filter pills, so that I keep a single-screen overview by default while being able to focus on one Workspace when needed.
15. As a developer using more than one Harness, I want top-level Harness filter pills that compose with Workspace filters, so that I can isolate Antigravity or Claude Code Sessions instantly.
16. As a developer, I want each Column header to display its current Card count (respecting active filters), so that I can gauge my queue depth immediately.
17. As a developer who forgets which Session was working on what, I want clicking a Card to open a minimal read-only Peek Drawer showing the initial prompt, last assistant response snippet, active tool, Subagent summary, and Workspace path, so that I can recover context before switching windows.
18. As a developer concerned about privacy and disk bloat, I want the Peek Drawer to read transcript context lazily from the Harness's on-disk transcript rather than mirroring full transcripts into a database, and degrade gracefully if the transcript file is missing.
19. As a developer on macOS, I want clicking "Open in Harness" on a Card or inside the Peek Drawer to activate the Antigravity app or the parent terminal app running that Claude Code Session, so that I can jump straight back to the right environment in one click.
20. As a developer, I want one-click copy buttons for the Session ID and Workspace path inside the Peek Drawer, so that I always have a clean fallback when a Harness does not support deep-linking directly to a specific tab.
21. As a developer, I want a manual "Remove from Board" action on any Card that deletes it from Agent Board's local store without touching any conversation data in the underlying Harness, so that I can declutter the Board safely.
22. As a developer who opens Agent Board after already starting several Sessions, I want an opt-in "Import Sessions" picker in the Board header that scans recent local Antigravity and Claude Code Sessions not yet on the Board, so that I can selectively pull existing Sessions onto the Board on demand.
23. As a developer who prefers the terminal, I want an `import` CLI subcommand that discovers and imports recent local Sessions into Agent Board without automatic startup scraping.
24. As a developer working in another window, I want the browser tab title to show the count of Sessions needing attention (e.g. `(2) Agent Board`) and the favicon to show an attention dot when any Session is in `Needs Input`, so that I have quiet peripheral awareness.
25. As a developer, I want an opt-in browser notifications toggle in the Board header defaulting to `Needs Input` only, so that critical blocks can alert me without `Needs Review` turns spamming my desktop.
26. As an Antigravity user, I want a first-party Antigravity Adapter that translates Antigravity's global lifecycle hooks into canonical Board Signals, so that my Antigravity Sessions appear and transition automatically.
27. As a Claude Code user, I want a first-party Claude Code Adapter that translates Claude Code's lifecycle hooks (including explicit permission prompts and Subagent lifecycle events) into canonical Board Signals, so that my CLI and GUI Harnesses share one Board.
28. As an open-source contributor or user of another Harness, I want a documented local HTTP Signal ingestion endpoint, so that any custom Harness or script can push canonical Signals onto the Board without modifying the core daemon.
29. As a developer running Agents with synchronous lifecycle hooks, I want the hook emitter subcommand to complete in a few milliseconds with a strict short timeout and unconditionally exit successfully with empty valid JSON even if the daemon is stopped, so that Agent Board can never slow down or break my Harnesses.
30. As a first-time user, I want an idempotent `install` CLI command (with a `--dry-run` option) that backs up and safely merges Agent Board hooks into Antigravity and Claude Code configurations while preserving my existing hooks, so that setup takes one command.
31. As a user who wants to stop using Agent Board, I want an `uninstall` CLI command (with `--dry-run`) that cleanly removes only Agent Board's hook entries, so that installation is completely reversible.
32. As a developer conscious of machine resources, I want Agent Board to run as a single lightweight Go binary with an embedded minimal frontend and zero runtime Node.js or Electron overhead, so that leaving it running all day barely registers in CPU or RAM.
33. As a developer who restarts my machine or daemon, I want Agent Board to persist Session metadata in a local SQLite database, so that my active Board state survives restarts cleanly.
34. As a developer working on private codebases, I want the daemon to bind strictly to loopback (`127.0.0.1`, default port `4242`), so that Workspace paths, Session titles, and Peek endpoints are never exposed on the local network.

## Implementation Decisions

### Architectural Posture & Packaging
- **Passive Observer Boundary (ADR 0001)**: Agent Board strictly observes external Harnesses and triggers best-effort window focus; it never spawns processes, manages git worktrees, or sends chat messages back into Harnesses.
- **Single Go Binary + Embedded Minimal UI (ADR 0003)**: One Go binary exposes five subcommands: `serve` (runs the loopback HTTP/SSE daemon), `hook <harness>` (fast synchronous hook emitter), `install` and `uninstall` (idempotent Harness hook config managers supporting `--dry-run`), and `import` (CLI wrapper for on-demand Session discovery and import). The frontend is a minimal Preact + TypeScript static bundle compiled ahead of time and embedded directly inside the Go binary via Go's asset embedding, eliminating runtime Node.js dependencies.
- **Loopback & Metadata-Only Storage (ADR 0004)**: The daemon binds strictly to `127.0.0.1` (default port `4242`, configurable via flag/env). Local SQLite (pure-Go driver, no CGO required) stores only Card metadata, active tool state, Subagent summaries, short preview snippets, and transcript path references. Full Peek context is read lazily from disk on demand.

### Core Modules & Interfaces
- **Attention State Machine**: A pure transition module accepting the current Session record and a canonical `Signal` to produce the updated Session record:
  - `session_started` / `turn_started` / `tool_started` / `tool_finished` → `Working` (updates active tool name and `tool_started_at` on `tool_started`; clears active tool on `tool_finished` or turn end).
  - `input_needed` → `Needs Input` (only emitted by explicit Harness Signals such as Antigravity's `ask_question` tool or turn error, or Claude Code's `permission_prompt` notification — never inferred from tool duration, per ADR 0002).
  - `turn_stopped` → `Needs Review` on normal completion (`NO_TOOL_CALL` / standard stop); `Needs Input` when terminated due to an error; `Done` when explicitly user-canceled.
  - `subagent_started` / `subagent_finished` → increments/decrements active Subagent tracking rolled up onto the parent Session's Card without creating separate Cards.
  - `session_ended` → marks the Session `Done` if it was still `Working`; leaves `Needs Review` untouched so finished output still awaits user review.
  - **User & Time-Based Transitions**: Explicit acknowledge moves `Needs Review` (or `Needs Input`) → `Done`; manual Remove deletes/hides the Card locally while allowing any subsequent active `Signal` for that Session ID to revive it into `Working`; a background/read-time sweep marks `Working` Sessions silent for >30 minutes as `Done` (stale); `Done` Sessions older than 24 hours are excluded from the default Board view.
- **Storage Module**: Encapsulates SQLite schema migrations and CRUD operations over `sessions` and `subagents` tables, keyed by `(harness, external_session_id)`. Stores Workspace path, derived Workspace display name, Session title/summary, Attention State, state-entered timestamp, last-signal timestamp, active tool name + start timestamp, 1-line status/preview snippet, transcript path reference, parent app hint (for terminal focus), stale flag, and acknowledged timestamp.
- **Adapter Interface**: Every first-party Harness Adapter implements three capabilities behind a uniform interface:
  1. **Translate Hook Payload**: Parses native stdin JSON from the Harness into one or more canonical `Signal` objects (capturing `harness`, `session_id`, `workspace`, `title`/initial prompt, `transcript_path`, `model`, `tool_name`, `subagent_id`, `parent_session_id`, and `signal_type`).
  2. **Read Peek Context**: Lazily parses the Harness's on-disk transcript file to extract the initial user prompt and the latest assistant message snippet, bounded by a safe read cap so huge transcripts stay fast.
  3. **Discover Local Sessions**: On explicit user request (`import`), scans recent local transcript/session metadata for that Harness (e.g. modified within the last 72 hours) and returns candidate Sessions not currently visible on the Board, including inferred initial state (`Needs Review` or `Done`).
- **First-Party Adapters (v1)**:
  - **Antigravity Adapter**: Translates `SessionStart`, `PreInvocation`, `PreToolUse` (mapping `ask_question` to `input_needed` and other tools to `tool_started`), `PostToolUse` (`tool_finished`), `PostInvocation`, and `Stop` (`NO_TOOL_CALL` → `turn_stopped` / `Needs Review`, `ERROR` → `input_needed`, `USER_CANCELED` → `Done`). Reads Antigravity's JSONL transcript format lazily for Peek and on-demand Import.
  - **Claude Code Adapter**: Translates `SessionStart`, `UserPromptSubmit`, `PreToolUse`, `PostToolUse`, `Notification` (`permission_prompt` → `input_needed`), `SubagentStart`, `SubagentStop`, `Stop`, and `SessionEnd`. Captures the parent terminal application on macOS during hook execution so Jump-to-Harness can focus the originating terminal. Reads Claude Code's local JSONL transcripts lazily for Peek and on-demand Import.
- **Hook Emitter (`hook <harness>`)**: Reads hook JSON from stdin, invokes the matching Adapter to construct a canonical `Signal`, sends it to `POST http://127.0.0.1:<port>/api/signals` with a strict ~50ms HTTP client timeout, and **always** writes `{}` to stdout and exits with code `0` regardless of whether the daemon is running, unreachable, or slow.
- **Installer (`install` / `uninstall`)**: Locates Antigravity's global lifecycle hooks config and Claude Code's global user settings, creates timestamped backups before modification, merges or removes only entries tagged/owned by Agent Board while preserving all existing user hooks intact, and supports `--dry-run` to preview exact changes without writing.
- **Window Focuser Port**: Small interface (`Focus(harness, parentAppHint, sessionID, workspace)`) injected into the HTTP server. The macOS implementation activates Antigravity (via OS app activation) or the captured parent terminal application for Claude Code; unsupported platforms return a structured fallback status so the UI surfaces the copy buttons smoothly.
- **HTTP & SSE API Contract**:
  - `POST /api/signals`: Ingests a canonical `Signal` (used by both `agent-board hook` and any external/third-party Harness), updates SQLite, and broadcasts the updated Session over SSE.
  - `GET /api/sessions`: Returns active Board Sessions (applying stale sweep and 24h `Done` visibility window) plus distinct Workspaces and Harnesses for filter pills.
  - `GET /api/events`: Server-Sent Events stream pushing `session_upserted`, `session_removed`, and `board_cleared` events to connected browser tabs.
  - `POST /api/sessions/{id}/ack`: Moves a Session to `Done` and broadcasts the update.
  - `DELETE /api/sessions/{id}`: Removes a Card from Agent Board locally (never mutates Harness data) and broadcasts removal.
  - `POST /api/sessions/clear-done`: Clears all visible `Done` Cards from the Board.
  - `POST /api/sessions/{id}/focus`: Invokes the Window Focuser port to focus the native Harness.
  - `GET /api/sessions/{id}/peek`: Returns metadata, Subagent list, and lazily read transcript snippets (initial prompt + last assistant response).
  - `GET /api/import/discover` & `POST /api/import`: Discovers recent local Harness Sessions not currently on the Board and imports the user's selected subset.
- **Embedded Minimal Frontend**:
  - Single-screen four-column layout (`Needs Input`, `Working`, `Needs Review`, `Done` — ordered or styled to prioritize attention) with a compact top header containing Workspace filter pills, Harness filter pills, "Import" button, "Clear Done" button, and an opt-in Browser Notifications toggle (`Needs Input` default).
  - 5-field Card face (Title, Harness badge, Workspace pill, 1-line active tool + live ticking elapsed timer or last preview snippet, Time-in-state) plus direct `✓` and Jump icon buttons.
  - Read-only slide-over Peek Drawer on Card click with lazy-loaded transcript summary, Subagents list, "Open in Harness", Copy Session ID / Workspace path, and "Remove from Board".
  - Client-side peripheral alerts: dynamic `document.title` count when any Session is in `Needs Input` or `Needs Review`, dynamic SVG favicon dot when any Session is in `Needs Input`, and Web Notifications API integration when opted in.

## Testing Decisions

- **What Makes a Good Test**: Tests verify only external observable behavior across high-level module boundaries — never internal SQL statements, private structs, or implementation details. Tests use real SQLite databases in temporary directories and realistic fixture files rather than brittle internal mocks, injecting mocks only at true non-deterministic OS edges (wall-clock time and macOS app activation).
- **Testing Seams**:
  1. **Daemon HTTP + SSE Seam (Primary Seam)**: Spins up the real Go HTTP/SSE handler backed by a real temporary SQLite database, injecting only a fake `Clock` and a spy `WindowFocuser`. Exercises the full lifecycle via HTTP and SSE: canonical Signal ingestion, Attention State transitions, strict `Needs Input` guarantees (ADR 0002), Subagent rollups, 30-minute stale recovery, 24-hour `Done` auto-hide, `✓` acknowledge, local Remove + revival on subsequent Signal, Focus delegation, lazy Peek reads against temporary transcript fixtures, and Import discovery/commit against temporary Harness fixture directories.
  2. **CLI Boundary Seam (Hook Emitter & Installer)**: Executes the `hook <harness>` and `install` / `uninstall` (`--dry-run`) commands against temporary home/config directories and a local test HTTP server (including unreachable/slow server cases). Verifies Antigravity and Claude Code payload translation, guaranteed `{}` stdout + exit `0` fail-open behavior under timeout/offline conditions, idempotent JSON hook merging, preservation of pre-existing user hooks, backup creation, and clean uninstall.
  3. **Embedded Board UI Seam**: Mounts the root Preact Board component against a stubbed HTTP + SSE transport seam to verify 4-column rendering, live SSE card movement, Workspace and Harness filtering, Card face actions (`✓`, Jump, Remove), Peek Drawer lazy loading, Import picker selection flow, and dynamic document title / attention indicator updates.
- **Prior Art**: This is a greenfield repository with no pre-existing test suite; these three seams establish the project's testing conventions from day one.

## Out of Scope

- Launching, spawning, or wrapping agent processes from inside Agent Board (ADR 0001).
- Inline chat, sending prompts, or approving tool calls directly from the Board UI (ADR 0001).
- Git worktree creation, branch management, or inline code diff/PR review.
- Heuristic timeout promotion from `Working` to `Needs Input` when a Harness lacks an explicit permission-prompt hook (ADR 0002).
- Automatic cold-start scraping of Harness directories on daemon startup (replaced by opt-in manual Import).
- Full transcript mirroring inside SQLite or historical transcript search (ADR 0004).
- LAN, Tailscale, or remote mobile access and authentication (ADR 0004).
- Native macOS Notification Center alerts sent directly from the background daemon.
- Jira-style horizontal swimlanes per Workspace or manual drag-and-drop between arbitrary Columns.
- First-party Adapters beyond Antigravity and Claude Code in v1 (other Harnesses use the generic Signal HTTP endpoint until later releases).
- OS-native window focus implementations for Linux or Windows in v1 (supported structurally via the Window Focuser interface and UI copy fallback).

## Further Notes

- **Domain Glossary**: All terminology in this spec aligns strictly with `CONTEXT.md`.
- **Architecture Decision Records**: Governed by ADRs `0001` (Passive Observer), `0002` (Strict Signals), `0003` (Go Single Binary + Embedded UI), and `0004` (Loopback & Metadata-Only Storage).
- **Issue Tracker**: This spec is stored locally because no issue tracker is configured yet. Run `/setup-matt-pocock-skills` whenever you want to connect GitHub, GitLab, or local markdown issues and publish specs directly with triage labels.
