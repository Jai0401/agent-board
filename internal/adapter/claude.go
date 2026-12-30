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
	Timestamp   string `json:"timestamp"`
	Message     struct {
		Role    string          `json:"role"`
		Model   string          `json:"model"`
		Content json.RawMessage `json:"content"`
		Usage   *struct {
			InputTokens  int64 `json:"input_tokens"`
			OutputTokens int64 `json:"output_tokens"`
		} `json:"usage"`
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

func extractClaudeTools(raw json.RawMessage) (tools []string, editedFiles, readFiles []string) {
	trimmed := strings.TrimSpace(string(raw))
	if !strings.HasPrefix(trimmed, "[") {
		return nil, nil, nil
	}
	var blocks []struct {
		Type  string         `json:"type"`
		Name  string         `json:"name"`
		Input map[string]any `json:"input"`
	}
	if err := json.Unmarshal(raw, &blocks); err != nil {
		return nil, nil, nil
	}
	for _, b := range blocks {
		if b.Type != "tool_use" || b.Name == "" {
			continue
		}
		tools = append(tools, b.Name)
		if p := unquoteArgPath(b.Input["file_path"]); p != "" {
			switch b.Name {
			case "Edit", "Write", "MultiEdit":
				editedFiles = append(editedFiles, p)
			default:
				readFiles = append(readFiles, p)
			}
		}
	}
	return tools, editedFiles, readFiles
}

func (ClaudeAdapter) parseTranscript(transcriptPath string) (peek board.PeekTranscript, sessionID string) {
	var (
		messages       []board.TranscriptMessage
		pendingTools   []string
		editedFiles    []string
		readFiles      []string
		toolCounts     = make(map[string]int)
		model          string
		workspace      string
		userTurns      int
		assistantTurns int
		toolCallCount  int
		inputTokens    int64
		outputTokens   int64
		initialPrompt  string
		lastAssistant  string
	)

	ok, note := streamJSONL(transcriptPath, func(line []byte) {
		var entry claudeTranscriptLine
		if err := json.Unmarshal(line, &entry); err != nil {
			return
		}
		if sessionID == "" && strings.TrimSpace(entry.SessionID) != "" {
			sessionID = strings.TrimSpace(entry.SessionID)
		}
		if workspace == "" && strings.TrimSpace(entry.CWD) != "" {
			workspace = strings.TrimSpace(entry.CWD)
		}
		if entry.IsSidechain {
			return
		}
		if entry.Message.Model != "" {
			model = entry.Message.Model
		}
		if entry.Message.Usage != nil {
			inputTokens += entry.Message.Usage.InputTokens
			outputTokens += entry.Message.Usage.OutputTokens
		}

		switch entry.Type {
		case "user":
			text := extractClaudeText(entry.Message.Content, true)
			if text == "" {
				return
			}
			userTurns++
			if initialPrompt == "" {
				initialPrompt = clipSnippet(text)
			}
			pendingTools = nil
			messages = append(messages, board.TranscriptMessage{
				Role:      "user",
				Content:   text,
				Timestamp: entry.Timestamp,
			})

		case "assistant":
			tools, edited, read := extractClaudeTools(entry.Message.Content)
			for _, t := range tools {
				toolCounts[t]++
				toolCallCount++
				pendingTools = append(pendingTools, t)
			}
			editedFiles = append(editedFiles, edited...)
			readFiles = append(readFiles, read...)

			text := extractClaudeText(entry.Message.Content, false)
			if text != "" {
				assistantTurns++
				lastAssistant = clipSnippet(text)
				messages = append(messages, board.TranscriptMessage{
					Role:      "assistant",
					Content:   text,
					Timestamp: entry.Timestamp,
					Model:     entry.Message.Model,
					Tools:     uniqueStrings(pendingTools),
				})
				pendingTools = nil
			}
		}
	})

	if !ok {
		return board.PeekTranscript{Available: false, Note: note}, sessionID
	}

	if len(pendingTools) > 0 {
		messages = append(messages, board.TranscriptMessage{
			Role:    "assistant",
			Content: "Ran tools.",
			Model:   model,
			Tools:   uniqueStrings(pendingTools),
		})
	}

	if initialPrompt == "" && lastAssistant == "" && len(messages) == 0 {
		return board.PeekTranscript{
			Available: false,
			Note:      "No readable prompt or response found in transcript.",
		}, sessionID
	}

	capped, truncated := capMessages(messages, maxTrailMessages)
	if workspace == "" {
		workspace = inferWorkspaceFromPaths(editedFiles)
	}

	return board.PeekTranscript{
		Available:            true,
		InitialPrompt:        initialPrompt,
		LastAssistantMessage: lastAssistant,
		Model:                model,
		Workspace:            workspace,
		UserTurns:            userTurns,
		AssistantTurns:       assistantTurns,
		ToolCallCount:        toolCallCount,
		InputTokens:          inputTokens,
		OutputTokens:         outputTokens,
		FilesTouched:         dedupeFiles(editedFiles, readFiles, maxFilesTouched),
		Tools:                topTools(toolCounts, maxTopTools),
		Messages:             capped,
		Truncated:            truncated,
	}, sessionID
}

func (c ClaudeAdapter) ReadPeek(transcriptPath string) (board.PeekTranscript, error) {
	peek, _ := c.parseTranscript(transcriptPath)
	return peek, nil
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
		if err != nil {
			continue
		}
		if !since.IsZero() && info.ModTime().Before(since) {
			continue
		}
		peek, sessionID := c.parseTranscript(path)
		if !peek.Available {
			continue
		}
		if sessionID == "" {
			sessionID = strings.TrimSuffix(filepath.Base(path), ".jsonl")
		}
		out = append(out, newDiscoveredSession(
			board.HarnessClaude,
			sessionID,
			peek.Workspace,
			path,
			info.ModTime(),
			peek,
			"Claude Code session",
		))
	}
	return out, nil
}
