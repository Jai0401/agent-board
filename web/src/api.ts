import type {
  BoardEventHandlers,
  BoardTransport,
  DiscoveredSession,
  FocusResult,
  MessageResult,
  PeekResponse,
  Session,
  SessionsResponse,
} from './types';

export function createHttpTransport(baseUrl = ''): BoardTransport {
  return {
    async listSessions(): Promise<SessionsResponse> {
      const res = await fetch(`${baseUrl}/api/sessions`);
      if (!res.ok) {
        throw new Error(`Failed to fetch sessions: ${res.status}`);
      }
      return res.json();
    },

    async peekSession(id: string): Promise<PeekResponse> {
      const res = await fetch(`${baseUrl}/api/sessions/${encodeURIComponent(id)}/peek`);
      if (!res.ok) {
        throw new Error(`Failed to load peek details: ${res.status}`);
      }
      return res.json();
    },

    async focusSession(id: string): Promise<FocusResult> {
      const res = await fetch(`${baseUrl}/api/sessions/${encodeURIComponent(id)}/focus`, {
        method: 'POST',
      });
      if (!res.ok) {
        throw new Error(`Failed to focus harness: ${res.status}`);
      }
      return res.json();
    },

    async sendMessage(id: string, message: string): Promise<MessageResult> {
      const res = await fetch(`${baseUrl}/api/sessions/${encodeURIComponent(id)}/message`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ message }),
      });
      if (!res.ok) {
        throw new Error(`Failed to send message: ${res.status}`);
      }
      return res.json();
    },

    async discoverImports(hours = 168): Promise<DiscoveredSession[]> {
      const res = await fetch(`${baseUrl}/api/import/discover?hours=${encodeURIComponent(String(hours))}`);
      if (!res.ok) {
        throw new Error(`Failed to discover sessions: ${res.status}`);
      }
      const data = (await res.json()) as { sessions?: DiscoveredSession[] };
      return data.sessions ?? [];
    },

    async importSessions(sessions: DiscoveredSession[]): Promise<Session[]> {
      const res = await fetch(`${baseUrl}/api/import`, {
        method: 'POST',
        headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ sessions }),
      });
      if (!res.ok) {
        throw new Error(`Failed to import sessions: ${res.status}`);
      }
      const data = (await res.json()) as { imported?: Session[] };
      return data.imported ?? [];
    },

    async ackSession(id: string): Promise<Session> {
      const res = await fetch(`${baseUrl}/api/sessions/${encodeURIComponent(id)}/ack`, {
        method: 'POST',
      });
      if (!res.ok) {
        throw new Error(`Failed to acknowledge session: ${res.status}`);
      }
      return res.json();
    },

    async removeSession(id: string): Promise<void> {
      const res = await fetch(`${baseUrl}/api/sessions/${encodeURIComponent(id)}`, {
        method: 'DELETE',
      });
      if (!res.ok) {
        throw new Error(`Failed to remove session: ${res.status}`);
      }
    },

    async clearDone(): Promise<string[]> {
      const res = await fetch(`${baseUrl}/api/sessions/clear-done`, {
        method: 'POST',
      });
      if (!res.ok) {
        throw new Error(`Failed to clear done sessions: ${res.status}`);
      }
      const data = (await res.json()) as { ids?: string[] };
      return data.ids ?? [];
    },

    subscribe(handlers: BoardEventHandlers): () => void {
      const source = new EventSource(`${baseUrl}/api/events`);

      source.addEventListener('session_upserted', (e: MessageEvent) => {
        try {
          const session = JSON.parse(e.data) as Session;
          handlers.onUpsert(session);
        } catch {
          // Ignore malformed SSE payload
        }
      });

      source.addEventListener('session_removed', (e: MessageEvent) => {
        try {
          const data = JSON.parse(e.data) as { id: string };
          handlers.onRemove(data.id);
        } catch {
          // Ignore malformed SSE payload
        }
      });

      source.addEventListener('board_cleared', (e: MessageEvent) => {
        try {
          const data = JSON.parse(e.data) as { ids?: string[] };
          handlers.onClear(data.ids ?? []);
        } catch {
          // Ignore malformed SSE payload
        }
      });

      return () => source.close();
    },
  };
}
