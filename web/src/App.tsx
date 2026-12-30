import { useEffect, useMemo, useState } from 'preact/hooks';
import type { AttentionState, BoardTransport, Session } from './types';

const COLUMNS: { state: AttentionState; label: string }[] = [
  { state: 'needs_input', label: 'Needs Input' },
  { state: 'working', label: 'Working' },
  { state: 'needs_review', label: 'Needs Review' },
  { state: 'done', label: 'Done' },
];

export function formatElapsed(iso: string | undefined, nowMs: number): string {
  if (!iso) return '0s';
  const start = Date.parse(iso);
  if (Number.isNaN(start)) return '0s';
  const sec = Math.max(0, Math.floor((nowMs - start) / 1000));
  if (sec < 60) return `${sec}s`;
  const min = Math.floor(sec / 60);
  if (min < 60) return `${min}m`;
  const hr = Math.floor(min / 60);
  return `${hr}h ${min % 60}m`;
}

export interface AppProps {
  transport: BoardTransport;
}

export function App({ transport }: AppProps) {
  const [sessions, setSessions] = useState<Session[]>([]);
  const [nowMs, setNowMs] = useState<number>(() => Date.now());
  const [error, setError] = useState<string | null>(null);

  useEffect(() => {
    let active = true;
    transport
      .listSessions()
      .then((res) => {
        if (active) setSessions(res.sessions ?? []);
      })
      .catch((err) => {
        if (active) setError(err instanceof Error ? err.message : 'Unable to load sessions');
      });

    const unsubscribe = transport.subscribe({
      onUpsert(updated) {
        setSessions((prev) => {
          const idx = prev.findIndex((s) => s.id === updated.id);
          if (idx === -1) return [updated, ...prev];
          const next = prev.slice();
          next[idx] = updated;
          return next;
        });
      },
      onRemove(id) {
        setSessions((prev) => prev.filter((s) => s.id !== id));
      },
      onClear(ids) {
        const drop = new Set(ids);
        setSessions((prev) => prev.filter((s) => !drop.has(s.id)));
      },
    });

    const timer = window.setInterval(() => setNowMs(Date.now()), 1000);
    return () => {
      active = false;
      unsubscribe();
      window.clearInterval(timer);
    };
  }, [transport]);

  const grouped = useMemo(() => {
    const map: Record<AttentionState, Session[]> = {
      needs_input: [],
      working: [],
      needs_review: [],
      done: [],
    };
    for (const s of sessions) {
      map[s.state]?.push(s);
    }
    for (const col of COLUMNS) {
      map[col.state].sort((a, b) => Date.parse(b.state_changed_at) - Date.parse(a.state_changed_at));
    }
    return map;
  }, [sessions]);

  const hasNeedsInput = grouped.needs_input.length > 0;
  const doneCount = grouped.done.length;

  async function handleAck(e: Event, id: string) {
    e.stopPropagation();
    try {
      const updated = await transport.ackSession(id);
      setSessions((prev) => prev.map((s) => (s.id === updated.id ? updated : s)));
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Unable to acknowledge session');
    }
  }

  async function handleRemove(e: Event, id: string) {
    e.stopPropagation();
    try {
      await transport.removeSession(id);
      setSessions((prev) => prev.filter((s) => s.id !== id));
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Unable to remove session');
    }
  }

  async function handleClearDone() {
    try {
      const ids = await transport.clearDone();
      const drop = new Set(ids);
      setSessions((prev) => prev.filter((s) => !drop.has(s.id) && s.state !== 'done'));
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Unable to clear done sessions');
    }
  }

  return (
    <div class="board-shell">
      <header class="board-header">
        <div class="brand">
          <span class={`brand-dot${hasNeedsInput ? ' alert' : ''}`} />
          <span>Agent Board</span>
          <span class="header-meta">
            {sessions.length} session{sessions.length === 1 ? '' : 's'}
          </span>
        </div>
        <div class="header-controls">
          <button
            type="button"
            class="btn"
            disabled={doneCount === 0}
            onClick={handleClearDone}
          >
            Clear Done
          </button>
        </div>
      </header>

      {error && <div class="empty-column">{error}</div>}

      <main class="columns" aria-label="Attention State Columns">
        {COLUMNS.map(({ state, label }) => {
          const list = grouped[state];
          return (
            <section class="column" data-state={state} aria-label={label} key={state}>
              <div class="column-header">
                <span class="column-title">
                  <span class="col-dot" />
                  <span>{label}</span>
                </span>
                <span class="column-count" data-testid={`count-${state}`}>
                  {list.length}
                </span>
              </div>
              <div class="column-body">
                {list.length === 0 ? (
                  <div class="empty-column">Empty</div>
                ) : (
                  list.map((s) => {
                    const showTool = s.state === 'working' && Boolean(s.active_tool);
                    const statusLine = showTool
                      ? `${s.active_tool} · ${formatElapsed(s.tool_started_at ?? s.state_changed_at, nowMs)}`
                      : s.preview || 'Waiting for activity';
                    return (
                      <article class="card" data-state={s.state} data-session-id={s.id} key={s.id}>
                        <div class="card-title-row">
                          <div class="card-title">{s.title}</div>
                          <div class="card-actions">
                            {(s.state === 'needs_review' || s.state === 'needs_input') && (
                              <button
                                type="button"
                                class="icon-btn ack"
                                title="Acknowledge"
                                aria-label={`Acknowledge ${s.title}`}
                                onClick={(e) => handleAck(e, s.id)}
                              >
                                ✓
                              </button>
                            )}
                            <button
                              type="button"
                              class="icon-btn remove"
                              title="Remove from Board"
                              aria-label={`Remove ${s.title}`}
                              onClick={(e) => handleRemove(e, s.id)}
                            >
                              ×
                            </button>
                          </div>
                        </div>
                        <div class="card-meta-row">
                          <span class="badge badge-harness">{s.harness}</span>
                          {s.workspace_name && (
                            <span class="badge badge-workspace">{s.workspace_name}</span>
                          )}
                          {s.stale && <span class="badge badge-stale">stale</span>}
                          {s.total_subagents > 0 && (
                            <span class="badge badge-subagents" title="Subagents">
                              {s.active_subagents > 0
                                ? `${s.active_subagents}/${s.total_subagents} sub`
                                : `${s.total_subagents} sub`}
                            </span>
                          )}
                        </div>
                        <div class={`card-status${showTool ? ' tool' : ''}`}>{statusLine}</div>
                        <div class="card-footer">
                          <span>{formatElapsed(s.state_changed_at, nowMs)}</span>
                        </div>
                      </article>
                    );
                  })
                )}
              </div>
            </section>
          );
        })}
      </main>
    </div>
  );
}
