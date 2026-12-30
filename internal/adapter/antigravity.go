package adapter

import (
	"encoding/json"
	"strings"
	"time"

	"github.com/jaimingodhani/agent-board/internal/board"
)

// AntigravityAdapter translates Antigravity hooks.json payloads and transcripts.
type AntigravityAdapter struct{}

func (AntigravityAdapter) Name() board.Harness {
	return board.HarnessAntigravity
}

type antigravityHookPayload struct {
	ConversationID    string   `json:"conversationId"`
	WorkspacePaths    []string `json:"workspacePaths"`
	TranscriptPath    string   `json:"transcriptPath"`
	ModelName         string   `json:"modelName"`
	LastUserInput     string   `json:"lastUserInput"`
	HookEventName     string   `json:"hookEventName"`
	CWD               string   `json:"cwd"`
	TerminationReason string   `json:"terminationReason"`
	Error             string   `json:"error"`
	ToolCall          *struct {
		Name string `json:"name"`
	} `json:"toolCall"`
}

func (AntigravityAdapter) TranslateHook(raw []byte, _ HookEnv) ([]board.Signal, error) {
	var p antigravityHookPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	sessionID := strings.TrimSpace(p.ConversationID)
	if sessionID == "" {
		return nil, nil
	}

	workspace := strings.TrimSpace(p.CWD)
	if len(p.WorkspacePaths) > 0 && strings.TrimSpace(p.WorkspacePaths[0]) != "" {
		workspace = strings.TrimSpace(p.WorkspacePaths[0])
	}

	base := board.Signal{
		Harness:           board.HarnessAntigravity,
		ExternalSessionID: sessionID,
		Workspace:         workspace,
		TranscriptPath:    strings.TrimSpace(p.TranscriptPath),
		Model:             strings.TrimSpace(p.ModelName),
		Title:             board.TruncateRunes(p.LastUserInput, board.MaxTitleRunes),
	}

	switch p.HookEventName {
	case "SessionStart":
		base.Type = board.SignalSessionStarted
		return []board.Signal{base}, nil

	case "PreInvocation", "PostInvocation":
		base.Type = board.SignalTurnStarted
		if strings.TrimSpace(p.LastUserInput) != "" {
			base.Preview = board.TruncateRunes(p.LastUserInput, board.MaxPreviewRunes)
		}
		return []board.Signal{base}, nil

	case "PreToolUse":
		toolName := ""
		if p.ToolCall != nil {
			toolName = strings.TrimSpace(p.ToolCall.Name)
		}
		base.ToolName = toolName
		if toolName == "ask_question" {
			base.Type = board.SignalInputNeeded
			base.Preview = "Waiting for answer"
		} else {
			base.Type = board.SignalToolStarted
		}
		return []board.Signal{base}, nil

	case "PostToolUse":
		base.Type = board.SignalToolFinished
		if p.ToolCall != nil {
			base.ToolName = strings.TrimSpace(p.ToolCall.Name)
		}
		return []board.Signal{base}, nil

	case "Stop":
		base.Type = board.SignalTurnStopped
		base.StopReason = strings.TrimSpace(p.TerminationReason)
		if strings.EqualFold(base.StopReason, "ERROR") && strings.TrimSpace(p.Error) != "" {
			base.Preview = board.TruncateRunes(p.Error, board.MaxPreviewRunes)
		}
		return []board.Signal{base}, nil

	default:
		return nil, nil
	}
}

func (AntigravityAdapter) ReadPeek(_ string) (board.PeekTranscript, error) {
	return board.PeekTranscript{Available: false, Note: "Peek reader not yet enabled"}, nil
}

func (AntigravityAdapter) DiscoverRecent(_ string, _ time.Time) ([]board.DiscoveredSession, error) {
	return nil, nil
}
