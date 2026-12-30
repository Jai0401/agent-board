# 04: Antigravity Adapter & Fail-Open Hook Emitter (`hook antigravity`)

**What to build:** Real-time observation of live Antigravity Sessions. Introduces the uniform Adapter interface, implements the Antigravity Adapter for lifecycle hooks (`SessionStart`, `PreInvocation`, `PreToolUse`, `PostToolUse`, `PostInvocation`, `Stop`), and adds the `agent-board hook antigravity` CLI subcommand. Running `agent-board hook antigravity` reads Antigravity's hook JSON from stdin, translates it into a canonical Signal (`ask_question` and `Stop(ERROR)` → `Needs Input`; `Stop(NO_TOOL_CALL)` → `Needs Review`; `Stop(USER_CANCELED)` → `Done`; other turns/tools → `Working`), posts to the local daemon with a strict ~50ms timeout, and unconditionally writes `{}` to stdout and exits `0` so synchronous Harness loops are never slowed or broken when the daemon is offline.

**Blocked by:** 01: Walking Skeleton — Live Signal to 4-Column Board

**Status:** ready-for-agent

- [ ] Piping Antigravity `SessionStart`, `PreInvocation`, `PreToolUse`, `PostToolUse`, `PostInvocation`, and `Stop` stdin JSON payloads into `agent-board hook antigravity` posts the expected canonical Signals to `POST /api/signals` and moves the Card cleanly through `Working`, `Needs Input`, `Needs Review`, and `Done`.
- [ ] Antigravity `PreToolUse` for `ask_question` emits `input_needed` (`Needs Input`), while other tools (e.g. `run_command`) emit `tool_started` (`Working`) without heuristic timeout promotion.
- [ ] Antigravity `Stop` maps `NO_TOOL_CALL` to `Needs Review`, `ERROR` to `Needs Input`, and `USER_CANCELED` to `Done`.
- [ ] When the daemon is stopped, unreachable, or slower than the ~50ms timeout, `agent-board hook antigravity` still outputs valid `{}` to stdout and exits with code `0` within milliseconds.
- [ ] Establishes the CLI Boundary test seam verifying payload translation and fail-open behavior against a local test HTTP server and an unreachable/slow endpoint.
