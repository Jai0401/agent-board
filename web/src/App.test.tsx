import { render, screen, within, act, fireEvent, waitFor } from '@testing-library/preact';
import { describe, expect, it, vi } from 'vitest';
import { App } from './App';
import type {
  BoardEventHandlers,
  BoardTransport,
  DiscoveredSession,
  FocusResult,
  MessageResult,
  PeekResponse,
  Session,
} from './types';

function makeSession(overrides: Partial<Session>): Session {
  const now = new Date().toISOString();
  return {
    id: 'antigravity:s1',
    harness: 'antigravity',
    external_session_id: 's1',
    workspace: '/tmp/alpha',
    workspace_name: 'alpha',
    title: 'Fix auth bug',
    state: 'working',
    preview: 'Running checks',
    active_subagents: 0,
    total_subagents: 0,
    stale: false,
    state_changed_at: now,
    last_signal_at: now,
    created_at: now,
    ...overrides,
  };
}

function makeStubTransport(
  initial: Session[],
  peekMap: Record<string, PeekResponse> = {},
  focusResult: FocusResult = { focused: true, target_app: 'Antigravity' },
  discovered: DiscoveredSession[] = [],
) {
  let handlers: BoardEventHandlers | null = null;
  const peekSession = vi.fn(async (id: string) => {
    if (peekMap[id]) return peekMap[id];
    const found = initial.find((s) => s.id === id) ?? makeSession({ id });
    return {
      session: found,
      subagents: [],
      transcript: { available: false, note: 'No transcript found.' },
    };
  });
  const focusSession = vi.fn(async (_id: string) => focusResult);
  const sendMessage = vi.fn(async (id: string, msg: string): Promise<MessageResult> => {
    const found = initial.find((s) => s.id === id) ?? makeSession({ id });
    return {
      sent: true,
      mode: 'resume_cli',
      note: 'Sent follow-up turn to Claude Code session.',
      session: { ...found, state: 'working', preview: msg },
    };
  });
  const discoverImports = vi.fn(async () => discovered);
  const importSessions = vi.fn(async (items: DiscoveredSession[]) =>
    items.map((c) =>
      makeSession({
        id: c.id,
        harness: c.harness,
        external_session_id: c.external_session_id,
        workspace: c.workspace,
        workspace_name: c.workspace_name,
        title: c.title,
        state: c.state,
        preview: c.preview,
      }),
    ),
  );
  const ackSession = vi.fn(async (id: string) => {
    const found = initial.find((s) => s.id === id) ?? makeSession({ id });
    return { ...found, state: 'done' as const, acknowledged_at: new Date().toISOString() };
  });
  const removeSession = vi.fn(async (_id: string) => {});
  const clearDone = vi.fn(async () => ['antigravity:s1']);

  const transport: BoardTransport = {
    async listSessions() {
      return { sessions: initial };
    },
    peekSession,
    focusSession,
    sendMessage,
    discoverImports,
    importSessions,
    ackSession,
    removeSession,
    clearDone,
    subscribe(h) {
      handlers = h;
      return () => {
        handlers = null;
      };
    },
  };
  return {
    transport,
    peekSession,
    focusSession,
    sendMessage,
    discoverImports,
    importSessions,
    ackSession,
    removeSession,
    clearDone,
    emitUpsert(s: Session) {
      handlers?.onUpsert(s);
    },
  };
}

describe('Board UI — Ticket 01 & 02', () => {
  it('renders 4 columns, 5-field cards, subagent badge, and moves cards live via SSE', async () => {
    const working = makeSession({
      id: 'antigravity:s1',
      title: 'Fix login race',
      active_tool: 'run_command',
      tool_started_at: new Date(Date.now() - 12_000).toISOString(),
      active_subagents: 1,
      total_subagents: 2,
    });
    const stub = makeStubTransport([working]);

    render(<App transport={stub.transport} />);

    const workingCol = await screen.findByRole('region', { name: 'Working' });
    expect(within(workingCol).getByText('Fix login race')).toBeTruthy();
    expect(within(workingCol).getByText('antigravity')).toBeTruthy();
    expect(within(workingCol).getByText('alpha')).toBeTruthy();
    expect(within(workingCol).getByText(/run_command/)).toBeTruthy();
    expect(within(workingCol).getByText('1/2 sub')).toBeTruthy();
    expect(screen.getByTestId('count-working').textContent).toBe('1');
    expect(screen.getByTestId('count-needs_review').textContent).toBe('0');

    // Live SSE transition: Working -> Needs Review
    act(() => {
      stub.emitUpsert({
        ...working,
        state: 'needs_review',
        active_tool: undefined,
        preview: 'All tests passed',
      });
    });

    const reviewCol = screen.getByRole('region', { name: 'Needs Review' });
    expect(within(reviewCol).getByText('Fix login race')).toBeTruthy();
    expect(within(reviewCol).getByText('All tests passed')).toBeTruthy();
    expect(screen.getByTestId('count-working').textContent).toBe('0');
    expect(screen.getByTestId('count-needs_review').textContent).toBe('1');
  });

  it('acknowledges Needs Review card, removes card, clears done, and shows stale badge', async () => {
    const review = makeSession({ id: 'antigravity:s1', title: 'Review auth', state: 'needs_review' });
    const staleDone = makeSession({ id: 'claude:s2', harness: 'claude', title: 'Old crash', state: 'done', stale: true });
    const stub = makeStubTransport([review, staleDone]);

    render(<App transport={stub.transport} />);
    await screen.findByText('Review auth');
    expect(screen.getByText('stale')).toBeTruthy();

    fireEvent.click(screen.getByRole('button', { name: 'Acknowledge Review auth' }));
    await waitFor(() => {
      expect(stub.ackSession).toHaveBeenCalledWith('antigravity:s1');
      expect(screen.getByTestId('count-done').textContent).toBe('2');
    });

    fireEvent.click(screen.getByRole('button', { name: 'Remove Old crash' }));
    await waitFor(() => {
      expect(stub.removeSession).toHaveBeenCalledWith('claude:s2');
      expect(screen.queryByText('Old crash')).toBeNull();
    });

    fireEvent.click(screen.getByRole('button', { name: 'Clear Done' }));
    await waitFor(() => {
      expect(stub.clearDone).toHaveBeenCalled();
      expect(screen.getByTestId('count-done').textContent).toBe('0');
    });
  });

  it('filters by workspace and harness pills, updates tab title, favicon dot, and opt-in notifications', async () => {
    window.localStorage.clear();
    const notifySpy = vi.fn();
    const requestPermission = vi.fn(async () => 'granted' as NotificationPermission);
    class FakeNotification {
      static permission: NotificationPermission = 'default';
      static requestPermission = async () => {
        const res = await requestPermission();
        FakeNotification.permission = res;
        return res;
      };
      constructor(title: string, opts?: NotificationOptions) {
        notifySpy(title, opts);
      }
    }
    vi.stubGlobal('Notification', FakeNotification);

    const s1 = makeSession({
      id: 'antigravity:a1',
      harness: 'antigravity',
      workspace_name: 'alpha',
      title: 'Alpha AG',
      state: 'working',
    });
    const s2 = makeSession({
      id: 'claude:b1',
      harness: 'claude',
      workspace_name: 'beta',
      title: 'Beta CC',
      state: 'needs_review',
    });
    const stub = makeStubTransport([s1, s2]);

    render(<App transport={stub.transport} />);
    await screen.findByText('Alpha AG');

    // Title reflects 1 needs_review; favicon has no Needs Input dot yet
    await waitFor(() => {
      expect(document.title).toBe('(1) Agent Board');
    });
    const icon = document.querySelector<HTMLLinkElement>('link[rel="icon"]');
    expect(icon?.href).not.toContain('f59e0b');

    // Composable filters
    const filterBar = screen.getByRole('region', { name: 'Filters' });
    fireEvent.click(within(filterBar).getByRole('button', { name: 'alpha' }));
    expect(screen.queryByText('Beta CC')).toBeNull();
    expect(screen.getByTestId('count-working').textContent).toBe('1');
    expect(screen.getByTestId('count-needs_review').textContent).toBe('0');

    fireEvent.click(within(filterBar).getByRole('button', { name: 'claude' }));
    expect(screen.queryByText('Alpha AG')).toBeNull();
    expect(screen.getByTestId('count-working').textContent).toBe('0');

    fireEvent.click(within(filterBar).getByRole('button', { name: 'Reset' }));
    expect(screen.getByText('Beta CC')).toBeTruthy();

    // Opt in to notifications (defaults to Needs Input only)
    fireEvent.click(screen.getByRole('button', { name: 'Alerts: Off' }));
    await waitFor(() => {
      expect(requestPermission).toHaveBeenCalledTimes(1);
      expect(screen.getByRole('button', { name: 'Alerts: On' })).toBeTruthy();
    });

    // Needs Review does not fire notification by default
    act(() => {
      stub.emitUpsert({ ...s1, state: 'needs_review' });
    });
    expect(notifySpy).not.toHaveBeenCalled();
    await waitFor(() => {
      expect(document.title).toBe('(2) Agent Board');
    });

    // Needs Input fires notification and adds favicon attention dot
    act(() => {
      stub.emitUpsert({ ...s1, state: 'needs_input', preview: 'Need decision' });
    });
    expect(notifySpy).toHaveBeenCalledWith('Needs Input: Alpha AG', { body: 'Need decision' });
    await waitFor(() => {
      expect(document.querySelector<HTMLLinkElement>('link[rel="icon"]')?.href).toContain('f59e0b');
    });

    vi.unstubAllGlobals();
  });

  it('opens read-only peek drawer without acknowledging, copies fields, and removes from board', async () => {
    const writeText = vi.fn(async () => {});
    Object.defineProperty(navigator, 'clipboard', {
      value: { writeText },
      configurable: true,
    });

    const review = makeSession({
      id: 'antigravity:peek-1',
      external_session_id: 'peek-1',
      workspace: '/Users/dev/project-x',
      workspace_name: 'project-x',
      title: 'Add caching',
      state: 'needs_review',
    });
    const stub = makeStubTransport([review], {
      'antigravity:peek-1': {
        session: review,
        subagents: [
          {
            session_id: review.id,
            subagent_id: 'sub-1',
            role: 'research',
            status: 'finished',
            started_at: new Date().toISOString(),
          },
        ],
        transcript: {
          available: true,
          initial_prompt: 'Please add Redis caching',
          last_assistant_message: 'Implemented cache wrapper with tests.',
          model: 'gemini-neon-high',
          user_turns: 2,
          tool_call_count: 3,
          input_tokens: 1200,
          output_tokens: 300,
          files_touched: ['/Users/dev/project-x/cache.go'],
          tools: [{ name: 'edit_file', count: 2 }, { name: 'run_command', count: 1 }],
          messages: [
            { role: 'user', content: 'Please add Redis caching', timestamp: '2026-12-30T10:00:00Z' },
            { role: 'assistant', content: 'Implemented cache wrapper with tests.', timestamp: '2026-12-30T10:01:00Z', model: 'gemini-neon-high', tools: ['edit_file', 'run_command'] },
          ],
        },
      },
    });

    render(<App transport={stub.transport} />);
    const cardTitle = await screen.findByText('Add caching');
    fireEvent.click(cardTitle);

    const dialog = await screen.findByRole('dialog', { name: 'Session Peek' });
    expect(stub.peekSession).toHaveBeenCalledWith('antigravity:peek-1');
    expect(stub.ackSession).not.toHaveBeenCalled();
    expect(within(dialog).queryByLabelText('Message text')).toBeNull();
    expect(within(dialog).getByText(/no external API to reply inside an existing conversation/i)).toBeTruthy();
    expect(await within(dialog).findByText('Please add Redis caching')).toBeTruthy();
    expect(within(dialog).getByText('Implemented cache wrapper with tests.')).toBeTruthy();
    expect(within(dialog).getByText('/Users/dev/project-x/cache.go')).toBeTruthy();
    expect(within(dialog).getByText('1.5k')).toBeTruthy();
    expect(within(dialog).getByText('research')).toBeTruthy();

    // Switch to History tab and inspect full chat history trail
    fireEvent.click(within(dialog).getByRole('tab', { name: 'History (2)' }));
    expect(within(dialog).getByText('2 messages')).toBeTruthy();
    expect(within(dialog).getByText(/edit_file/)).toBeTruthy();

    // Switch back to Overview for Copy buttons
    fireEvent.click(within(dialog).getByRole('tab', { name: 'Overview' }));
    const copyButtons = within(dialog).getAllByRole('button', { name: 'Copy' });
    fireEvent.click(copyButtons[copyButtons.length - 2]);
    expect(writeText).toHaveBeenCalledWith('/Users/dev/project-x');
    fireEvent.click(copyButtons[copyButtons.length - 1]);
    expect(writeText).toHaveBeenCalledWith('peek-1');

    fireEvent.click(within(dialog).getByRole('button', { name: 'Remove from Board' }));
    await waitFor(() => {
      expect(stub.removeSession).toHaveBeenCalledWith('antigravity:peek-1');
      expect(screen.queryByRole('dialog', { name: 'Session Peek' })).toBeNull();
    });
  });

  it('triggers Jump-to-Harness from card and shows fallback feedback when unavailable', async () => {
    const cc = makeSession({ id: 'claude:jump-1', harness: 'claude', title: 'Jump target' });
    const stub = makeStubTransport([cc], {}, {
      focused: false,
      fallback_reason: 'No originating terminal recorded — copy the Workspace path or Session ID.',
    });

    render(<App transport={stub.transport} />);
    const jumpBtn = await screen.findByRole('button', { name: 'Open Jump target in Harness' });
    fireEvent.click(jumpBtn);

    await waitFor(() => {
      expect(stub.focusSession).toHaveBeenCalledWith('claude:jump-1');
      expect(screen.getByRole('status').textContent).toContain('copy the Workspace path or Session ID');
    });
    // Clicking jump must not open peek drawer
    expect(screen.queryByRole('dialog', { name: 'Session Peek' })).toBeNull();
  });

  it('opens Import picker, selects subset, and imports cards onto the Board', async () => {
    const c1: DiscoveredSession = {
      id: 'antigravity:d1',
      harness: 'antigravity',
      external_session_id: 'd1',
      workspace: '',
      workspace_name: '',
      title: 'Recovered AG session',
      state: 'needs_review',
      preview: 'Ready to inspect',
      transcript_path: '/tmp/d1.jsonl',
      last_activity_at: new Date().toISOString(),
    };
    const c2: DiscoveredSession = {
      id: 'claude:d2',
      harness: 'claude',
      external_session_id: 'd2',
      workspace: '/repo/api',
      workspace_name: 'api',
      title: 'Recovered CC session',
      state: 'done',
      preview: 'Done',
      transcript_path: '/tmp/d2.jsonl',
      last_activity_at: new Date().toISOString(),
    };
    const stub = makeStubTransport([], {}, { focused: true }, [c1, c2]);

    render(<App transport={stub.transport} />);
    fireEvent.click(await screen.findByRole('button', { name: 'Import' }));

    const dialog = await screen.findByRole('dialog', { name: 'Import Sessions' });
    expect(stub.discoverImports).toHaveBeenCalledTimes(1);
    const firstOption = await within(dialog).findByText('Recovered AG session');
    fireEvent.click(firstOption);

    fireEvent.click(within(dialog).getByRole('button', { name: 'Import Selected (1)' }));
    await waitFor(() => {
      expect(stub.importSessions).toHaveBeenCalledWith([c1]);
      expect(screen.queryByRole('dialog', { name: 'Import Sessions' })).toBeNull();
      expect(screen.getByText('Recovered AG session')).toBeTruthy();
      expect(screen.queryByText('Recovered CC session')).toBeNull();
    });
  });

  it('sends a follow-up message from Peek Drawer, clears input, and updates state', async () => {
    const cc = makeSession({
      id: 'claude:msg-1',
      harness: 'claude',
      title: 'Fix auth',
      state: 'needs_review',
    });
    const stub = makeStubTransport([cc]);

    render(<App transport={stub.transport} />);
    fireEvent.click(await screen.findByText('Fix auth'));

    const dialog = await screen.findByRole('dialog', { name: 'Session Peek' });
    const textarea = within(dialog).getByLabelText('Message text') as HTMLTextAreaElement;
    fireEvent.input(textarea, { target: { value: 'Add unit tests' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Send' }));

    await waitFor(() => {
      expect(stub.sendMessage).toHaveBeenCalledWith('claude:msg-1', 'Add unit tests');
      expect(textarea.value).toBe('');
      expect(within(dialog).getByText('Sent follow-up turn to Claude Code session.')).toBeTruthy();
      expect(screen.getByTestId('count-working').textContent).toBe('1');
    });
  });

  it('shows inline opencode reply composer in Peek Drawer', async () => {
    const oc = makeSession({
      id: 'opencode:oc-1',
      harness: 'opencode',
      title: 'Add physics',
      state: 'needs_review',
    });
    const stub = makeStubTransport([oc]);

    render(<App transport={stub.transport} />);
    fireEvent.click(await screen.findByText('Add physics'));

    const dialog = await screen.findByRole('dialog', { name: 'Session Peek' });
    expect(within(dialog).getByText('Reply to OpenCode Session')).toBeTruthy();
    expect(within(dialog).getByText('Runs opencode run --session <id>')).toBeTruthy();
    const textarea = within(dialog).getByLabelText('Message text') as HTMLTextAreaElement;
    fireEvent.input(textarea, { target: { value: 'Add pause key' } });
    fireEvent.click(within(dialog).getByRole('button', { name: 'Send' }));

    await waitFor(() => {
      expect(stub.sendMessage).toHaveBeenCalledWith('opencode:oc-1', 'Add pause key');
    });
  });
});
