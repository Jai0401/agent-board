# Contributing to Agent Board

Thanks for your interest in contributing! Agent Board is intentionally small, fast, and easy to hack on.

## Prerequisites

- **Go** 1.26+
- **Node.js** 22+ and npm (only for building/testing `web/`)

## Common Commands

```sh
make build   # Build web/ into internal/ui/dist and compile bin/agent-board
make test    # Run go test -race, tsc --noEmit, and vitest
make vet     # Run go vet ./...
```

## Repository Layout

```text
cmd/agent-board/   CLI entrypoint (serve, hook, install, uninstall, import)
internal/board/    Core domain types and pure Attention State machine
internal/store/    Pure-Go SQLite metadata persistence
internal/adapter/  Harness Adapters (Antigravity, Claude Code, OpenCode)
internal/focus/    OS window focus / terminal session resume port
internal/messenger/Direct CLI reply port (Claude Code, OpenCode)
internal/server/   Loopback HTTP + SSE server and API handlers
internal/cli/      Hook emitter, idempotent installer, and CLI importer
internal/ui/       Embedded static frontend (embed.FS)
web/               Minimal Preact + TypeScript UI (Vite + Vitest)
docs/              Specification and Architecture Decision Records (ADRs)
```

## Domain Language & ADRs

Please align terminology with [CONTEXT.md](CONTEXT.md) (e.g., **Harness**, **Session**, **Subagent**, **Card**, **Signal**, **Adapter**) and check [docs/adr/](docs/adr/) before changing core architectural boundaries.

## Testing Philosophy

Tests target **three high-level public seams** rather than internal helpers:

1. **Daemon HTTP + SSE (`internal/server/server_test.go`)** — real temp SQLite DB with injected fake `Clock`, spy `WindowFocuser`, and spy `SessionMessenger`.
2. **CLI Boundary (`internal/cli/cli_test.go`)** — hook translation, strict ~50ms fail-open `{}` + exit `0`, idempotent install/uninstall with backups, and CLI import.
3. **Board UI (`web/src/App.test.tsx`)** — mounts `App` against a stubbed `BoardTransport`.

## Adding a New Harness Adapter

1. Add a `Harness` constant in `internal/board/types.go`.
2. Implement `adapter.Adapter` (`Name`, `TranslateHook`, `ReadPeek`, `DiscoverRecent`) in `internal/adapter/<harness>.go`.
3. Register the Adapter in `Registry()` in `internal/adapter/adapter.go`.
4. (Optional) Add hook/plugin wiring in `internal/cli/install.go`, resume support in `internal/focus/focuser.go`, and direct reply support in `internal/messenger/messenger.go`.
5. Add tests covering translation, fail-open behavior, Peek, and Import, then run `make vet && make test`.

## Pull Requests

- Keep changes focused and small.
- Ensure `make build && make vet && make test` pass cleanly.
- Never commit personal paths, secrets, or local database files.
