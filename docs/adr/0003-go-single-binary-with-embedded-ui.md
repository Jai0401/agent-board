---
status: accepted
---

# Go Single Binary with Embedded Minimal UI

Agent Board will ship as a single Go binary (`serve`, `hook`, `install`, `uninstall`, `import`) using the standard library HTTP/SSE server, pure-Go SQLite, and an embedded minimal TypeScript/Preact static frontend via `embed.FS`. Antigravity and Claude Code execute lifecycle hooks synchronously on the critical path of every model and tool call, ruling out Node.js (~60–90 ms startup overhead) and heavy Electron shells. Go delivers ~3–5 ms hook latency and ~10 MB idle daemon RAM with zero runtime dependencies while keeping build times (~1s) and open-source contributor ergonomics dramatically simpler than Rust (~4 MB RAM, ~1.5 ms hooks, heavier async/SQLite boilerplate).
