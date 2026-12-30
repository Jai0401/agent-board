---
status: accepted
---

# Loopback-Only Daemon and Metadata-Only Persistence

The daemon will bind strictly to `127.0.0.1` (default port `4242`) and persist only lightweight Session metadata and short previews in local SQLite, reading fuller Peek context lazily from each Harness's `transcriptPath` on disk rather than mirroring full transcripts. Hook payloads and transcripts contain sensitive prompts, file paths, and code snippets; keeping storage metadata-only keeps the database kilobytes-small, avoids duplicating private data, and eliminates LAN/remote-access security surface in v1 at the cost of requiring the original transcript file on disk when opening a Peek drawer.
