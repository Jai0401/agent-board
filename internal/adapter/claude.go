package adapter

import (
	"encoding/json"
	"os"
	"path/filepath"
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

type claudeTranscriptLine struct {
	Type        string `json:"type"`
	IsSidechain bool   `json:"isSidechain"`
	CWD         string `json:"cwd"`
	SessionID   string `json:"sessionId"`
	Message     struct {
		Role    string          `json:"role"`
		Content json.RawMessage `json:"content"`
	} `json:"message"`
}

func extractClaudeText(raw json.RawMessage, skipToolResults bool) string {
	trimmed := strings.TrimSpace(string(raw))
	if trimmed == "" || trimmed == "null" {
		return ""
	}
	if strings.HasPrefix(trimmed, `"`) {
		var s string
		if err := json.Unmarshal(raw, &s); err == nil {
			return strings.TrimSpace(s)
		}
		return ""
	}
	if strings.HasPrefix(trimmed, "[") {
		var blocks []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if err := json.Unmarshal(raw, &blocks); err != nil {
			return ""
		}
		var parts []string
		for _, b := range blocks {
			if skipToolResults && b.Type == "tool_result" {
				continue
			}
			if b.Type == "text" && strings.TrimSpace(b.Text) != "" {
				parts = append(parts, strings.TrimSpace(b.Text))
			}
		}
		return strings.Join(parts, "\n")
	}
	return ""
}

func (ClaudeAdapter) ReadPeek(transcriptPath string) (board.PeekTranscript, error) {
	headLines, tailLines, ok, note := readBoundedJSONL(transcriptPath, peekHeadBytes, peekTailBytes)
	if !ok {
		return board.PeekTranscript{Available: false, Note: note}, nil
	}

	var initialPrompt string
	for _, line := range headLines {
		var entry claudeTranscriptLine
		if err := json.Unmarshal([]byte(line), &entry); err != nil || entry.IsSidechain {
			continue
		}
		if entry.Type == "user" {
			text := extractClaudeText(entry.Message.Content, true)
			if text != "" {
				initialPrompt = clipSnippet(text)
				break
			}
		}
	}

	var lastAssistant string
	for i := len(tailLines) - 1; i >= 0; i-- {
		var entry claudeTranscriptLine
		if err := json.Unmarshal([]byte(tailLines[i]), &entry); err != nil || entry.IsSidechain {
			continue
		}
		if entry.Type == "assistant" {
			text := extractClaudeText(entry.Message.Content, false)
			if text != "" {
				lastAssistant = clipSnippet(text)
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

func (c ClaudeAdapter) DiscoverRecent(homeDir string, since time.Time) ([]board.DiscoveredSession, error) {
	pattern := filepath.Join(homeDir, ".claude", "projects", "*", "*.jsonl")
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
		headLines, _, ok, _ := readBoundedJSONL(path, peekHeadBytes, peekTailBytes)
		if !ok {
			continue
		}
		var sessionID, workspace string
		for _, line := range headLines {
			var entry claudeTranscriptLine
			if err := json.Unmarshal([]byte(line), &entry); err != nil {
				continue
			}
			if sessionID == "" && strings.TrimSpace(entry.SessionID) != "" {
				sessionID = strings.TrimSpace(entry.SessionID)
			}
			if workspace == "" && strings.TrimSpace(entry.CWD) != "" {
				workspace = strings.TrimSpace(entry.CWD)
			}
			if sessionID != "" && workspace != "" {
				break
			}
		}
		if sessionID == "" {
			sessionID = strings.TrimSuffix(filepath.Base(path), ".jsonl")
		}
		peek, _ := c.ReadPeek(path)
		title := board.TruncateRunes(peek.InitialPrompt, board.MaxTitleRunes)
		if title == "" {
			title = "Claude Code session"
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
			ID:                board.SessionID(board.HarnessClaude, sessionID),
			Harness:           board.HarnessClaude,
			ExternalSessionID: sessionID,
			Workspace:         workspace,
			WorkspaceName:     board.DeriveWorkspaceName(workspace),
			Title:             title,
			State:             state,
			Preview:           preview,
			TranscriptPath:    path,
			LastActivityAt:    info.ModTime().UTC(),
		})
	}
	return out, nil
}
