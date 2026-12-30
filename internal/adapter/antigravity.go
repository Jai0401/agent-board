package adapter

import (
	"encoding/json"
	"os"
	"path/filepath"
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

func cleanAntigravityUserInput(raw string) string {
	s := raw
	if start := strings.Index(s, "<USER_REQUEST>"); start >= 0 {
		s = s[start+len("<USER_REQUEST>"):]
		if end := strings.Index(s, "</USER_REQUEST>"); end >= 0 {
			s = s[:end]
		}
	} else if meta := strings.Index(s, "<ADDITIONAL_METADATA>"); meta >= 0 {
		s = s[:meta]
	}
	return strings.TrimSpace(s)
}

type antigravityTranscriptLine struct {
	Type    string `json:"type"`
	Content string `json:"content"`
}

func (AntigravityAdapter) ReadPeek(transcriptPath string) (board.PeekTranscript, error) {
	headLines, tailLines, ok, note := readBoundedJSONL(transcriptPath, peekHeadBytes, peekTailBytes)
	if !ok {
		return board.PeekTranscript{Available: false, Note: note}, nil
	}

	var initialPrompt string
	for _, line := range headLines {
		var entry antigravityTranscriptLine
		if err := json.Unmarshal([]byte(line), &entry); err != nil {
			continue
		}
		if entry.Type == "USER_INPUT" && strings.TrimSpace(entry.Content) != "" {
			initialPrompt = clipSnippet(cleanAntigravityUserInput(entry.Content))
			if initialPrompt != "" {
				break
			}
		}
	}

	var lastAssistant string
	for i := len(tailLines) - 1; i >= 0; i-- {
		var entry antigravityTranscriptLine
		if err := json.Unmarshal([]byte(tailLines[i]), &entry); err != nil {
			continue
		}
		if entry.Type == "PLANNER_RESPONSE" && strings.TrimSpace(entry.Content) != "" {
			lastAssistant = clipSnippet(entry.Content)
			if lastAssistant != "" {
				break
			}
		}
	}

	if initialPrompt == "" && lastAssistant == "" {
		return board.PeekTranscript{
			Available: false,
			Note:      "No readable prompt or response found in transcript.",
		}, nil
	}
	return board.PeekTranscript{
		Available:            true,
		InitialPrompt:        initialPrompt,
		LastAssistantMessage: lastAssistant,
	}, nil
}

func (a AntigravityAdapter) DiscoverRecent(homeDir string, since time.Time) ([]board.DiscoveredSession, error) {
	pattern := filepath.Join(homeDir, ".gemini", "antigravity", "brain", "*", ".system_generated", "logs", "transcript.jsonl")
	matches, err := filepath.Glob(pattern)
	if err != nil {
		return nil, err
	}
	out := make([]board.DiscoveredSession, 0)
	for _, path := range matches {
		info, err := os.Stat(path)
		if err != nil || info.ModTime().Before(since) {
			continue
		}
		// Path shape: .../.gemini/antigravity/brain/<conversationID>/.system_generated/logs/transcript.jsonl
		convDir := filepath.Dir(filepath.Dir(filepath.Dir(path)))
		convID := filepath.Base(convDir)
		if convID == "" || convID == "." || convID == "brain" {
			continue
		}
		peek, _ := a.ReadPeek(path)
		title := board.TruncateRunes(peek.InitialPrompt, board.MaxTitleRunes)
		if title == "" {
			title = "Antigravity session"
		}
		preview := board.TruncateRunes(peek.LastAssistantMessage, board.MaxPreviewRunes)
		if preview == "" {
			preview = board.TruncateRunes(peek.InitialPrompt, board.MaxPreviewRunes)
		}
		state := board.StateDone
		if peek.LastAssistantMessage != "" && time.Since(info.ModTime()) <= 24*time.Hour {
			state = board.StateNeedsReview
		}
		out = append(out, board.DiscoveredSession{
			ID:                board.SessionID(board.HarnessAntigravity, convID),
			Harness:           board.HarnessAntigravity,
			ExternalSessionID: convID,
			Title:             title,
			State:             state,
			Preview:           preview,
			TranscriptPath:    path,
			LastActivityAt:    info.ModTime().UTC(),
		})
	}
	return out, nil
}
