# Security Policy

## Local-First Security Model

Agent Board is designed to run strictly on your own machine:

- **Loopback-only binding**: The daemon listens exclusively on `127.0.0.1` (default port `4242`) and is not exposed on your local network or the internet.
- **Metadata-only persistence**: Local SQLite stores only Session metadata and short previews. Full transcripts are read lazily and read-only from each Harness's own storage on disk when you open the Peek Drawer.
- **No external telemetry**: Agent Board sends zero analytics, crash reports, or network requests outside `127.0.0.1`.
- **Safe config installation**: `agent-board install` and `uninstall` create timestamped backups before modifying Harness config files and support `--dry-run`.

## Reporting a Vulnerability

If you discover a security issue, please open a **private security advisory** on GitHub (under the repository's **Security** tab) rather than filing a public issue, and include clear reproduction steps.
