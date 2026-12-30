# 05: Claude Code Adapter (`hook claude`)

**What to build:** Real-time observation of live Claude Code Sessions alongside Antigravity on the same Board via `agent-board hook claude`. Translates Claude Code's lifecycle hook payloads (`SessionStart`, `UserPromptSubmit`, `PreToolUse`, `PostToolUse`, `Notification` with `permission_prompt`, `SubagentStart`, `SubagentStop`, `Stop`, `SessionEnd`) into canonical Signals, rolls Subagents onto the parent Session's Card, and captures the originating macOS parent terminal application hint during hook execution so Jump-to-Harness can later focus the right terminal.

**Blocked by:** 04: Antigravity Adapter & Fail-Open Hook Emitter (`hook antigravity`)

**Status:** ready-for-agent

- [ ] Piping Claude Code `SessionStart`, `UserPromptSubmit`, `PreToolUse`, `PostToolUse`, `Stop`, and `SessionEnd` hook JSON into `agent-board hook claude` creates and transitions Cards live on the Board with the Claude Code Harness badge.
- [ ] Claude Code `Notification` (`permission_prompt`) transitions the Session to `Needs Input` immediately.
- [ ] Claude Code `SubagentStart` and `SubagentStop` roll up onto the parent Session's Card badge without spawning separate Cards.
- [ ] `SessionEnd` moves a `Working` Session to `Done` while preserving `Needs Review` if the Session finished a turn awaiting user review.
- [ ] Hook execution captures a best-effort parent terminal application hint (e.g. Ghostty, iTerm2, Terminal, cmux) in the emitted Signal metadata while maintaining the same ~50ms fail-open `{}` + exit `0` guarantee.
- [ ] CLI Boundary tests cover all Claude Code hook event translations and fail-open behavior.
