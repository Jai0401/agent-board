import { useEffect, useMemo, useRef, useState } from 'preact/hooks';
import {
  applyFavicon,
  formatBoardTitle,
  loadNotificationPrefs,
  saveNotificationPrefs,
  type NotificationPrefs,
} from './alerts';
import type { AttentionState, BoardTransport, DiscoveredSession, PeekResponse, Session } from './types';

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

const STATE_LABELS: Record<AttentionState, string> = {
  needs_input: 'Needs Input',
  working: 'Working',
  needs_review: 'Needs Review',
  done: 'Done',
};

const IMPORT_WINDOWS: { hours: number; label: string }[] = [
  { hours: 24, label: '24h' },
  { hours: 72, label: '3d' },
  { hours: 168, label: '7d' },
  { hours: 720, label: '30d' },
  { hours: 0, label: 'All' },
];

function formatTokens(inTok?: number, outTok?: number): string {
  const total = (inTok ?? 0) + (outTok ?? 0);
  if (total <= 0) return '—';
  if (total < 1000) return String(total);
  if (total < 1_000_000) return `${(total / 1000).toFixed(1)}k`;
  return `${(total / 1_000_000).toFixed(2)}m`;
}

function formatMsgTime(iso?: string): string {
  if (!iso) return '';
  const ms = Date.parse(iso);
  if (Number.isNaN(ms)) return '';
  return new Date(ms).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' });
}

export interface AppProps {
  transport: BoardTransport;
}

export function App({ transport }: AppProps) {
  const [sessions, setSessions] = useState<Session[]>([]);
  const [selectedWorkspaces, setSelectedWorkspaces] = useState<string[]>([]);
  const [selectedHarnesses, setSelectedHarnesses] = useState<string[]>([]);
  const [notifPrefs, setNotifPrefs] = useState<NotificationPrefs>(() => loadNotificationPrefs());
  const [nowMs, setNowMs] = useState<number>(() => Date.now());
  const [error, setError] = useState<string | null>(null);
  const [selectedId, setSelectedId] = useState<string | null>(null);
  const [peek, setPeek] = useState<PeekResponse | null>(null);
  const [peekLoading, setPeekLoading] = useState(false);
  const [peekError, setPeekError] = useState<string | null>(null);
  const [copiedField, setCopiedField] = useState<string | null>(null);
  const [drawerTab, setDrawerTab] = useState<'overview' | 'history'>('overview');
  const [focusNotice, setFocusNotice] = useState<string | null>(null);
  const [replyText, setReplyText] = useState('');
  const [replySending, setReplySending] = useState(false);
  const [replyNote, setReplyNote] = useState<{ text: string; isError: boolean } | null>(null);
  const [importOpen, setImportOpen] = useState(false);
  const [importHours, setImportHours] = useState<number>(168);
  const [importSearch, setImportSearch] = useState('');
  const [importLoading, setImportLoading] = useState(false);
  const [importError, setImportError] = useState<string | null>(null);
  const [candidates, setCandidates] = useState<DiscoveredSession[]>([]);
  const [selectedImports, setSelectedImports] = useState<string[]>([]);
  const historyEndRef = useRef<HTMLDivElement | null>(null);
  const prevStatesRef = useRef<Map<string, AttentionState>>(new Map());
  const notifPrefsRef = useRef<NotificationPrefs>(notifPrefs);
  notifPrefsRef.current = notifPrefs;

  function maybeNotify(updated: Session) {
    const prefs = notifPrefsRef.current;
    if (!prefs.enabled) return;
    if (typeof Notification === 'undefined' || Notification.permission !== 'granted') return;
    const prev = prevStatesRef.current.get(updated.id);
    if (prev === updated.state) return;
    const shouldNotify =
      updated.state === 'needs_input' ||
      (prefs.includeReview && updated.state === 'needs_review');
    if (!shouldNotify) return;
    const label = updated.state === 'needs_input' ? 'Needs Input' : 'Needs Review';
    try {
      new Notification(`${label}: ${updated.title}`, {
        body: updated.preview || `${updated.harness}${updated.workspace_name ? ` · ${updated.workspace_name}` : ''}`,
      });
    } catch {
      // Ignore Notification constructor errors in restricted environments
    }
  }

  useEffect(() => {
    let active = true;
    transport
      .listSessions()
      .then((res) => {
        if (!active) return;
        const list = res.sessions ?? [];
        const map = new Map<string, AttentionState>();
        for (const s of list) map.set(s.id, s.state);
        prevStatesRef.current = map;
        setSessions(list);
      })
      .catch((err) => {
        if (active) setError(err instanceof Error ? err.message : 'Unable to load sessions');
      });

    const unsubscribe = transport.subscribe({
      onUpsert(updated) {
        maybeNotify(updated);
        prevStatesRef.current.set(updated.id, updated.state);
        setSessions((prev) => {
          const idx = prev.findIndex((s) => s.id === updated.id);
          if (idx === -1) return [updated, ...prev];
          const next = prev.slice();
          next[idx] = updated;
          return next;
        });
      },
      onRemove(id) {
        prevStatesRef.current.delete(id);
        setSessions((prev) => prev.filter((s) => s.id !== id));
      },
      onClear(ids) {
        const drop = new Set(ids);
        for (const id of ids) prevStatesRef.current.delete(id);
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

  const availableWorkspaces = useMemo(() => {
    const set = new Set<string>();
    for (const s of sessions) if (s.workspace_name) set.add(s.workspace_name);
    return Array.from(set).sort();
  }, [sessions]);

  const availableHarnesses = useMemo(() => {
    const set = new Set<string>();
    for (const s of sessions) if (s.harness) set.add(s.harness);
    return Array.from(set).sort();
  }, [sessions]);

  const filteredSessions = useMemo(() => {
    return sessions.filter((s) => {
      if (selectedWorkspaces.length > 0 && !selectedWorkspaces.includes(s.workspace_name)) {
        return false;
      }
      if (selectedHarnesses.length > 0 && !selectedHarnesses.includes(s.harness)) {
        return false;
      }
      return true;
    });
  }, [sessions, selectedWorkspaces, selectedHarnesses]);

  const grouped = useMemo(() => {
    const map: Record<AttentionState, Session[]> = {
      needs_input: [],
      working: [],
      needs_review: [],
      done: [],
    };
    for (const s of filteredSessions) {
      map[s.state]?.push(s);
    }
    for (const col of COLUMNS) {
      map[col.state].sort((a, b) => Date.parse(b.state_changed_at) - Date.parse(a.state_changed_at));
    }
    return map;
  }, [filteredSessions]);

  const totalNeedsInput = useMemo(
    () => sessions.filter((s) => s.state === 'needs_input').length,
    [sessions],
  );
  const totalNeedsReview = useMemo(
    () => sessions.filter((s) => s.state === 'needs_review').length,
    [sessions],
  );

  useEffect(() => {
    document.title = formatBoardTitle(totalNeedsInput, totalNeedsReview);
    applyFavicon(totalNeedsInput > 0);
  }, [totalNeedsInput, totalNeedsReview]);

  const hasNeedsInput = totalNeedsInput > 0;
  const doneCount = sessions.filter((s) => s.state === 'done').length;

  function toggleValue(list: string[], value: string): string[] {
    return list.includes(value) ? list.filter((v) => v !== value) : [...list, value];
  }

  async function toggleNotifications() {
    if (!notifPrefs.enabled) {
      let granted = false;
      if (typeof Notification !== 'undefined') {
        if (Notification.permission === 'granted') {
          granted = true;
        } else if (Notification.permission !== 'denied') {
          const result = await Notification.requestPermission();
          granted = result === 'granted';
        }
      }
      const next: NotificationPrefs = { ...notifPrefs, enabled: granted };
      setNotifPrefs(next);
      saveNotificationPrefs(next);
    } else {
      const next: NotificationPrefs = { ...notifPrefs, enabled: false };
      setNotifPrefs(next);
      saveNotificationPrefs(next);
    }
  }

  function toggleIncludeReview() {
    const next: NotificationPrefs = { ...notifPrefs, includeReview: !notifPrefs.includeReview };
    setNotifPrefs(next);
    saveNotificationPrefs(next);
  }

  useEffect(() => {
    setReplyText('');
    setReplyNote(null);
    setFocusNotice(null);
    setDrawerTab('overview');
    if (!selectedId) {
      setPeek(null);
      setPeekError(null);
      setPeekLoading(false);
      return;
    }
    let active = true;
    setPeekLoading(true);
    setPeekError(null);
    transport
      .peekSession(selectedId)
      .then((res) => {
        if (active) setPeek(res);
      })
      .catch((err) => {
        if (active) setPeekError(err instanceof Error ? err.message : 'Unable to load peek details');
      })
      .finally(() => {
        if (active) setPeekLoading(false);
      });

    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setSelectedId(null);
    };
    window.addEventListener('keydown', onKey);
    return () => {
      active = false;
      window.removeEventListener('keydown', onKey);
    };
  }, [selectedId, transport]);

  const selectedSession = useMemo(
    () => (selectedId ? sessions.find((s) => s.id === selectedId) ?? peek?.session ?? null : null),
    [selectedId, sessions, peek],
  );

  async function copyText(field: string, value: string) {
    try {
      await navigator.clipboard.writeText(value);
      setCopiedField(field);
      window.setTimeout(() => setCopiedField((prev) => (prev === field ? null : prev)), 1500);
    } catch {
      setCopiedField(null);
    }
  }

  async function handleFocus(e: Event, id: string) {
    e.stopPropagation();
    setFocusNotice(null);
    try {
      const res = await transport.focusSession(id);
      if (!res.focused) {
        setFocusNotice(res.fallback_reason || 'Could not focus Harness — copy the Workspace path or Session ID.');
      } else if (res.note) {
        setFocusNotice(res.note);
      }
    } catch (err) {
      setFocusNotice(err instanceof Error ? err.message : 'Unable to focus Harness');
    }
  }

  async function handleSendMessage(e: Event) {
    e.preventDefault();
    if (!selectedSession) return;
    const text = replyText.trim();
    if (!text || replySending) return;
    setReplySending(true);
    setReplyNote(null);
    try {
      const res = await transport.sendMessage(selectedSession.id, text);
      if (res.session) {
        const updated = res.session;
        prevStatesRef.current.set(updated.id, updated.state);
        setSessions((prev) => {
          const idx = prev.findIndex((s) => s.id === updated.id);
          if (idx === -1) return [updated, ...prev];
          const next = prev.slice();
          next[idx] = updated;
          return next;
        });
      }
      if (res.sent) {
        setReplyText('');
        setReplyNote({ text: res.note || 'Sent.', isError: false });
      } else {
        setReplyNote({ text: res.fallback_reason || 'Could not send message.', isError: true });
      }
    } catch (err) {
      setReplyNote({
        text: err instanceof Error ? err.message : 'Unable to send message',
        isError: true,
      });
    } finally {
      setReplySending(false);
    }
  }

  async function handleAck(e: Event, id: string) {
    e.stopPropagation();
    try {
      const updated = await transport.ackSession(id);
      prevStatesRef.current.set(updated.id, updated.state);
      setSessions((prev) => prev.map((s) => (s.id === updated.id ? updated : s)));
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Unable to acknowledge session');
    }
  }

  async function handleRemove(e: Event, id: string) {
    e.stopPropagation();
    try {
      await transport.removeSession(id);
      prevStatesRef.current.delete(id);
      setSessions((prev) => prev.filter((s) => s.id !== id));
      setSelectedId((prev) => (prev === id ? null : prev));
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Unable to remove session');
    }
  }

  async function loadImportCandidates(hours: number) {
    setImportHours(hours);
    setImportLoading(true);
    setImportError(null);
    setSelectedImports([]);
    try {
      const found = await transport.discoverImports(hours);
      setCandidates(found);
    } catch (err) {
      setImportError(err instanceof Error ? err.message : 'Unable to discover sessions');
      setCandidates([]);
    } finally {
      setImportLoading(false);
    }
  }

  async function openImportPicker() {
    setImportOpen(true);
    setImportSearch('');
    await loadImportCandidates(importHours);
  }

  const visibleCandidates = useMemo(() => {
    const q = importSearch.trim().toLowerCase();
    if (!q) return candidates;
    return candidates.filter((c) =>
      [c.title, c.preview, c.workspace_name, c.harness, c.model ?? '', c.external_session_id]
        .join(' ')
        .toLowerCase()
        .includes(q),
    );
  }, [candidates, importSearch]);

  async function commitImport() {
    const chosen = candidates.filter((c) => selectedImports.includes(c.id));
    if (chosen.length === 0) return;
    try {
      const imported = await transport.importSessions(chosen);
      setSessions((prev) => {
        const next = prev.slice();
        for (const session of imported) {
          prevStatesRef.current.set(session.id, session.state);
          const idx = next.findIndex((s) => s.id === session.id);
          if (idx === -1) next.unshift(session);
          else next[idx] = session;
        }
        return next;
      });
      setImportOpen(false);
    } catch (err) {
      setImportError(err instanceof Error ? err.message : 'Unable to import sessions');
    }
  }

  async function handleClearDone() {
    try {
      const ids = await transport.clearDone();
      const drop = new Set(ids);
      for (const id of ids) prevStatesRef.current.delete(id);
      setSessions((prev) => prev.filter((s) => !drop.has(s.id) && s.state !== 'done'));
    } catch (err) {
      setError(err instanceof Error ? err.message : 'Unable to clear done sessions');
    }
  }

  return (
    <div class="board-shell">
      <header class="board-header">
        <div class="brand">
          <svg
            class="brand-mark"
            width="14"
            height="12"
            viewBox="0 0 14 12"
            fill="currentColor"
            aria-hidden="true"
          >
            <rect x="0" y="0" width="3" height="12" rx="0.75" />
            <rect x="5.5" y="0" width="3" height="7.5" rx="0.75" />
            <rect x="11" y="0" width="3" height="10" rx="0.75" />
          </svg>
          <span class="brand-slash" aria-hidden="true">/</span>
          <span>Agent Board</span>
          <span class="brand-slash" aria-hidden="true">/</span>
          <span class="header-meta">
            {sessions.length} session{sessions.length === 1 ? '' : 's'}
          </span>
          <span class={`brand-dot${hasNeedsInput ? ' alert' : ''}`} aria-hidden="true" />
        </div>
        <div class="header-controls">
          <button
            type="button"
            class={`btn toggle-btn${notifPrefs.enabled ? ' active' : ''}`}
            aria-pressed={notifPrefs.enabled}
            onClick={toggleNotifications}
          >
            {notifPrefs.enabled ? 'Alerts: On' : 'Alerts: Off'}
          </button>
          {notifPrefs.enabled && (
            <button
              type="button"
              class={`btn toggle-btn${notifPrefs.includeReview ? ' active' : ''}`}
              aria-pressed={notifPrefs.includeReview}
              onClick={toggleIncludeReview}
            >
              {notifPrefs.includeReview ? 'Notify: Input + Review' : 'Notify: Input only'}
            </button>
          )}
          <button type="button" class="btn" onClick={openImportPicker}>
            Import
          </button>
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

      {(availableWorkspaces.length > 0 || availableHarnesses.length > 0) && (
        <div class="filter-bar" role="region" aria-label="Filters">
          {availableWorkspaces.length > 0 && (
            <div class="filter-group">
              <span class="filter-label">Workspace</span>
              {availableWorkspaces.map((ws) => {
                const active = selectedWorkspaces.includes(ws);
                return (
                  <button
                    type="button"
                    key={ws}
                    class={`pill${active ? ' active' : ''}`}
                    aria-pressed={active}
                    onClick={() => setSelectedWorkspaces((prev) => toggleValue(prev, ws))}
                  >
                    {ws}
                  </button>
                );
              })}
            </div>
          )}
          {availableWorkspaces.length > 0 && availableHarnesses.length > 0 && (
            <div class="filter-divider" />
          )}
          {availableHarnesses.length > 0 && (
            <div class="filter-group">
              <span class="filter-label">Harness</span>
              {availableHarnesses.map((h) => {
                const active = selectedHarnesses.includes(h);
                return (
                  <button
                    type="button"
                    key={h}
                    data-harness={h}
                    class={`pill${active ? ' active' : ''}`}
                    aria-pressed={active}
                    onClick={() => setSelectedHarnesses((prev) => toggleValue(prev, h))}
                  >
                    {h}
                  </button>
                );
              })}
            </div>
          )}
          {(selectedWorkspaces.length > 0 || selectedHarnesses.length > 0) && (
            <button
              type="button"
              class="pill"
              onClick={() => {
                setSelectedWorkspaces([]);
                setSelectedHarnesses([]);
              }}
            >
              Reset
            </button>
          )}
        </div>
      )}

      {error && <div class="board-error">{error}</div>}
      {focusNotice && (
        <div class="notice-bar" role="status">
          <span>{focusNotice}</span>
          <button type="button" class="icon-btn" aria-label="Dismiss notice" onClick={() => setFocusNotice(null)}>
            ×
          </button>
        </div>
      )}

      <main class="columns" aria-label="Attention State Columns">
        {COLUMNS.map(({ state, label }) => {
          const list = grouped[state];
          return (
            <section
              class="column"
              data-state={state}
              data-has-items={list.length > 0 ? 'true' : 'false'}
              aria-label={label}
              key={state}
            >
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
                      <article
                        class="card"
                        data-state={s.state}
                        data-session-id={s.id}
                        key={s.id}
                        onClick={() => setSelectedId(s.id)}
                      >
                        <div class="card-title-row">
                          <div class="card-title">{s.title}</div>
                          <div class="card-actions">
                            <button
                              type="button"
                              class="icon-btn jump"
                              title="Open in Harness"
                              aria-label={`Open ${s.title} in Harness`}
                              onClick={(e) => handleFocus(e, s.id)}
                            >
                              ↗
                            </button>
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
                        <div class={`card-status${showTool ? ' tool' : ''}`}>{statusLine}</div>
                        <div class="card-footer">
                          <div class="card-meta-row">
                            <span class="badge badge-harness" data-harness={s.harness}>
                              {s.harness}
                            </span>
                            {s.workspace_name && (
                              <>
                                <span class="meta-sep">·</span>
                                <span class="badge badge-workspace">{s.workspace_name}</span>
                              </>
                            )}
                            {s.stale && (
                              <>
                                <span class="meta-sep">·</span>
                                <span class="badge badge-stale">stale</span>
                              </>
                            )}
                            {s.total_subagents > 0 && (
                              <>
                                <span class="meta-sep">·</span>
                                <span class="badge badge-subagents" title="Subagents">
                                  {s.active_subagents > 0
                                    ? `${s.active_subagents}/${s.total_subagents} sub`
                                    : `${s.total_subagents} sub`}
                                </span>
                              </>
                            )}
                          </div>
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

      {selectedSession && (
        <div
          class="drawer-backdrop"
          data-testid="peek-backdrop"
          onClick={() => setSelectedId(null)}
        >
          <aside
            class="drawer"
            role="dialog"
            aria-label="Session Peek"
            onClick={(e) => e.stopPropagation()}
          >
            <div class="drawer-header">
              <div>
                <h2 class="drawer-title">{selectedSession.title}</h2>
                <div class="card-meta-row">
                  <span class="badge badge-harness" data-harness={selectedSession.harness}>
                    {selectedSession.harness}
                  </span>
                  <span class="meta-sep">·</span>
                  <span class="badge badge-state" data-state={selectedSession.state}>
                    {STATE_LABELS[selectedSession.state]}
                  </span>
                  {(selectedSession.model || peek?.transcript.model) && (
                    <>
                      <span class="meta-sep">·</span>
                      <span class="badge badge-workspace">
                        {selectedSession.model || peek?.transcript.model}
                      </span>
                    </>
                  )}
                  {selectedSession.stale && (
                    <>
                      <span class="meta-sep">·</span>
                      <span class="badge badge-stale">stale</span>
                    </>
                  )}
                </div>
              </div>
              <button
                type="button"
                class="icon-btn"
                aria-label="Close Peek"
                onClick={() => setSelectedId(null)}
              >
                ×
              </button>
            </div>

            <div class="drawer-tabs" role="tablist" aria-label="Peek views">
              <div class="drawer-tab-group">
                <button
                  type="button"
                  role="tab"
                  aria-selected={drawerTab === 'overview'}
                  class={`drawer-tab${drawerTab === 'overview' ? ' active' : ''}`}
                  onClick={() => setDrawerTab('overview')}
                >
                  Overview
                </button>
                <button
                  type="button"
                  role="tab"
                  aria-selected={drawerTab === 'history'}
                  class={`drawer-tab${drawerTab === 'history' ? ' active' : ''}`}
                  onClick={() => setDrawerTab('history')}
                >
                  History ({peek?.transcript.messages?.length ?? 0})
                </button>
              </div>
              <span class="header-meta">
                {formatElapsed(selectedSession.last_signal_at, nowMs)} ago
              </span>
            </div>

            <div class="drawer-body">
              {focusNotice && (
                <div class="drawer-notice" role="status">
                  {focusNotice}
                </div>
              )}

              {drawerTab === 'overview' ? (
                <>
                  {peek?.transcript.available && (
                    <div class="stats-strip">
                      <div class="stat-cell">
                        <span class="stat-value">
                          {peek.transcript.user_turns ?? 0}
                        </span>
                        <span class="stat-label">Turns</span>
                      </div>
                      <div class="stat-cell">
                        <span class="stat-value">
                          {peek.transcript.tool_call_count ?? 0}
                        </span>
                        <span class="stat-label">Tools</span>
                      </div>
                      <div class="stat-cell">
                        <span class="stat-value">
                          {peek.transcript.files_touched?.length ?? 0}
                        </span>
                        <span class="stat-label">Files</span>
                      </div>
                      <div class="stat-cell">
                        <span class="stat-value">
                          {formatTokens(peek.transcript.input_tokens, peek.transcript.output_tokens)}
                        </span>
                        <span class="stat-label">Tokens</span>
                      </div>
                    </div>
                  )}

                  {selectedSession.active_tool && selectedSession.state === 'working' && (
                    <div class="drawer-section">
                      <span class="drawer-label">Active Tool</span>
                      <div class="mono-row tool-row">
                        <span>{selectedSession.active_tool}</span>
                        <span>
                          {formatElapsed(selectedSession.tool_started_at ?? selectedSession.state_changed_at, nowMs)}
                        </span>
                      </div>
                    </div>
                  )}

                  <div class="drawer-section">
                    <span class="drawer-label">
                      {selectedSession.harness === 'claude'
                        ? 'Reply to Claude Code Session'
                        : selectedSession.harness === 'opencode'
                          ? 'Reply to OpenCode Session'
                          : 'Direct Reply'}
                    </span>
                    {selectedSession.harness === 'claude' || selectedSession.harness === 'opencode' ? (
                      <>
                        <form class="reply-form" onSubmit={handleSendMessage}>
                          <textarea
                            class="reply-input"
                            aria-label="Message text"
                            placeholder="Send a follow-up prompt to this session..."
                            value={replyText}
                            disabled={replySending}
                            onInput={(e) => setReplyText((e.target as HTMLTextAreaElement).value)}
                            onKeyDown={(e) => {
                              if (e.key === 'Enter' && !e.shiftKey) {
                                e.preventDefault();
                                void handleSendMessage(e);
                              }
                            }}
                          />
                          <div class="reply-row">
                            <span class="reply-hint">
                              {selectedSession.harness === 'opencode'
                                ? 'Runs opencode run --session <id>'
                                : 'Runs claude --resume <id> -p'}
                            </span>
                            <button
                              type="submit"
                              class="btn btn-primary"
                              disabled={replySending || replyText.trim() === ''}
                            >
                              {replySending ? 'Sending…' : 'Send'}
                            </button>
                          </div>
                        </form>
                        {replyNote && (
                          <div class={replyNote.isError ? 'drawer-notice' : 'drawer-info'} role="status">
                            {replyNote.text}
                          </div>
                        )}
                      </>
                    ) : selectedSession.harness === 'antigravity' ? (
                      <>
                        <div class="drawer-text muted">
                          Antigravity has no external API to reply inside an existing conversation — use Open in Harness ↗ to reply directly.
                        </div>
                        <a
                          class="handoff-link"
                          href={`antigravity://open?prompt=${encodeURIComponent(
                            `Continue previous Antigravity session "${selectedSession.title}" (${selectedSession.external_session_id}): `,
                          )}`}
                        >
                          Continue in new Antigravity chat ↗
                        </a>
                      </>
                    ) : (
                      <div class="drawer-text muted">
                        Direct messaging is unavailable for this Harness.
                      </div>
                    )}
                  </div>

                  <div class="drawer-section">
                    <span class="drawer-label">Transcript Context</span>
                    {peekLoading ? (
                      <div class="drawer-text muted">Reading transcript…</div>
                    ) : peekError ? (
                      <div class="drawer-text muted">{peekError}</div>
                    ) : peek && peek.transcript.available ? (
                      <>
                        {peek.transcript.last_assistant_message && (
                          <div class="drawer-subsection">
                            <div class="drawer-section-head">
                              <span class="drawer-label">Last Assistant Response</span>
                              <button
                                type="button"
                                class="copy-link"
                                onClick={() => copyText('last_msg', peek.transcript.last_assistant_message ?? '')}
                              >
                                {copiedField === 'last_msg' ? 'Copied!' : 'Copy'}
                              </button>
                            </div>
                            <div class="drawer-text">{peek.transcript.last_assistant_message}</div>
                          </div>
                        )}
                        {peek.transcript.initial_prompt && (
                          <div class="drawer-subsection">
                            <div class="drawer-section-head">
                              <span class="drawer-label">Initial Prompt</span>
                              <button
                                type="button"
                                class="copy-link"
                                onClick={() => copyText('init_prompt', peek.transcript.initial_prompt ?? '')}
                              >
                                {copiedField === 'init_prompt' ? 'Copied!' : 'Copy'}
                              </button>
                            </div>
                            <div class="drawer-text">{peek.transcript.initial_prompt}</div>
                          </div>
                        )}
                      </>
                    ) : (
                      <div class="drawer-text muted">
                        {peek?.transcript.note || 'Transcript preview unavailable.'}
                      </div>
                    )}
                  </div>

                  {peek?.transcript.files_touched && peek.transcript.files_touched.length > 0 && (
                    <div class="drawer-section">
                      <span class="drawer-label">
                        Files Touched ({peek.transcript.files_touched.length})
                      </span>
                      <div class="files-list">
                        {peek.transcript.files_touched.map((filePath) => (
                          <div class="file-row" key={filePath}>
                            <span class="mono-value" title={filePath}>
                              {filePath}
                            </span>
                            <button
                              type="button"
                              class="copy-link"
                              onClick={() => copyText(`file:${filePath}`, filePath)}
                            >
                              {copiedField === `file:${filePath}` ? 'Copied!' : 'Copy'}
                            </button>
                          </div>
                        ))}
                      </div>
                    </div>
                  )}

                  {peek?.transcript.tools && peek.transcript.tools.length > 0 && (
                    <div class="drawer-section">
                      <span class="drawer-label">Tools Used</span>
                      <div class="tools-inline">
                        {peek.transcript.tools.map((t) => (
                          <span key={t.name}>
                            {t.name} <span class="tool-count">×{t.count}</span>
                          </span>
                        ))}
                      </div>
                    </div>
                  )}

                  <div class="drawer-section">
                    <span class="drawer-label">Workspace</span>
                    <div class="mono-row">
                      <span class="mono-value">{selectedSession.workspace || 'Unknown'}</span>
                      {selectedSession.workspace && (
                        <button
                          type="button"
                          class="btn"
                          onClick={() => copyText('workspace', selectedSession.workspace)}
                        >
                          {copiedField === 'workspace' ? 'Copied!' : 'Copy'}
                        </button>
                      )}
                    </div>
                  </div>

                  <div class="drawer-section">
                    <span class="drawer-label">Session ID</span>
                    <div class="mono-row">
                      <span class="mono-value">{selectedSession.external_session_id}</span>
                      <button
                        type="button"
                        class="btn"
                        onClick={() => copyText('session_id', selectedSession.external_session_id)}
                      >
                        {copiedField === 'session_id' ? 'Copied!' : 'Copy'}
                      </button>
                    </div>
                  </div>

                  {peek && peek.subagents.length > 0 && (
                    <div class="drawer-section">
                      <span class="drawer-label">Subagents ({peek.subagents.length})</span>
                      <div class="subagent-list">
                        {peek.subagents.map((sa) => (
                          <div class="subagent-row" key={sa.subagent_id}>
                            <span>{sa.role || sa.subagent_id}</span>
                            <span>{sa.status}</span>
                          </div>
                        ))}
                      </div>
                    </div>
                  )}
                </>
              ) : (
                <>
                  <div class="history-bar">
                    <span>
                      {peekLoading
                        ? 'Loading chat history…'
                        : `${peek?.transcript.messages?.length ?? 0} messages${peek?.transcript.truncated ? ' (latest 200)' : ''}`}
                    </span>
                    <button
                      type="button"
                      class="copy-link"
                      onClick={() => historyEndRef.current?.scrollIntoView({ behavior: 'smooth' })}
                    >
                      Jump to latest ↓
                    </button>
                  </div>
                  {peekLoading ? (
                    <div class="empty-column">Streaming transcript…</div>
                  ) : !peek?.transcript.messages || peek.transcript.messages.length === 0 ? (
                    <div class="empty-column">
                      {peek?.transcript.note || 'No chat messages recorded in transcript.'}
                    </div>
                  ) : (
                    <div class="history-list">
                      {peek.transcript.messages.map((msg, idx) => (
                        <article
                          class="history-msg"
                          data-role={msg.role}
                          data-harness={selectedSession.harness}
                          key={`${idx}-${msg.timestamp ?? ''}`}
                        >
                          <div class="history-meta">
                            <div class="history-role-group">
                              <span
                                class="history-role"
                                data-role={msg.role}
                                data-harness={selectedSession.harness}
                              >
                                {msg.role === 'user' ? 'User' : selectedSession.harness}
                              </span>
                              {msg.model && <span>{msg.model}</span>}
                              {msg.timestamp && <span>{formatMsgTime(msg.timestamp)}</span>}
                            </div>
                            <button
                              type="button"
                              class="copy-link"
                              onClick={() => copyText(`msg:${idx}`, msg.content)}
                            >
                              {copiedField === `msg:${idx}` ? 'Copied!' : 'Copy'}
                            </button>
                          </div>
                          <div class="history-content">{msg.content}</div>
                          {msg.tools && msg.tools.length > 0 && (
                            <div class="history-tools">
                              {msg.tools.map((toolName, ti) => (
                                <span key={`${toolName}-${ti}`}>
                                  {ti > 0 ? '· ' : ''}
                                  {toolName}
                                </span>
                              ))}
                            </div>
                          )}
                        </article>
                      ))}
                      <div ref={historyEndRef} />
                    </div>
                  )}
                </>
              )}
            </div>

            <div class="drawer-footer">
              <button
                type="button"
                class="btn btn-danger"
                onClick={(e) => handleRemove(e, selectedSession.id)}
              >
                Remove from Board
              </button>
              <div class="card-actions">
                <button
                  type="button"
                  class="btn"
                  onClick={(e) => handleFocus(e, selectedSession.id)}
                >
                  Open in Harness ↗
                </button>
                {(selectedSession.state === 'needs_review' || selectedSession.state === 'needs_input') && (
                  <button
                    type="button"
                    class="btn btn-primary"
                    onClick={(e) => handleAck(e, selectedSession.id)}
                  >
                    Acknowledge ✓
                  </button>
                )}
              </div>
            </div>
          </aside>
        </div>
      )}

      {importOpen && (
        <div class="modal-backdrop" onClick={() => setImportOpen(false)}>
          <div
            class="modal"
            role="dialog"
            aria-label="Import Sessions"
            onClick={(e) => e.stopPropagation()}
          >
            <div class="drawer-header">
              <div>
                <h2 class="drawer-title">Import Sessions</h2>
                <span class="header-meta">Recent local Antigravity, Claude Code, and OpenCode sessions</span>
              </div>
              <button
                type="button"
                class="icon-btn"
                aria-label="Close Import"
                onClick={() => setImportOpen(false)}
              >
                ×
              </button>
            </div>
            <div class="import-toolbar">
              <div class="drawer-tab-group">
                {IMPORT_WINDOWS.map((w) => (
                  <button
                    type="button"
                    key={w.hours}
                    class={`drawer-tab${importHours === w.hours ? ' active' : ''}`}
                    onClick={() => void loadImportCandidates(w.hours)}
                  >
                    {w.label}
                  </button>
                ))}
              </div>
              <span class="header-meta">{visibleCandidates.length} found</span>
            </div>
            <div class="import-search-row">
              <input
                type="search"
                class="import-search"
                aria-label="Filter import sessions"
                placeholder="Filter by title, workspace, model, or preview…"
                value={importSearch}
                onInput={(e) => setImportSearch((e.target as HTMLInputElement).value)}
              />
            </div>
            <div class="drawer-body">
              {importLoading ? (
                <div class="empty-column">Scanning local sessions…</div>
              ) : importError ? (
                <div class="drawer-notice">{importError}</div>
              ) : visibleCandidates.length === 0 ? (
                <div class="empty-column">No matching sessions found.</div>
              ) : (
                <>
                  <div class="import-controls">
                    <button
                      type="button"
                      class="pill"
                      onClick={() => setSelectedImports(visibleCandidates.map((c) => c.id))}
                    >
                      Select All
                    </button>
                    <button
                      type="button"
                      class="pill"
                      onClick={() => setSelectedImports([])}
                    >
                      Select None
                    </button>
                  </div>
                  <div class="import-list">
                    {visibleCandidates.map((c) => {
                      const checked = selectedImports.includes(c.id);
                      return (
                        <label class="import-row" key={c.id}>
                          <input
                            type="checkbox"
                            checked={checked}
                            onChange={() => setSelectedImports((prev) => toggleValue(prev, c.id))}
                          />
                          <div class="import-info">
                            <div class="import-title">{c.title}</div>
                            {c.preview && <div class="import-preview">{c.preview}</div>}
                            <div class="card-meta-row">
                              <span class="badge badge-harness" data-harness={c.harness}>
                                {c.harness}
                              </span>
                              {c.workspace_name && (
                                <>
                                  <span class="meta-sep">·</span>
                                  <span class="badge badge-workspace">{c.workspace_name}</span>
                                </>
                              )}
                              {Boolean(c.turn_count) && (
                                <>
                                  <span class="meta-sep">·</span>
                                  <span class="badge badge-workspace">{c.turn_count} turns</span>
                                </>
                              )}
                              {c.model && (
                                <>
                                  <span class="meta-sep">·</span>
                                  <span class="badge badge-workspace">{c.model}</span>
                                </>
                              )}
                              <span class="meta-sep">·</span>
                              <span class="badge badge-state" data-state={c.state}>
                                {STATE_LABELS[c.state]}
                              </span>
                              <span class="meta-sep">·</span>
                              <span class="header-meta">{formatElapsed(c.last_activity_at, nowMs)} ago</span>
                            </div>
                          </div>
                        </label>
                      );
                    })}
                  </div>
                </>
              )}
            </div>
            <div class="drawer-footer">
              <button type="button" class="btn" onClick={() => setImportOpen(false)}>
                Cancel
              </button>
              <button
                type="button"
                class="btn btn-primary"
                disabled={selectedImports.length === 0}
                onClick={commitImport}
              >
                Import Selected ({selectedImports.length})
              </button>
            </div>
          </div>
        </div>
      )}
    </div>
  );
}
