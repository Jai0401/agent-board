package adapter

import (
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/jaimingodhani/agent-board/internal/board"
)

// OpenCodeAdapter bridges OpenCode plugin lifecycle events and its local SQLite session store.
type OpenCodeAdapter struct{}

func (OpenCodeAdapter) Name() board.Harness {
	return board.HarnessOpenCode
}

type openCodeHookPayload struct {
	Event          string `json:"event"`
	Type           string `json:"type"`
	SessionID      string `json:"session_id"`
	SessionIDAlt   string `json:"sessionID"`
	ParentID       string `json:"parent_id"`
	ParentIDAlt    string `json:"parentID"`
	Directory      string `json:"directory"`
	CWD            string `json:"cwd"`
	Title          string `json:"title"`
	Tool           string `json:"tool"`
	Status         string `json:"status"`
	Error          string `json:"error"`
	Model          string `json:"model"`
	Prompt         string `json:"prompt"`
	Message        string `json:"message"`
	TranscriptPath string `json:"transcript_path"`
}

func firstNonEmpty(values ...string) string {
	for _, v := range values {
		if t := strings.TrimSpace(v); t != "" {
			return t
		}
	}
	return ""
}

func (OpenCodeAdapter) TranslateHook(raw []byte, env HookEnv) ([]board.Signal, error) {
	var p openCodeHookPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	event := strings.ToLower(firstNonEmpty(p.Event, p.Type))
	sessionID := firstNonEmpty(p.SessionID, p.SessionIDAlt)
	if event == "" || sessionID == "" {
		return nil, nil
	}
	parentID := firstNonEmpty(p.ParentID, p.ParentIDAlt)
	workspace := firstNonEmpty(p.Directory, p.CWD)
	title := board.TruncateRunes(firstNonEmpty(p.Title, p.Prompt), board.MaxTitleRunes)

	base := board.Signal{
		Harness:           board.HarnessOpenCode,
		ExternalSessionID: sessionID,
		Workspace:         workspace,
		TranscriptPath:    strings.TrimSpace(p.TranscriptPath),
		Model:             strings.TrimSpace(p.Model),
		Title:             title,
		ParentApp:         mapTermProgramToApp(env.TermProgram),
	}

	switch event {
	case "session.created":
		if parentID != "" {
			base.Type = board.SignalSubagentStarted
			base.ExternalSessionID = parentID
			base.ParentSessionID = parentID
			base.SubagentID = sessionID
			base.SubagentRole = title
			return []board.Signal{base}, nil
		}
		base.Type = board.SignalSessionStarted
		return []board.Signal{base}, nil

	case "session.status":
		status := strings.ToLower(strings.TrimSpace(p.Status))
		switch status {
		case "busy", "working", "running", "retry":
			base.Type = board.SignalTurnStarted
			return []board.Signal{base}, nil
		case "idle":
			base.Type = board.SignalTurnStopped
			base.StopReason = "NO_TOOL_CALL"
			return []board.Signal{base}, nil
		default:
			return nil, nil
		}

	case "user.message":
		base.Type = board.SignalTurnStarted
		if msg := firstNonEmpty(p.Prompt, p.Message); msg != "" {
			base.Preview = board.TruncateRunes(msg, board.MaxPreviewRunes)
		}
		return []board.Signal{base}, nil

	case "tool.execute.before":
		base.Type = board.SignalToolStarted
		base.ToolName = strings.TrimSpace(p.Tool)
		return []board.Signal{base}, nil

	case "tool.execute.after":
		base.Type = board.SignalToolFinished
		base.ToolName = strings.TrimSpace(p.Tool)
		return []board.Signal{base}, nil

	case "permission.asked", "permission.updated":
		base.Type = board.SignalInputNeeded
		base.Preview = board.TruncateRunes(firstNonEmpty(p.Message, p.Tool, "Permission required"), board.MaxPreviewRunes)
		return []board.Signal{base}, nil

	case "session.error":
		base.Type = board.SignalInputNeeded
		base.Preview = board.TruncateRunes(firstNonEmpty(p.Error, p.Message, "Session error"), board.MaxPreviewRunes)
		return []board.Signal{base}, nil

	case "session.idle":
		if parentID != "" {
			base.Type = board.SignalSubagentFinished
			base.ExternalSessionID = parentID
			base.ParentSessionID = parentID
			base.SubagentID = sessionID
			return []board.Signal{base}, nil
		}
		base.Type = board.SignalTurnStopped
		base.StopReason = "NO_TOOL_CALL"
		return []board.Signal{base}, nil

	case "session.deleted", "session.archived":
		base.Type = board.SignalSessionEnded
		return []board.Signal{base}, nil

	default:
		return nil, nil
	}
}

func parseOpenCodeModel(raw string) string {
	s := strings.TrimSpace(raw)
	if s == "" {
		return ""
	}
	if strings.HasPrefix(s, "{") {
		var obj struct {
			ID         string `json:"id"`
			ModelID    string `json:"modelID"`
			ProviderID string `json:"providerID"`
		}
		if json.Unmarshal([]byte(s), &obj) == nil {
			if t := firstNonEmpty(obj.ID, obj.ModelID); t != "" {
				return t
			}
		}
	}
	return s
}

func openOpenCodeReadOnly(dbPath string) (*sql.DB, error) {
	dsn := "file:" + dbPath + "?mode=ro&_pragma=busy_timeout(2000)"
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	return db, nil
}

func splitOpenCodeRef(ref string) (dbPath, sessionID string, ok bool) {
	idx := strings.LastIndex(ref, "#")
	if idx <= 0 || idx+1 >= len(ref) {
		return "", "", false
	}
	return strings.TrimSpace(ref[:idx]), strings.TrimSpace(ref[idx+1:]), true
}

type openCodeMessageData struct {
	Role    string `json:"role"`
	ModelID string `json:"modelID"`
	Model   *struct {
		ProviderID string `json:"providerID"`
		ModelID    string `json:"modelID"`
	} `json:"model"`
	Path *struct {
		CWD string `json:"cwd"`
	} `json:"path"`
	Tokens *struct {
		Input  int64 `json:"input"`
		Output int64 `json:"output"`
	} `json:"tokens"`
}

type openCodePartData struct {
	Type  string `json:"type"`
	Text  string `json:"text"`
	Tool  string `json:"tool"`
	State *struct {
		Input map[string]any `json:"input"`
	} `json:"state"`
}

func (OpenCodeAdapter) ReadPeek(transcriptPath string) (board.PeekTranscript, error) {
	dbPath, sessionID, ok := splitOpenCodeRef(transcriptPath)
	if !ok {
		return board.PeekTranscript{Available: false, Note: "No OpenCode database reference recorded for this Session."}, nil
	}
	if _, err := os.Stat(dbPath); err != nil {
		return board.PeekTranscript{Available: false, Note: "OpenCode database file is missing or unreadable."}, nil
	}
	db, err := openOpenCodeReadOnly(dbPath)
	if err != nil {
		return board.PeekTranscript{Available: false, Note: "Unable to open OpenCode database read-only."}, nil
	}
	defer db.Close()

	var (
		directory    string
		title        string
		sessModel    sql.NullString
		sessTokensIn int64
		sessTokensOut int64
	)
	err = db.QueryRow(
		`SELECT directory, title, model, COALESCE(tokens_input, 0), COALESCE(tokens_output, 0) FROM session WHERE id = ?`,
		sessionID,
	).Scan(&directory, &title, &sessModel, &sessTokensIn, &sessTokensOut)
	if err != nil {
		return board.PeekTranscript{Available: false, Note: "OpenCode session not found in database."}, nil
	}

	type msgRec struct {
		id          string
		timeCreated int64
		role        string
		model       string
		texts       []string
		tools       []string
	}
	msgRows, err := db.Query(
		`SELECT id, time_created, data FROM message WHERE session_id = ? ORDER BY time_created ASC, id ASC`,
		sessionID,
	)
	if err != nil {
		return board.PeekTranscript{Available: false, Note: "Unable to read OpenCode messages."}, nil
	}
	defer msgRows.Close()

	var (
		msgs       []*msgRec
		msgByID    = make(map[string]*msgRec)
		model      = parseOpenCodeModel(sessModel.String)
		workspace  = strings.TrimSpace(directory)
		tokensIn   int64
		tokensOut  int64
	)
	for msgRows.Next() {
		var (
			id          string
			timeCreated int64
			rawData     string
		)
		if err := msgRows.Scan(&id, &timeCreated, &rawData); err != nil {
			continue
		}
		var md openCodeMessageData
		if err := json.Unmarshal([]byte(rawData), &md); err != nil {
			continue
		}
		mModel := strings.TrimSpace(md.ModelID)
		if mModel == "" && md.Model != nil {
			mModel = strings.TrimSpace(md.Model.ModelID)
		}
		if mModel != "" {
			model = mModel
		}
		if workspace == "" && md.Path != nil && strings.TrimSpace(md.Path.CWD) != "" {
			workspace = strings.TrimSpace(md.Path.CWD)
		}
		if md.Tokens != nil {
			tokensIn += md.Tokens.Input
			tokensOut += md.Tokens.Output
		}
		rec := &msgRec{
			id:          id,
			timeCreated: timeCreated,
			role:        strings.ToLower(strings.TrimSpace(md.Role)),
			model:       mModel,
		}
		msgs = append(msgs, rec)
		msgByID[id] = rec
	}
	_ = msgRows.Close()

	if tokensIn == 0 && sessTokensIn > 0 {
		tokensIn = sessTokensIn
	}
	if tokensOut == 0 && sessTokensOut > 0 {
		tokensOut = sessTokensOut
	}

	toolCounts := make(map[string]int)
	var (
		toolCallCount int
		editedFiles   []string
		readFiles     []string
	)
	partRows, err := db.Query(
		`SELECT message_id, data FROM part WHERE session_id = ? ORDER BY time_created ASC, id ASC`,
		sessionID,
	)
	if err == nil {
		for partRows.Next() {
			var (
				msgID   string
				rawData string
			)
			if err := partRows.Scan(&msgID, &rawData); err != nil {
				continue
			}
			rec := msgByID[msgID]
			if rec == nil {
				continue
			}
			var pd openCodePartData
			if err := json.Unmarshal([]byte(rawData), &pd); err != nil {
				continue
			}
			switch pd.Type {
			case "text":
				if t := strings.TrimSpace(pd.Text); t != "" {
					rec.texts = append(rec.texts, t)
				}
			case "tool":
				if t := strings.TrimSpace(pd.Tool); t != "" {
					toolCounts[t]++
					toolCallCount++
					rec.tools = append(rec.tools, t)
					if pd.State != nil && pd.State.Input != nil {
						fp := firstNonEmpty(
							unquoteArgPath(pd.State.Input["filePath"]),
							unquoteArgPath(pd.State.Input["file_path"]),
							unquoteArgPath(pd.State.Input["path"]),
						)
						if fp != "" {
							switch strings.ToLower(t) {
							case "edit", "write", "patch", "multiedit":
								editedFiles = append(editedFiles, fp)
							default:
								readFiles = append(readFiles, fp)
							}
						}
					}
				}
			}
		}
		_ = partRows.Close()
	}

	var (
		trail          []board.TranscriptMessage
		userTurns      int
		assistantTurns int
		initialPrompt  string
		lastAssistant  string
	)
	for _, rec := range msgs {
		content := strings.TrimSpace(strings.Join(rec.texts, "\n\n"))
		tools := uniqueStrings(rec.tools)
		if content == "" && len(tools) == 0 {
			continue
		}
		ts := time.UnixMilli(rec.timeCreated).UTC().Format(time.RFC3339)
		if rec.role == "user" {
			if content == "" {
				continue
			}
			userTurns++
			if initialPrompt == "" {
				initialPrompt = clipSnippet(content)
			}
			trail = append(trail, board.TranscriptMessage{
				Role:      "user",
				Content:   content,
				Timestamp: ts,
			})
		} else if rec.role == "assistant" {
			if content != "" {
				assistantTurns++
				lastAssistant = clipSnippet(content)
			} else {
				content = "Ran tools."
			}
			trail = append(trail, board.TranscriptMessage{
				Role:      "assistant",
				Content:   content,
				Timestamp: ts,
				Model:     rec.model,
				Tools:     tools,
			})
		}
	}

	if initialPrompt == "" && strings.TrimSpace(title) != "" {
		initialPrompt = clipSnippet(title)
	}
	if len(trail) == 0 && initialPrompt == "" {
		return board.PeekTranscript{
			Available: false,
			Note:      "No readable messages found for this OpenCode session.",
		}, nil
	}

	capped, truncated := capMessages(trail, maxTrailMessages)
	return board.PeekTranscript{
		Available:            true,
		InitialPrompt:        initialPrompt,
		LastAssistantMessage: lastAssistant,
		Model:                model,
		Workspace:            workspace,
		UserTurns:            userTurns,
		AssistantTurns:       assistantTurns,
		ToolCallCount:        toolCallCount,
		InputTokens:          tokensIn,
		OutputTokens:         tokensOut,
		FilesTouched:         dedupeFiles(editedFiles, readFiles, maxFilesTouched),
		Tools:                topTools(toolCounts, maxTopTools),
		Messages:             capped,
		Truncated:            truncated,
	}, nil
}

func (OpenCodeAdapter) DiscoverRecent(homeDir string, since time.Time) ([]board.DiscoveredSession, error) {
	dbPath := filepath.Join(homeDir, ".local", "share", "opencode", "opencode.db")
	if _, err := os.Stat(dbPath); err != nil {
		return nil, nil
	}
	db, err := openOpenCodeReadOnly(dbPath)
	if err != nil {
		return nil, err
	}
	defer db.Close()

	var (
		rows *sql.Rows
	)
	const baseSelect = `
SELECT id, title, directory, model, time_updated
FROM session
WHERE (parent_id IS NULL OR parent_id = '')
  AND time_archived IS NULL`
	if !since.IsZero() {
		rows, err = db.Query(baseSelect+` AND time_updated >= ? ORDER BY time_updated DESC LIMIT 100`, since.UnixMilli())
	} else {
		rows, err = db.Query(baseSelect + ` ORDER BY time_updated DESC LIMIT 100`)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()

	type rawSess struct {
		id          string
		title       string
		directory   string
		model       string
		timeUpdated int64
	}
	var list []rawSess
	for rows.Next() {
		var (
			r     rawSess
			model sql.NullString
		)
		if err := rows.Scan(&r.id, &r.title, &r.directory, &model, &r.timeUpdated); err != nil {
			continue
		}
		r.model = parseOpenCodeModel(model.String)
		list = append(list, r)
	}
	_ = rows.Close()

	out := make([]board.DiscoveredSession, 0, len(list))
	for _, r := range list {
		var turnCount int
		_ = db.QueryRow(
			`SELECT COUNT(*) FROM message WHERE session_id = ? AND json_extract(data, '$.role') = 'user'`,
			r.id,
		).Scan(&turnCount)

		var lastText string
		var lastPartJSON string
		if err := db.QueryRow(
			`SELECT data FROM part WHERE session_id = ? AND json_extract(data, '$.type') = 'text' ORDER BY time_created DESC LIMIT 1`,
			r.id,
		).Scan(&lastPartJSON); err == nil {
			var pd openCodePartData
			if json.Unmarshal([]byte(lastPartJSON), &pd) == nil {
				lastText = pd.Text
			}
		}

		model := r.model
		if model == "" {
			var msgData string
			if err := db.QueryRow(
				`SELECT data FROM message WHERE session_id = ? ORDER BY time_created DESC LIMIT 1`,
				r.id,
			).Scan(&msgData); err == nil {
				var md openCodeMessageData
				if json.Unmarshal([]byte(msgData), &md) == nil {
					if strings.TrimSpace(md.ModelID) != "" {
						model = strings.TrimSpace(md.ModelID)
					} else if md.Model != nil {
						model = strings.TrimSpace(md.Model.ModelID)
					}
				}
			}
		}

		modTime := time.UnixMilli(r.timeUpdated).UTC()
		title := board.TruncateRunes(r.title, board.MaxTitleRunes)
		if title == "" {
			title = "OpenCode session"
		}
		preview := board.TruncateRunes(lastText, board.MaxPreviewRunes)
		state := board.StateDone
		if preview != "" && time.Since(modTime) <= board.DoneVisibleFor {
			state = board.StateNeedsReview
		}
		out = append(out, board.DiscoveredSession{
			ID:                board.SessionID(board.HarnessOpenCode, r.id),
			Harness:           board.HarnessOpenCode,
			ExternalSessionID: r.id,
			Workspace:         r.directory,
			WorkspaceName:     board.DeriveWorkspaceName(r.directory),
			Title:             title,
			State:             state,
			Preview:           preview,
			Model:             model,
			TurnCount:         turnCount,
			TranscriptPath:    dbPath + "#" + r.id,
			LastActivityAt:    modTime,
		})
	}
	return out, nil
}
