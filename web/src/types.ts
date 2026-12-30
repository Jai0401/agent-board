export type AttentionState = 'needs_input' | 'working' | 'needs_review' | 'done';

export interface Session {
  id: string;
  harness: string;
  external_session_id: string;
  workspace: string;
  workspace_name: string;
  title: string;
  state: AttentionState;
  preview: string;
  active_tool?: string;
  tool_started_at?: string;
  transcript_path?: string;
  model?: string;
  parent_app?: string;
  active_subagents: number;
  total_subagents: number;
  stale: boolean;
  state_changed_at: string;
  last_signal_at: string;
  acknowledged_at?: string;
  created_at: string;
}

export interface SessionsResponse {
  sessions: Session[];
  workspaces?: string[];
  harnesses?: string[];
}

export interface Subagent {
  session_id: string;
  subagent_id: string;
  role?: string;
  status: string;
  started_at: string;
  finished_at?: string;
}

export interface ToolCount {
  name: string;
  count: number;
}

export interface TranscriptMessage {
  role: 'user' | 'assistant';
  content: string;
  timestamp?: string;
  model?: string;
  tools?: string[];
}

export interface PeekTranscript {
  available: boolean;
  initial_prompt?: string;
  last_assistant_message?: string;
  model?: string;
  workspace?: string;
  user_turns?: number;
  assistant_turns?: number;
  tool_call_count?: number;
  input_tokens?: number;
  output_tokens?: number;
  files_touched?: string[];
  tools?: ToolCount[];
  messages?: TranscriptMessage[];
  truncated?: boolean;
  note?: string;
}

export interface PeekResponse {
  session: Session;
  subagents: Subagent[];
  transcript: PeekTranscript;
}

export interface FocusResult {
  focused: boolean;
  target_app?: string;
  copied?: string;
  note?: string;
  fallback_reason?: string;
}

export interface MessageResult {
  sent: boolean;
  mode?: string;
  note?: string;
  fallback_reason?: string;
  session?: Session;
}

export interface DiscoveredSession {
  id: string;
  harness: string;
  external_session_id: string;
  workspace: string;
  workspace_name: string;
  title: string;
  state: AttentionState;
  preview: string;
  model?: string;
  turn_count?: number;
  transcript_path: string;
  last_activity_at: string;
}

export interface BoardEventHandlers {
  onUpsert: (session: Session) => void;
  onRemove: (id: string) => void;
  onClear: (ids: string[]) => void;
}

export interface BoardTransport {
  listSessions(): Promise<SessionsResponse>;
  peekSession(id: string): Promise<PeekResponse>;
  focusSession(id: string): Promise<FocusResult>;
  sendMessage(id: string, message: string): Promise<MessageResult>;
  discoverImports(hours?: number): Promise<DiscoveredSession[]>;
  importSessions(sessions: DiscoveredSession[]): Promise<Session[]>;
  ackSession(id: string): Promise<Session>;
  removeSession(id: string): Promise<void>;
  clearDone(): Promise<string[]>;
  subscribe(handlers: BoardEventHandlers): () => void;
}
