# Agent Board

A minimal, single-screen Kanban Board that passively observes active AI coding Sessions across multiple Harnesses (Antigravity, Claude Code, or any tool pushing canonical Signals) and groups them into four Attention State Columns: **Needs Input**, **Working**, **Needs Review**, and **Done**.

## Quick Start

```sh
make build
./bin/agent-board install --dry-run   # Preview hook changes (zero writes)
./bin/agent-board install             # Merge hooks with timestamped backups
./bin/agent-board serve               # Open http://127.0.0.1:4242
```

Set `AGENT_BOARD_PORT` (or pass `--port`) to change the default loopback port (`4242`).

## Commands

- `agent-board serve [--port 4242] [--db <path>]` — Run the loopback-only HTTP/SSE daemon with embedded UI.
- `agent-board hook <antigravity|claude> [--port 4242]` — Fast, fail-open synchronous hook emitter (strict ~50ms timeout; always prints `{}` and exits `0`).
- `agent-board install [--dry-run] [--binary <path>] [--home <dir>] [--port 4242]` — Idempotently install Antigravity & Claude Code hooks with backups.
- `agent-board uninstall [--dry-run] [--home <dir>]` — Remove only Agent Board-managed hook entries.
- `agent-board import [--all] [--hours 72] [--home <dir>] [--port 4242]` — On-demand discovery & import of recent local Sessions.

## Generic Signal API (`POST /api/signals`)

Any external Harness or script can push canonical Signals directly to `http://127.0.0.1:4242/api/signals`:

```json
{
  "type": "session_started | turn_started | tool_started | tool_finished | input_needed | subagent_started | subagent_finished | turn_stopped | session_ended",
  "harness": "custom",
  "session_id": "abc-123",
  "workspace": "/path/to/repo",
  "title": "Fix token refresh",
  "preview": "Running unit tests",
  "tool_name": "bash",
  "stop_reason": "NO_TOOL_CALL | ERROR | USER_CANCELED"
}
```
