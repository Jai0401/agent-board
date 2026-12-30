package board

import (
	"context"
	"time"
)

// Harness identifies an external AI coding tool or environment.
type Harness string

const (
	HarnessAntigravity Harness = "antigravity"
	HarnessClaude      Harness = "claude"
	HarnessOpenCode    Harness = "opencode"
	HarnessGeneric     Harness = "generic"
)

// AttentionState maps a Session to its Kanban Column on the Board.
type AttentionState string

const (
	StateNeedsInput  AttentionState = "needs_input"
	StateWorking     AttentionState = "working"
	StateNeedsReview AttentionState = "needs_review"
	StateDone        AttentionState = "done"
)

// SignalType is a canonical lifecycle event emitted by an Adapter or external Harness.
type SignalType string

const (
	SignalSessionStarted   SignalType = "session_started"
	SignalTurnStarted      SignalType = "turn_started"
	SignalToolStarted      SignalType = "tool_started"
	SignalToolFinished     SignalType = "tool_finished"
	SignalInputNeeded      SignalType = "input_needed"
	SignalSubagentStarted  SignalType = "subagent_started"
	SignalSubagentFinished SignalType = "subagent_finished"
	SignalTurnStopped      SignalType = "turn_stopped"
	SignalSessionEnded     SignalType = "session_ended"
)

// Signal is the canonical payload ingested by POST /api/signals.
type Signal struct {
	Type              SignalType `json:"type"`
	Harness           Harness    `json:"harness"`
	ExternalSessionID string     `json:"session_id"`
	ParentSessionID   string     `json:"parent_session_id,omitempty"`
	Workspace         string     `json:"workspace,omitempty"`
	Title             string     `json:"title,omitempty"`
	Preview           string     `json:"preview,omitempty"`
	ToolName          string     `json:"tool_name,omitempty"`
	StopReason        string     `json:"stop_reason,omitempty"`
	TranscriptPath    string     `json:"transcript_path,omitempty"`
	Model             string     `json:"model,omitempty"`
	ParentApp         string     `json:"parent_app,omitempty"`
	SubagentID        string     `json:"subagent_id,omitempty"`
	SubagentRole      string     `json:"subagent_role,omitempty"`
	Timestamp         *time.Time `json:"timestamp,omitempty"`
}

// Session is a single top-level conversation tracked as one Card on the Board.
type Session struct {
	ID                string         `json:"id"`
	Harness           Harness        `json:"harness"`
	ExternalSessionID string         `json:"external_session_id"`
	Workspace         string         `json:"workspace"`
	WorkspaceName     string         `json:"workspace_name"`
	Title             string         `json:"title"`
	State             AttentionState `json:"state"`
	Preview           string         `json:"preview"`
	ActiveTool        string         `json:"active_tool,omitempty"`
	ToolStartedAt     *time.Time     `json:"tool_started_at,omitempty"`
	TranscriptPath    string         `json:"transcript_path,omitempty"`
	Model             string         `json:"model,omitempty"`
	ParentApp         string         `json:"parent_app,omitempty"`
	ActiveSubagents   int            `json:"active_subagents"`
	TotalSubagents    int            `json:"total_subagents"`
	Stale             bool           `json:"stale"`
	StateChangedAt    time.Time      `json:"state_changed_at"`
	LastSignalAt      time.Time      `json:"last_signal_at"`
	AcknowledgedAt    *time.Time     `json:"acknowledged_at,omitempty"`
	CreatedAt         time.Time      `json:"created_at"`
}

// Subagent is a child execution rolled up into its parent Session's Card.
type Subagent struct {
	SessionID  string     `json:"session_id"`
	SubagentID string     `json:"subagent_id"`
	Role       string     `json:"role,omitempty"`
	Status     string     `json:"status"`
	StartedAt  time.Time  `json:"started_at"`
	FinishedAt *time.Time `json:"finished_at,omitempty"`
}

// ToolCount tracks how often a tool was invoked during a Session.
type ToolCount struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// TranscriptMessage represents one user or assistant message in a Session's chat trail.
type TranscriptMessage struct {
	Role      string   `json:"role"`
	Content   string   `json:"content"`
	Timestamp string   `json:"timestamp,omitempty"`
	Model     string   `json:"model,omitempty"`
	Tools     []string `json:"tools,omitempty"`
}

// PeekTranscript is lazily parsed from a Harness's on-disk transcript file.
type PeekTranscript struct {
	Available            bool                `json:"available"`
	InitialPrompt        string              `json:"initial_prompt,omitempty"`
	LastAssistantMessage string              `json:"last_assistant_message,omitempty"`
	Model                string              `json:"model,omitempty"`
	Workspace            string              `json:"workspace,omitempty"`
	UserTurns            int                 `json:"user_turns"`
	AssistantTurns       int                 `json:"assistant_turns"`
	ToolCallCount        int                 `json:"tool_call_count"`
	InputTokens          int64               `json:"input_tokens,omitempty"`
	OutputTokens         int64               `json:"output_tokens,omitempty"`
	FilesTouched         []string            `json:"files_touched,omitempty"`
	Tools                []ToolCount         `json:"tools,omitempty"`
	Messages             []TranscriptMessage `json:"messages,omitempty"`
	Truncated            bool                `json:"truncated,omitempty"`
	Note                 string              `json:"note,omitempty"`
}

// PeekResponse is returned by GET /api/sessions/{id}/peek.
type PeekResponse struct {
	Session    Session        `json:"session"`
	Subagents  []Subagent     `json:"subagents"`
	Transcript PeekTranscript `json:"transcript"`
}

// DiscoveredSession is a candidate Session found during on-demand Import scanning.
type DiscoveredSession struct {
	ID                string         `json:"id"`
	Harness           Harness        `json:"harness"`
	ExternalSessionID string         `json:"external_session_id"`
	Workspace         string         `json:"workspace"`
	WorkspaceName     string         `json:"workspace_name"`
	Title             string         `json:"title"`
	State             AttentionState `json:"state"`
	Preview           string         `json:"preview"`
	Model             string         `json:"model,omitempty"`
	TurnCount         int            `json:"turn_count"`
	TranscriptPath    string         `json:"transcript_path"`
	LastActivityAt    time.Time      `json:"last_activity_at"`
}

// FocusTarget carries Session hints passed to WindowFocuser.
type FocusTarget struct {
	Harness           Harness
	ParentApp         string
	ExternalSessionID string
	Workspace         string
	Title             string
}

// FocusResult reports whether the native Harness window could be focused.
type FocusResult struct {
	Focused        bool   `json:"focused"`
	TargetApp      string `json:"target_app,omitempty"`
	Copied         string `json:"copied,omitempty"`
	Note           string `json:"note,omitempty"`
	FallbackReason string `json:"fallback_reason,omitempty"`
}

// WindowFocuser activates the external Harness window for a Session.
type WindowFocuser interface {
	Focus(ctx context.Context, target FocusTarget) FocusResult
}

// MessageTarget carries Session metadata and the prompt text to send.
type MessageTarget struct {
	Harness           Harness
	ExternalSessionID string
	Workspace         string
	Message           string
}

// MessageResult reports how a direct message was dispatched.
type MessageResult struct {
	Sent           bool     `json:"sent"`
	Mode           string   `json:"mode,omitempty"`
	Note           string   `json:"note,omitempty"`
	FallbackReason string   `json:"fallback_reason,omitempty"`
	Session        *Session `json:"session,omitempty"`
}

// SessionMessenger dispatches follow-up prompts to a Harness via its documented interface.
type SessionMessenger interface {
	Send(ctx context.Context, target MessageTarget, onDone func(err error)) MessageResult
}

// Clock abstracts wall-clock time for deterministic stale/decay tests.
type Clock interface {
	Now() time.Time
}

// RealClock returns the system UTC time.
type RealClock struct{}

func (RealClock) Now() time.Time { return time.Now().UTC() }
