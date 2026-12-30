---
status: accepted
---

# Strict Signals for Needs Input (No Heuristic Timeout Promotion)

A Session enters `Needs Input` only on an explicit Harness Signal (such as an `ask_question` tool call, a turn error, or a Harness permission-prompt hook like Claude Code's `Notification`), never via a duration heuristic on long-running tools. Antigravity's lifecycle hooks do not currently emit a dedicated permission-prompt event, so inferring approval waits from `PreToolUse` elapsed time would misclassify normal slow builds and test suites as blocked. Preserving zero false positives keeps the `Needs Input` column trustworthy; long tool calls remain visible in `Working` with a live tool name and elapsed timer.
