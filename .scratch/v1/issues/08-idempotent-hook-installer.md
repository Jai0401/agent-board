# 08: Idempotent Hook Installer (`install` & `uninstall`)

**What to build:** One-command onboarding and clean reversal via `agent-board install` and `agent-board uninstall` (both supporting `--dry-run`). Running `install` locates Antigravity's global lifecycle hooks config and Claude Code's global user settings, creates timestamped backups before writing, and idempotently merges Agent Board's `hook antigravity` and `hook claude` entries while preserving every existing user hook intact. Running `uninstall` removes only Agent Board's entries cleanly.

**Blocked by:** 04: Antigravity Adapter & Fail-Open Hook Emitter (`hook antigravity`), 05: Claude Code Adapter (`hook claude`)

**Status:** ready-for-agent

- [ ] `agent-board install` creates Antigravity's global hooks config if absent, or safely merges Agent Board hook entries into existing Antigravity and Claude Code configs without clobbering user-defined hooks.
- [ ] Running `agent-board install` multiple times is strictly idempotent (produces zero duplicate hook entries).
- [ ] Both `install` and `uninstall` create a timestamped backup before modifying any existing config file.
- [ ] Passing `--dry-run` to `install` or `uninstall` prints the planned changes without modifying any files on disk.
- [ ] `agent-board uninstall` removes only Agent Board-managed hook entries while leaving all pre-existing user hooks untouched.
- [ ] CLI Boundary tests against temporary home/config directories verify first-time creation, merge preservation, idempotency, backups, `--dry-run`, and clean uninstall.
