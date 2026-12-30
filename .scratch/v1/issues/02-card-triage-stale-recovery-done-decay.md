# 02: Card Triage, Stale Recovery & Done Decay

**What to build:** Complete Card lifecycle triage and automatic cleanup end-to-end. On the Board, clicking the `✓` acknowledge button on a `Needs Review` (or `Needs Input`) Card moves it to `Done`, clicking "Remove from Board" removes the Card from Agent Board's local store without touching any data in the underlying Harness, and clicking "Clear Done" clears all visible `Done` Cards. Clicking a Card itself never auto-acknowledges it. If a previously removed or `Done` Session later receives a new active Signal, it automatically reappears in `Working`. Meanwhile, a deterministic time-based sweep marks any `Working` Session silent for more than 30 minutes as `Done` with a stale indicator, and hides `Done` Cards older than 24 hours from the default Board view.

**Blocked by:** 01: Walking Skeleton — Live Signal to 4-Column Board

**Status:** ready-for-agent

- [ ] Clicking `✓` on a `Needs Review` or `Needs Input` Card invokes `POST /api/sessions/{id}/ack`, persists the Session as `Done`, and broadcasts the move over SSE.
- [ ] Removing a Card invokes `DELETE /api/sessions/{id}`, deletes/hides the Card locally from Agent Board without touching Harness state, and broadcasts removal over SSE.
- [ ] Sending a new active Signal for a `Done` or previously removed Session automatically revives its Card into `Working` and clears any stale marker.
- [ ] Clicking "Clear Done" invokes `POST /api/sessions/clear-done` and removes all currently visible `Done` Cards from the Board.
- [ ] Using an injected fake Clock on the Daemon HTTP+SSE seam, a `Working` Session with >30 minutes of silence automatically transitions to `Done` marked as stale, and a `Done` Session older than 24 hours is excluded from `GET /api/sessions`.
- [ ] Daemon HTTP+SSE and Embedded Board UI tests verify all triage actions, revival, stale recovery, and 24-hour decay.
