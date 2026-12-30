package store

import (
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	_ "modernc.org/sqlite"

	"github.com/jaimingodhani/agent-board/internal/board"
)

// SQLiteStore persists Session metadata and Subagent summaries locally.
type SQLiteStore struct {
	db *sql.DB
}

// Open initializes (and migrates) the SQLite database at path.
func Open(path string) (*SQLiteStore, error) {
	if path != ":memory:" {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return nil, fmt.Errorf("create db dir: %w", err)
		}
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, fmt.Errorf("open sqlite: %w", err)
	}
	db.SetMaxOpenConns(1)
	if _, err := db.Exec(`PRAGMA journal_mode=WAL; PRAGMA busy_timeout=5000; PRAGMA foreign_keys=ON;`); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("configure sqlite: %w", err)
	}
	s := &SQLiteStore{db: db}
	if err := s.migrate(); err != nil {
		_ = db.Close()
		return nil, err
	}
	return s, nil
}

func (s *SQLiteStore) Close() error {
	return s.db.Close()
}

func (s *SQLiteStore) migrate() error {
	const schema = `
CREATE TABLE IF NOT EXISTS sessions (
	id TEXT PRIMARY KEY,
	harness TEXT NOT NULL,
	external_session_id TEXT NOT NULL,
	workspace TEXT NOT NULL DEFAULT '',
	workspace_name TEXT NOT NULL DEFAULT '',
	title TEXT NOT NULL DEFAULT '',
	state TEXT NOT NULL,
	preview TEXT NOT NULL DEFAULT '',
	active_tool TEXT NOT NULL DEFAULT '',
	tool_started_at TEXT,
	transcript_path TEXT NOT NULL DEFAULT '',
	model TEXT NOT NULL DEFAULT '',
	parent_app TEXT NOT NULL DEFAULT '',
	stale INTEGER NOT NULL DEFAULT 0,
	state_changed_at TEXT NOT NULL,
	last_signal_at TEXT NOT NULL,
	acknowledged_at TEXT,
	created_at TEXT NOT NULL,
	UNIQUE (harness, external_session_id)
);

CREATE TABLE IF NOT EXISTS subagents (
	session_id TEXT NOT NULL,
	subagent_id TEXT NOT NULL,
	role TEXT NOT NULL DEFAULT '',
	status TEXT NOT NULL,
	started_at TEXT NOT NULL,
	finished_at TEXT,
	PRIMARY KEY (session_id, subagent_id),
	FOREIGN KEY (session_id) REFERENCES sessions(id) ON DELETE CASCADE
);
`
	if _, err := s.db.Exec(schema); err != nil {
		return fmt.Errorf("migrate schema: %w", err)
	}
	return nil
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

func formatTimePtr(t *time.Time) sql.NullString {
	if t == nil {
		return sql.NullString{}
	}
	return sql.NullString{String: formatTime(*t), Valid: true}
}

func parseTime(s string) time.Time {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		t, _ = time.Parse(time.RFC3339, s)
	}
	return t.UTC()
}

func parseTimePtr(ns sql.NullString) *time.Time {
	if !ns.Valid || ns.String == "" {
		return nil
	}
	t := parseTime(ns.String)
	return &t
}

func boolToInt(b bool) int {
	if b {
		return 1
	}
	return 0
}

// UpsertSession inserts or updates a Session record and returns it with current Subagent counts.
func (s *SQLiteStore) UpsertSession(sess board.Session) (board.Session, error) {
	_, err := s.db.Exec(`
INSERT INTO sessions (
	id, harness, external_session_id, workspace, workspace_name, title, state,
	preview, active_tool, tool_started_at, transcript_path, model, parent_app,
	stale, state_changed_at, last_signal_at, acknowledged_at, created_at
) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
ON CONFLICT(id) DO UPDATE SET
	workspace = excluded.workspace,
	workspace_name = excluded.workspace_name,
	title = excluded.title,
	state = excluded.state,
	preview = excluded.preview,
	active_tool = excluded.active_tool,
	tool_started_at = excluded.tool_started_at,
	transcript_path = excluded.transcript_path,
	model = excluded.model,
	parent_app = excluded.parent_app,
	stale = excluded.stale,
	state_changed_at = excluded.state_changed_at,
	last_signal_at = excluded.last_signal_at,
	acknowledged_at = excluded.acknowledged_at
`,
		sess.ID,
		string(sess.Harness),
		sess.ExternalSessionID,
		sess.Workspace,
		sess.WorkspaceName,
		sess.Title,
		string(sess.State),
		sess.Preview,
		sess.ActiveTool,
		formatTimePtr(sess.ToolStartedAt),
		sess.TranscriptPath,
		sess.Model,
		sess.ParentApp,
		boolToInt(sess.Stale),
		formatTime(sess.StateChangedAt),
		formatTime(sess.LastSignalAt),
		formatTimePtr(sess.AcknowledgedAt),
		formatTime(sess.CreatedAt),
	)
	if err != nil {
		return board.Session{}, fmt.Errorf("upsert session: %w", err)
	}
	active, total, err := s.CountSubagents(sess.ID)
	if err != nil {
		return board.Session{}, err
	}
	sess.ActiveSubagents = active
	sess.TotalSubagents = total
	return sess, nil
}

// GetSession returns a Session by ID, or nil if absent.
func (s *SQLiteStore) GetSession(id string) (*board.Session, error) {
	row := s.db.QueryRow(`
SELECT s.id, s.harness, s.external_session_id, s.workspace, s.workspace_name,
	s.title, s.state, s.preview, s.active_tool, s.tool_started_at,
	s.transcript_path, s.model, s.parent_app, s.stale,
	s.state_changed_at, s.last_signal_at, s.acknowledged_at, s.created_at,
	COALESCE(SUM(CASE WHEN sa.status = 'running' THEN 1 ELSE 0 END), 0),
	COUNT(sa.subagent_id)
FROM sessions s
LEFT JOIN subagents sa ON sa.session_id = s.id
WHERE s.id = ?
GROUP BY s.id
`, id)
	sess, err := scanSession(row)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return &sess, nil
}

// ListSessions returns all stored Sessions ordered by most recent state change.
func (s *SQLiteStore) ListSessions() ([]board.Session, error) {
	rows, err := s.db.Query(`
SELECT s.id, s.harness, s.external_session_id, s.workspace, s.workspace_name,
	s.title, s.state, s.preview, s.active_tool, s.tool_started_at,
	s.transcript_path, s.model, s.parent_app, s.stale,
	s.state_changed_at, s.last_signal_at, s.acknowledged_at, s.created_at,
	COALESCE(SUM(CASE WHEN sa.status = 'running' THEN 1 ELSE 0 END), 0),
	COUNT(sa.subagent_id)
FROM sessions s
LEFT JOIN subagents sa ON sa.session_id = s.id
GROUP BY s.id
ORDER BY s.state_changed_at DESC
`)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	defer rows.Close()

	out := make([]board.Session, 0)
	for rows.Next() {
		sess, err := scanSession(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sess)
	}
	return out, rows.Err()
}

type scanner interface {
	Scan(dest ...any) error
}

func scanSession(sc scanner) (board.Session, error) {
	var (
		sess             board.Session
		harness, state   string
		toolStarted      sql.NullString
		ackAt            sql.NullString
		staleInt         int
		stateChanged     string
		lastSignal       string
		createdAt        string
	)
	err := sc.Scan(
		&sess.ID, &harness, &sess.ExternalSessionID, &sess.Workspace, &sess.WorkspaceName,
		&sess.Title, &state, &sess.Preview, &sess.ActiveTool, &toolStarted,
		&sess.TranscriptPath, &sess.Model, &sess.ParentApp, &staleInt,
		&stateChanged, &lastSignal, &ackAt, &createdAt,
		&sess.ActiveSubagents, &sess.TotalSubagents,
	)
	if err != nil {
		return board.Session{}, err
	}
	sess.Harness = board.Harness(harness)
	sess.State = board.AttentionState(state)
	sess.Stale = staleInt != 0
	sess.ToolStartedAt = parseTimePtr(toolStarted)
	sess.AcknowledgedAt = parseTimePtr(ackAt)
	sess.StateChangedAt = parseTime(stateChanged)
	sess.LastSignalAt = parseTime(lastSignal)
	sess.CreatedAt = parseTime(createdAt)
	return sess, nil
}

// UpsertSubagent records a Subagent start or finish under an existing parent Session.
func (s *SQLiteStore) UpsertSubagent(sa board.Subagent) error {
	_, err := s.db.Exec(`
INSERT INTO subagents (session_id, subagent_id, role, status, started_at, finished_at)
VALUES (?, ?, ?, ?, ?, ?)
ON CONFLICT(session_id, subagent_id) DO UPDATE SET
	role = CASE WHEN excluded.role != '' THEN excluded.role ELSE subagents.role END,
	status = excluded.status,
	finished_at = COALESCE(excluded.finished_at, subagents.finished_at)
`,
		sa.SessionID, sa.SubagentID, sa.Role, sa.Status, formatTime(sa.StartedAt), formatTimePtr(sa.FinishedAt),
	)
	if err != nil {
		return fmt.Errorf("upsert subagent: %w", err)
	}
	return nil
}

// CountSubagents returns (active, total) subagent counts for a Session.
func (s *SQLiteStore) CountSubagents(sessionID string) (int, int, error) {
	var active, total int
	err := s.db.QueryRow(`
SELECT COALESCE(SUM(CASE WHEN status = 'running' THEN 1 ELSE 0 END), 0), COUNT(*)
FROM subagents
WHERE session_id = ?
`, sessionID).Scan(&active, &total)
	if err != nil {
		return 0, 0, fmt.Errorf("count subagents: %w", err)
	}
	return active, total, nil
}

// ListSubagents returns all Subagents recorded for a Session ordered by start time.
func (s *SQLiteStore) ListSubagents(sessionID string) ([]board.Subagent, error) {
	rows, err := s.db.Query(`
SELECT session_id, subagent_id, role, status, started_at, finished_at
FROM subagents
WHERE session_id = ?
ORDER BY started_at ASC
`, sessionID)
	if err != nil {
		return nil, fmt.Errorf("list subagents: %w", err)
	}
	defer rows.Close()

	out := make([]board.Subagent, 0)
	for rows.Next() {
		var (
			sa         board.Subagent
			startedAt  string
			finishedAt sql.NullString
		)
		if err := rows.Scan(&sa.SessionID, &sa.SubagentID, &sa.Role, &sa.Status, &startedAt, &finishedAt); err != nil {
			return nil, err
		}
		sa.StartedAt = parseTime(startedAt)
		sa.FinishedAt = parseTimePtr(finishedAt)
		out = append(out, sa)
	}
	return out, rows.Err()
}

// DeleteSession deletes a Session and its cascaded Subagents from local storage.
func (s *SQLiteStore) DeleteSession(id string) (bool, error) {
	res, err := s.db.Exec(`DELETE FROM sessions WHERE id = ?`, id)
	if err != nil {
		return false, fmt.Errorf("delete session: %w", err)
	}
	n, _ := res.RowsAffected()
	return n > 0, nil
}

// DeleteDoneSessions removes all Done Sessions and returns their IDs.
func (s *SQLiteStore) DeleteDoneSessions() ([]string, error) {
	rows, err := s.db.Query(`SELECT id FROM sessions WHERE state = ?`, string(board.StateDone))
	if err != nil {
		return nil, fmt.Errorf("query done sessions: %w", err)
	}
	var ids []string
	for rows.Next() {
		var id string
		if err := rows.Scan(&id); err != nil {
			_ = rows.Close()
			return nil, err
		}
		ids = append(ids, id)
	}
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}
	if _, err := s.db.Exec(`DELETE FROM sessions WHERE state = ?`, string(board.StateDone)); err != nil {
		return nil, fmt.Errorf("delete done sessions: %w", err)
	}
	return ids, nil
}
