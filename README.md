# Agent Board

[![Go](https://img.shields.io/badge/Go-1.26+-00ADD8?logo=go&logoColor=white)](https://go.dev/)
[![License: MIT](https://img.shields.io/badge/License-MIT-ededed.svg)](LICENSE)

A minimal, single-screen Kanban Board that gives you a bird's-eye view of AI coding sessions running across **Antigravity**, **Claude Code**, **OpenCode**, or any custom Harness — organized strictly by the human attention each session needs right now.

Shipped as a single ~15 MB Go binary with an embedded Preact UI (`~40 kB` JS). Zero runtime Node.js or Electron overhead.

![Agent Board — live Kanban triage, Peek Drawer overview, and full chat history trail](docs/assets/demo.gif)

---

## Why Agent Board?

Running 4–6 coding agents in parallel across terminal tabs and GUI windows creates "session amnesia." Chat-based interfaces bury which session is actively running, which is blocked waiting for you, and which finished its turn ten minutes ago.

Agent Board replaces tab-hunting with four live hairline columns on a pitch-black canvas:

- **Needs Input** (amber) — blocked mid-turn on an explicit question, permission prompt, or error (never guessed via timeouts)
- **Working** (blue) — actively running model or tool steps with a live tool timer
- **Needs Review** (teal) — turn completed and waiting for your eyes
- **Done** (gray) — acknowledged (`✓`), stale after 30m silence, or aged out after 24h

---

## Screenshots

| Live Kanban Board |
| :---: |
| ![Agent Board 4-column Kanban overview](docs/assets/board.png) |

| Peek Drawer — Overview | Peek Drawer — History Trail |
| :---: | :---: |
| ![Agent Board Peek Drawer Overview tab](docs/assets/peek-drawer.png) | ![Agent Board Peek Drawer History tab](docs/assets/peek-history.png) |

---

## Architecture

```text
  Antigravity (hooks.json) ──┐
  Claude Code (settings.json)┼─► agent-board hook <harness>  ──┐ (~50ms timeout, fail-open {})
  OpenCode (plugins/*.js) ───┤                                 ├─► POST /api/signals
  Any custom Harness / script┘                                 │
                                                               ▼
                                          agent-board serve (127.0.0.1:4242)
                                          ├── Pure-Go SQLite (metadata only)
                                          ├── SSE live stream (GET /api/events)
                                          ├── Lazy transcript reader (Peek & Import)
                                          └── Embedded Preact UI (embed.FS)
```

---

## Supported Harnesses

| Harness | Live Integration | Direct Reply | Session Resume | Import & History Trail |
| :--- | :--- | :--- | :--- | :--- |
| **OpenCode** | Global plugin (`~/.config/opencode/plugins/agent-board.js`) & `hook opencode` | `opencode run --session <id>` | `opencode --session <id>` | Read-only `~/.local/share/opencode/opencode.db` |
| **Claude Code** | Hooks (`~/.claude/settings.json`) & `hook claude` | `claude --resume <id> -p` | `claude --resume <id>` | Streaming JSONL transcripts |
| **Antigravity** | Hooks (`~/.gemini/config/hooks.json`) & `hook antigravity` | Handoff URI only (no external reply API) | App focus + copied title | Streaming JSONL transcripts (subagents filtered) |
| **Custom** | `POST /api/signals` | — | — | — |

---

## Features

- **Real-time triage** — SSE pushes cards across columns instantly; zero polling or manual refreshes.
- **Strict signal semantics** — `Needs Input` only triggers on explicit harness events (`ask_question`, `permission_prompt`, `permission.asked`, `session.error`, turn errors) so slow builds never create false alarms.
- **Subagent rollups** — Child executions roll up as a live badge on their parent session's card instead of cluttering the board.
- **Rich Peek Drawer (`Overview` + `History`)** — Streams multi-MB transcripts lazily from disk without mirroring them into SQLite: shows turns, tool call counts, files touched, token usage, model, last response, initial prompt, and full chat history trail with 1-click copy.
- **On-demand Session Import** — Opt-in picker (`24h · 3d · 7d · 30d · All` + live search) pulls existing local sessions onto the board without automatic startup scraping.
- **Direct CLI Reply & Session Resume** — Send follow-up turns inline and reopen exact terminal sessions for **Claude Code** and **OpenCode**.
- **Peripheral alerts** — Dynamic tab title count `(N) Agent Board`, favicon alert dot for `Needs Input`, and opt-in browser notifications (`Needs Input` default).
- **Composable filters** — Inline Workspace and Harness underline filter tabs with live per-column counts.
- **Fail-open & private by default** — Synchronous hooks time out in ~50ms and always print `{}` with exit code `0` so they never break your agents. Daemon binds strictly to `127.0.0.1`.

---

## Quick Start

### Prerequisites

- **Go** 1.26+
- **Node.js** 22+ (build-time only; not needed to run `bin/agent-board`)

### Build & Run

```sh
git clone https://github.com/Jai0401/agent-board.git
cd agent-board
make build

# Preview hook/plugin edits without touching any files
./bin/agent-board install --dry-run

# Wire Antigravity, Claude Code & OpenCode (creates timestamped backups)
./bin/agent-board install

# Start the loopback daemon on http://127.0.0.1:4242
./bin/agent-board serve
```

Set `AGENT_BOARD_PORT` (or pass `--port`) to bind a different loopback port.

---

## CLI Reference

| Command | Description |
| :--- | :--- |
| `agent-board serve [--port 4242] [--db <path>]` | Start the loopback-only HTTP/SSE daemon with embedded UI |
| `agent-board hook <antigravity\|claude\|opencode> [--port 4242]` | Fast fail-open synchronous hook emitter (`{}` + exit `0`) |
| `agent-board install [--dry-run] [--binary <path>] [--home <dir>] [--port 4242]` | Idempotently install integrations with timestamped backups |
| `agent-board uninstall [--dry-run] [--home <dir>]` | Remove only Agent Board-managed hooks/plugins |
| `agent-board import [--all] [--hours 72] [--home <dir>] [--port 4242]` | Discover and import recent local sessions on demand |

---

## Generic Signal API (`POST /api/signals`)

Any custom Harness, script, or wrapper can push canonical Signals straight onto the board:

```sh
curl -sS -X POST http://127.0.0.1:4242/api/signals \
  -H "Content-Type: application/json" \
  -d '{
    "type": "session_started",
    "harness": "custom",
    "session_id": "run-001",
    "workspace": "/path/to/repo",
    "title": "Fix token refresh",
    "preview": "Starting investigation"
  }'
```

Supported `type` values:

- `session_started` — creates or revives a Session in `Working`
- `turn_started` — marks the Session `Working`
- `tool_started` — sets `active_tool` + live elapsed timer (`tool_name`)
- `tool_finished` — clears `active_tool`
- `input_needed` — moves the Session to `Needs Input` (`preview`)
- `subagent_started` / `subagent_finished` — updates rolled-up Subagent counts (`parent_session_id`, `subagent_id`, `subagent_role`)
- `turn_stopped` — `stop_reason`: `NO_TOOL_CALL` → `Needs Review`, `ERROR` → `Needs Input`, `USER_CANCELED` → `Done`
- `session_ended` — moves `Working` → `Done` (preserves `Needs Review`)

---

## Design Docs & Architecture Decisions

- [CONTEXT.md](CONTEXT.md) — Canonical domain glossary
- [docs/SPEC.md](docs/SPEC.md) — Full v1 specification
- [docs/adr/](docs/adr/) — Architecture Decision Records (`0001`–`0005`)

---

## Development

```sh
make build   # Build embedded Preact UI + Go single binary
make test    # Run Go race tests + TypeScript typecheck + Vitest suite
make vet     # Run go vet across all packages
```

See [CONTRIBUTING.md](CONTRIBUTING.md) for testing seams and how to add a new Harness Adapter, and [SECURITY.md](SECURITY.md) for our local-first security model.

---

## License

[MIT](LICENSE)
