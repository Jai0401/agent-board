package adapter

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/jaimingodhani/agent-board/internal/board"
)

// ClaudeAdapter translates Claude Code lifecycle hook payloads and transcripts.
type ClaudeAdapter struct{}

func (ClaudeAdapter) Name() board.Harness {
	return board.HarnessClaude
}

type claudeHookPayload struct {
	SessionID        string `json:"session_id"`
	TranscriptPath   string `json:"transcript_path"`
	CWD              string `json:"cwd"`
	HookEventName    string `json:"hook_event_name"`
	Prompt           string `json:"prompt"`
	ToolName         string `json:"tool_name"`
	NotificationType string `json:"notification_type"`
	Message          string `json:"message"`
	AgentID          string `json:"agent_id"`
	AgentType        string `json:"agent_type"`
}

func mapTermProgramToApp(term string) string {
	switch strings.ToLower(strings.TrimSpace(term)) {
	case "ghostty":
		return "Ghostty"
	case "iterm.app", "iterm2", "iterm":
		return "iTerm"
	case "apple_terminal", "terminal":
		return "Terminal"
	case "vscode", "code":
		return "Visual Studio Code"
	case "wezterm":
		return "WezTerm"
	case "cmux":
		return "cmux"
	case "warp", "warpterminal":
		return "Warp"
	case "alacritty":
		return "Alacritty"
	case "kitty":
		return "kitty"
	case "cursor":
		return "Cursor"
	case "zed":
		return "Zed"
	default:
		return strings.TrimSpace(term)
	}
}

func (ClaudeAdapter) TranslateHook(raw []byte, env HookEnv) ([]board.Signal, error) {
	var p claudeHookPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	sessionID := strings.TrimSpace(p.SessionID)
	if sessionID == "" {
		return nil, nil
	}

	base := board.Signal{
		Harness:           board.HarnessClaude,
		ExternalSessionID: sessionID,
		Workspace:         strings.TrimSpace(p.CWD),
		TranscriptPath:    strings.TrimSpace(p.TranscriptPath),
		ParentApp:         mapTermProgramToApp(env.TermProgram),
	}

	switch p.HookEventName {
	case "SessionStart":
		base.Type = board.SignalSessionStarted
		return []board.Signal{base}, nil

	case "UserPromptSubmit":
		base.Type = board.SignalTurnStarted
		if strings.TrimSpace(p.Prompt) != "" {
			base.Title = board.TruncateRunes(p.Prompt, board.MaxTitleRunes)
			base.Preview = board.TruncateRunes(p.Prompt, board.MaxPreviewRunes)
		}
		return []board.Signal{base}, nil

	case "PreToolUse":
		base.Type = board.SignalToolStarted
		base.ToolName = strings.TrimSpace(p.ToolName)
		return []board.Signal{base}, nil

	case "PostToolUse":
		base.Type = board.SignalToolFinished
		base.ToolName = strings.TrimSpace(p.ToolName)
		return []board.Signal{base}, nil

	case "Notification":
		ntype := strings.ToLower(strings.TrimSpace(p.NotificationType))
		if ntype == "permission_prompt" || ntype == "elicitation_dialog" {
			base.Type = board.SignalInputNeeded
			if strings.TrimSpace(p.Message) != "" {
				base.Preview = board.TruncateRunes(p.Message, board.MaxPreviewRunes)
			} else {
				base.Preview = "Permission required"
			}
			return []board.Signal{base}, nil
		}
		return nil, nil

	case "SubagentStart":
		base.Type = board.SignalSubagentStarted
		base.ParentSessionID = sessionID
		base.SubagentID = strings.TrimSpace(p.AgentID)
		base.SubagentRole = strings.TrimSpace(p.AgentType)
		return []board.Signal{base}, nil

	case "SubagentStop":
		base.Type = board.SignalSubagentFinished
		base.ParentSessionID = sessionID
		base.SubagentID = strings.TrimSpace(p.AgentID)
		base.SubagentRole = strings.TrimSpace(p.AgentType)
		return []board.Signal{base}, nil

	case "Stop":
		base.Type = board.SignalTurnStopped
		base.StopReason = "NO_TOOL_CALL"
		return []board.Signal{base}, nil

	case "SessionEnd":
		base.Type = board.SignalSessionEnded
		return []board.Signal{base}, nil

	default:
		return nil, nil
	}
}

func (ClaudeAdapter) ReadPeek(_ string) (board.PeekTranscript, error) {
	return board.PeekTranscript{Available: false, Note: "Peek reader not yet enabled"}, nil
}

func (ClaudeAdapter) DiscoverRecent(_ string, _ time.Time) ([]board.DiscoveredSession, error) {
	return nil, nil
}
