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

	case "PreInvocation":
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
	StepIndex    int    `json:"step_index"`
	Source       string `json:"source"`
	Type         string `json:"type"`
	CreatedAt    string `json:"created_at"`
	Model        string `json:"model"`
	InputTokens  int64  `json:"input_tokens"`
	OutputTokens int64  `json:"output_tokens"`
	Content      string `json:"content"`
	ToolCalls    []struct {
		Name string         `json:"name"`
		Args map[string]any `json:"args"`
	} `json:"tool_calls"`
}

func (AntigravityAdapter) parseTranscript(transcriptPath string) (peek board.PeekTranscript, isTopLevel bool) {
	var (
		messages       []board.TranscriptMessage
		pendingTools   []string
		editedFiles    []string
		readFiles      []string
		allPaths       []string
		toolCounts     = make(map[string]int)
		model          string
		userTurns      int
		assistantTurns int
		toolCallCount  int
		inputTokens    int64
		outputTokens   int64
		initialPrompt  string
		lastAssistant  string
	)

	ok, note := streamJSONL(transcriptPath, func(line []byte) {
		var entry antigravityTranscriptLine
		if err := json.Unmarshal(line, &entry); err != nil {
			return
		}
		if entry.Model != "" {
			model = entry.Model
		}
		inputTokens += entry.InputTokens
		outputTokens += entry.OutputTokens

		switch entry.Type {
		case "USER_INPUT":
			// Subagent conversations start with SYSTEM_MESSAGE and have no USER_EXPLICIT input.
			if entry.Source == "USER_EXPLICIT" || entry.Source == "" {
				isTopLevel = true
			}
			text := cleanAntigravityUserInput(entry.Content)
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
				Timestamp: entry.CreatedAt,
			})

		case "PLANNER_RESPONSE":
			for _, tc := range entry.ToolCalls {
				if tc.Name == "" {
					continue
				}
				toolCounts[tc.Name]++
				toolCallCount++
				pendingTools = append(pendingTools, tc.Name)
				if p := unquoteArgPath(tc.Args["Path"]); p != "" {
					allPaths = append(allPaths, p)
					if tc.Name == "edit_file" || tc.Name == "write_file" {
						editedFiles = append(editedFiles, p)
					} else {
						readFiles = append(readFiles, p)
					}
				}
			}
			text := strings.TrimSpace(entry.Content)
			if text != "" {
				assistantTurns++
				lastAssistant = clipSnippet(text)
				messages = append(messages, board.TranscriptMessage{
					Role:      "assistant",
					Content:   text,
					Timestamp: entry.CreatedAt,
					Model:     entry.Model,
					Tools:     uniqueStrings(pendingTools),
				})
				pendingTools = nil
			}
		}
	})

	if !ok {
		return board.PeekTranscript{Available: false, Note: note}, false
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
		}, isTopLevel
	}

	capped, truncated := capMessages(messages, maxTrailMessages)
	ws := inferWorkspaceFromPaths(editedFiles)
	if ws == "" {
		ws = inferWorkspaceFromPaths(allPaths)
	}

	return board.PeekTranscript{
		Available:            true,
		InitialPrompt:        initialPrompt,
		LastAssistantMessage: lastAssistant,
		Model:                model,
		Workspace:            ws,
		UserTurns:            userTurns,
		AssistantTurns:       assistantTurns,
		ToolCallCount:        toolCallCount,
		InputTokens:          inputTokens,
		OutputTokens:         outputTokens,
		FilesTouched:         dedupeFiles(editedFiles, readFiles, maxFilesTouched),
		Tools:                topTools(toolCounts, maxTopTools),
		Messages:             capped,
		Truncated:            truncated,
	}, isTopLevel
}

func (a AntigravityAdapter) ReadPeek(transcriptPath string) (board.PeekTranscript, error) {
	peek, _ := a.parseTranscript(transcriptPath)
	return peek, nil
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
		if err != nil {
			continue
		}
		if !since.IsZero() && info.ModTime().Before(since) {
			continue
		}
		// Path shape: .../.gemini/antigravity/brain/<conversationID>/.system_generated/logs/transcript.jsonl
		convDir := filepath.Dir(filepath.Dir(filepath.Dir(path)))
		convID := filepath.Base(convDir)
		if convID == "" || convID == "." || convID == "brain" {
			continue
		}
		peek, isTopLevel := a.parseTranscript(path)
		// Filter out internal subagent conversations that never received a USER_EXPLICIT input.
		if !isTopLevel || !peek.Available {
			continue
		}
		out = append(out, newDiscoveredSession(
			board.HarnessAntigravity,
			convID,
			peek.Workspace,
			path,
			info.ModTime(),
			peek,
			"Antigravity session",
		))
	}
	return out, nil
}
