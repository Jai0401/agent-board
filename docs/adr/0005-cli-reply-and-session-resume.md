---
status: accepted
---

# Direct CLI Messaging and Session-Specific Resume

Agent Board supersedes ADR-0001's strict read-only boundary to support sending follow-up messages and resuming specific Sessions directly where the underlying Harness exposes a documented interface. For Claude Code, Agent Board dispatches follow-up turns via `claude --resume <session-id> -p <message>` and opens a terminal session running `claude --resume <session-id>`. Antigravity Desktop does not expose a public deep-link to an existing conversation ID or an external RPC to inject replies into an open thread; for Antigravity, messaging opens the documented `antigravity://open?prompt=<text>` composer URI and focusing activates Antigravity while copying the Session title to the clipboard for quick sidebar lookup.
