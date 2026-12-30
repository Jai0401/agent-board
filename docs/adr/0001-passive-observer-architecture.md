---
status: superseded by ADR-0005
---

# Passive Observer Architecture

Agent Board will operate strictly as a passive observer over external Harnesses rather than launching, wrapping, or hosting agent chat sessions itself. Existing Kanban tools (such as Vibe Kanban and Superset) act as active orchestrators that own git worktrees and CLI processes, which locks out GUI Harnesses like Antigravity and bloats the surface into another full IDE. Accepting a read-only observation boundary keeps the Board minimal and Harness-agnostic at the cost of deferring direct inline replies and spawning to the native Harness.
