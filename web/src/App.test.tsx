import { render, screen, within, act } from '@testing-library/preact';
import { describe, expect, it } from 'vitest';
import { App } from './App';
import type { BoardEventHandlers, BoardTransport, Session } from './types';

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

function makeStubTransport(initial: Session[]) {
  let handlers: BoardEventHandlers | null = null;
  const transport: BoardTransport = {
    async listSessions() {
      return { sessions: initial };
    },
    subscribe(h) {
      handlers = h;
      return () => {
        handlers = null;
      };
    },
  };
  return {
    transport,
    emitUpsert(s: Session) {
      handlers?.onUpsert(s);
    },
  };
}

describe('Board UI — Ticket 01 Walking Skeleton', () => {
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
});
