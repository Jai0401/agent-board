# Agent Board

A minimal, single-screen Kanban Board that observes active AI coding Sessions across **Antigravity**, **Claude Code**, **OpenCode**, or any tool pushing canonical Signals, grouping them into four Attention State Columns: **Needs Input**, **Working**, **Needs Review**, and **Done**.

## Quick Start

```sh
make build
./bin/agent-board install --dry-run   # Preview hook/plugin changes (zero writes)
./bin/agent-board install             # Install Antigravity, Claude Code & OpenCode integrations
./bin/agent-board serve               # Open http://127.0.0.1:4242
```

Set `AGENT_BOARD_PORT` (or pass `--port`) to change the default loopback port (`4242`).

## Supported Harnesses

| Harness | Live Integration | Direct Reply | Session Resume | Import & History |
| :--- | :--- | :--- | :--- | :--- |
| **OpenCode** | Global plugin (`~/.config/opencode/plugins/agent-board.js`) & `hook opencode` | `opencode run --session <id>` | `opencode --session <id>` | Read-only `~/.local/share/opencode/opencode.db` |
| **Claude Code** | Hooks (`~/.claude/settings.json`) & `hook claude` | `claude --resume <id> -p` | `claude --resume <id>` | Streaming JSONL transcripts |
| **Antigravity** | Hooks (`~/.gemini/config/hooks.json`) & `hook antigravity` | Handoff URI only (no external reply API) | App focus + copied title | Streaming JSONL transcripts (subagents filtered) |

## Commands

- `agent-board serve [--port 4242] [--db <path>]` — Run the loopback-only HTTP/SSE daemon with embedded UI.
- `agent-board hook <antigravity|claude|opencode> [--port 4242]` — Fast, fail-open synchronous hook emitter (strict ~50ms timeout; always prints `{}` and exits `0`).
- `agent-board install [--dry-run] [--binary <path>] [--home <dir>] [--port 4242]` — Idempotently install Antigravity, Claude Code & OpenCode integrations with backups.
- `agent-board uninstall [--dry-run] [--home <dir>]` — Remove only Agent Board-managed hooks/plugins.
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
