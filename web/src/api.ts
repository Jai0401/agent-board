import type { BoardEventHandlers, BoardTransport, Session, SessionsResponse } from './types';

export function createHttpTransport(baseUrl = ''): BoardTransport {
  return {
    async listSessions(): Promise<SessionsResponse> {
      const res = await fetch(`${baseUrl}/api/sessions`);
      if (!res.ok) {
        throw new Error(`Failed to fetch sessions: ${res.status}`);
      }
      return res.json();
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
