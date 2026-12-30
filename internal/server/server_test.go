package server_test

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jaimingodhani/agent-board/internal/board"
	"github.com/jaimingodhani/agent-board/internal/server"
	"github.com/jaimingodhani/agent-board/internal/store"
)

type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock(t time.Time) *fakeClock {
	return &fakeClock{now: t.UTC()}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func newTestServer(t *testing.T, clock board.Clock) (*server.Server, *store.SQLiteStore, string) {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "board.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	srv := server.New(server.Config{
		Store: st,
		Clock: clock,
	})
	return srv, st, dbPath
}

func postSignal(t *testing.T, baseURL string, sig board.Signal) board.Session {
	t.Helper()
	body, err := json.Marshal(sig)
	if err != nil {
		t.Fatalf("marshal signal: %v", err)
	}
	resp, err := http.Post(baseURL+"/api/signals", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("POST /api/signals: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	var sess board.Session
	if err := json.NewDecoder(resp.Body).Decode(&sess); err != nil {
		t.Fatalf("decode session: %v", err)
	}
	return sess
}

func getSessions(t *testing.T, baseURL string) []board.Session {
	t.Helper()
	resp, err := http.Get(baseURL + "/api/sessions")
	if err != nil {
		t.Fatalf("GET /api/sessions: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200, got %d", resp.StatusCode)
	}
	var payload struct {
		Sessions []board.Session `json:"sessions"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatalf("decode sessions: %v", err)
	}
	return payload.Sessions
}

func TestTicket01_SignalLifecyclePersistenceAndStrictNeedsInput(t *testing.T) {
	t0 := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	clk := newFakeClock(t0)
	srv, st, dbPath := newTestServer(t, clk)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// session_started -> Working
	sess := postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalSessionStarted,
		Harness:           board.HarnessAntigravity,
		ExternalSessionID: "conv-1",
		Workspace:         "/tmp/repos/alpha",
		Title:             "Fix auth token refresh",
	})
	if sess.State != board.StateWorking {
		t.Fatalf("expected working, got %s", sess.State)
	}
	if sess.WorkspaceName != "alpha" {
		t.Fatalf("expected workspace_name alpha, got %q", sess.WorkspaceName)
	}

	// tool_started -> Working with active tool; staying silent 10 minutes must NOT promote to Needs Input (ADR 0002)
	clk.Advance(10 * time.Second)
	sess = postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalToolStarted,
		Harness:           board.HarnessAntigravity,
		ExternalSessionID: "conv-1",
		ToolName:          "run_command",
	})
	if sess.State != board.StateWorking || sess.ActiveTool != "run_command" || sess.ToolStartedAt == nil {
		t.Fatalf("expected working with run_command, got %+v", sess)
	}
	clk.Advance(10 * time.Minute)
	sessions := getSessions(t, ts.URL)
	if len(sessions) != 1 || sessions[0].State != board.StateWorking {
		t.Fatalf("expected 1 working session after 10m tool run, got %+v", sessions)
	}

	// tool_finished clears tool, remains Working
	sess = postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalToolFinished,
		Harness:           board.HarnessAntigravity,
		ExternalSessionID: "conv-1",
	})
	if sess.State != board.StateWorking || sess.ActiveTool != "" {
		t.Fatalf("expected working with cleared tool, got %+v", sess)
	}

	// input_needed -> Needs Input
	sess = postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalInputNeeded,
		Harness:           board.HarnessAntigravity,
		ExternalSessionID: "conv-1",
		Preview:           "Should I drop the legacy table?",
	})
	if sess.State != board.StateNeedsInput || sess.Preview != "Should I drop the legacy table?" {
		t.Fatalf("expected needs_input with preview, got %+v", sess)
	}

	// turn_stopped (normal) -> Needs Review
	sess = postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalTurnStopped,
		Harness:           board.HarnessAntigravity,
		ExternalSessionID: "conv-1",
		StopReason:        "NO_TOOL_CALL",
	})
	if sess.State != board.StateNeedsReview {
		t.Fatalf("expected needs_review, got %s", sess.State)
	}

	// Repeated turn on same session reuses Card (no duplicate)
	sess2 := postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalTurnStarted,
		Harness:           board.HarnessAntigravity,
		ExternalSessionID: "conv-1",
		Title:             "Follow-up cleanup",
	})
	if sess2.ID != sess.ID || sess2.State != board.StateWorking {
		t.Fatalf("expected same session %s in working, got %+v", sess.ID, sess2)
	}
	if all := getSessions(t, ts.URL); len(all) != 1 {
		t.Fatalf("expected 1 session, got %d", len(all))
	}

	// Stop ERROR -> Needs Input; Stop USER_CANCELED -> Done
	if errSess := postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalTurnStopped,
		Harness:           board.HarnessAntigravity,
		ExternalSessionID: "conv-1",
		StopReason:        "ERROR",
	}); errSess.State != board.StateNeedsInput {
		t.Fatalf("expected ERROR stop to enter needs_input, got %s", errSess.State)
	}
	if cancelSess := postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalTurnStopped,
		Harness:           board.HarnessAntigravity,
		ExternalSessionID: "conv-1",
		StopReason:        "USER_CANCELED",
	}); cancelSess.State != board.StateDone {
		t.Fatalf("expected USER_CANCELED stop to enter done, got %s", cancelSess.State)
	}

	// Persistence across daemon reopen
	_ = st.Close()
	reopened, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer reopened.Close()
	srv2 := server.New(server.Config{Store: reopened, Clock: clk})
	ts2 := httptest.NewServer(srv2.Handler())
	defer ts2.Close()
	afterRestart := getSessions(t, ts2.URL)
	if len(afterRestart) != 1 || afterRestart[0].ID != sess.ID {
		t.Fatalf("expected persisted session after restart, got %+v", afterRestart)
	}
}

func TestTicket01_SubagentRollupAndNoOrphans(t *testing.T) {
	clk := newFakeClock(time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC))
	srv, _, _ := newTestServer(t, clk)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// Orphan subagent without parent session creates no Card
	body, _ := json.Marshal(board.Signal{
		Type:              board.SignalSubagentStarted,
		Harness:           board.HarnessClaude,
		ExternalSessionID: "orphan",
		ParentSessionID:   "orphan",
		SubagentID:        "sub-0",
	})
	resp, err := http.Post(ts.URL+"/api/signals", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("post orphan subagent: %v", err)
	}
	resp.Body.Close()
	if all := getSessions(t, ts.URL); len(all) != 0 {
		t.Fatalf("expected no orphan cards, got %+v", all)
	}

	// Start parent session then two subagents
	postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalSessionStarted,
		Harness:           board.HarnessClaude,
		ExternalSessionID: "parent-1",
		Workspace:         "/tmp/repos/beta",
		Title:             "Refactor storage",
	})
	s1 := postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalSubagentStarted,
		Harness:           board.HarnessClaude,
		ExternalSessionID: "parent-1",
		SubagentID:        "sub-1",
		SubagentRole:      "research",
	})
	s2 := postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalSubagentStarted,
		Harness:           board.HarnessClaude,
		ExternalSessionID: "parent-1",
		SubagentID:        "sub-2",
		SubagentRole:      "tester",
	})
	if s1.ActiveSubagents != 1 || s2.ActiveSubagents != 2 || s2.TotalSubagents != 2 {
		t.Fatalf("expected active=2 total=2, got %+v", s2)
	}
	s3 := postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalSubagentFinished,
		Harness:           board.HarnessClaude,
		ExternalSessionID: "parent-1",
		SubagentID:        "sub-1",
	})
	if s3.ActiveSubagents != 1 || s3.TotalSubagents != 2 {
		t.Fatalf("expected active=1 total=2 after stop, got %+v", s3)
	}
	if all := getSessions(t, ts.URL); len(all) != 1 {
		t.Fatalf("expected exactly 1 card on board, got %d", len(all))
	}
}

func TestTicket01_SSEBroadcastsSessionUpserted(t *testing.T) {
	clk := newFakeClock(time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC))
	srv, _, _ := newTestServer(t, clk)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, ts.URL+"/api/events", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("GET /api/events: %v", err)
	}
	defer resp.Body.Close()

	eventCh := make(chan string, 1)
	go func() {
		sc := bufio.NewScanner(resp.Body)
		var buf strings.Builder
		for sc.Scan() {
			line := sc.Text()
			buf.WriteString(line + "\n")
			if line == "" && strings.Contains(buf.String(), "session_upserted") {
				eventCh <- buf.String()
				return
			}
			if line == "" {
				buf.Reset()
			}
		}
	}()

	// Small yield so subscription registers
	time.Sleep(25 * time.Millisecond)
	postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalSessionStarted,
		Harness:           board.HarnessGeneric,
		ExternalSessionID: "sse-1",
		Workspace:         "/tmp/repos/gamma",
		Title:             "Live SSE card",
	})

	select {
	case ev := <-eventCh:
		if !strings.Contains(ev, "generic:sse-1") {
			t.Fatalf("unexpected SSE payload: %s", ev)
		}
	case <-ctx.Done():
		t.Fatalf("timed out waiting for SSE session_upserted event")
	}
}

func TestTicket02_AckRemoveClearDoneRevivalAndStaleDecay(t *testing.T) {
	t0 := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	clk := newFakeClock(t0)
	srv, _, _ := newTestServer(t, clk)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// Create a Needs Review session and acknowledge it
	postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalSessionStarted,
		Harness:           board.HarnessAntigravity,
		ExternalSessionID: "ack-1",
		Title:             "Review PR",
	})
	postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalTurnStopped,
		Harness:           board.HarnessAntigravity,
		ExternalSessionID: "ack-1",
		StopReason:        "NO_TOOL_CALL",
	})
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/sessions/antigravity:ack-1/ack", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST ack: %v", err)
	}
	var acked board.Session
	_ = json.NewDecoder(resp.Body).Decode(&acked)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || acked.State != board.StateDone || acked.AcknowledgedAt == nil {
		t.Fatalf("expected acked done session, got status=%d %+v", resp.StatusCode, acked)
	}

	// Revive Done session via new active Signal
	revived := postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalTurnStarted,
		Harness:           board.HarnessAntigravity,
		ExternalSessionID: "ack-1",
		Preview:           "Follow up",
	})
	if revived.State != board.StateWorking || revived.Stale || revived.AcknowledgedAt != nil {
		t.Fatalf("expected revived working session, got %+v", revived)
	}

	// Remove session locally and verify revival works after removal
	delReq, _ := http.NewRequest(http.MethodDelete, ts.URL+"/api/sessions/antigravity:ack-1", nil)
	delResp, err := http.DefaultClient.Do(delReq)
	if err != nil {
		t.Fatalf("DELETE session: %v", err)
	}
	delResp.Body.Close()
	if delResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on delete, got %d", delResp.StatusCode)
	}
	if all := getSessions(t, ts.URL); len(all) != 0 {
		t.Fatalf("expected 0 sessions after delete, got %+v", all)
	}
	postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalTurnStarted,
		Harness:           board.HarnessAntigravity,
		ExternalSessionID: "ack-1",
	})
	if all := getSessions(t, ts.URL); len(all) != 1 || all[0].State != board.StateWorking {
		t.Fatalf("expected removed session revived into working, got %+v", all)
	}

	// Stale recovery after >30m silence in Working
	clk.Advance(31 * time.Minute)
	afterStale := getSessions(t, ts.URL)
	if len(afterStale) != 1 || afterStale[0].State != board.StateDone || !afterStale[0].Stale {
		t.Fatalf("expected stale done session after 31m, got %+v", afterStale)
	}

	// 24h Done auto-hide
	clk.Advance(24*time.Hour + time.Minute)
	if afterDecay := getSessions(t, ts.URL); len(afterDecay) != 0 {
		t.Fatalf("expected done session hidden after 24h, got %+v", afterDecay)
	}

	// Clear Done removes visible Done cards while keeping Working cards
	postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalSessionStarted,
		Harness:           board.HarnessClaude,
		ExternalSessionID: "keep-working",
	})
	postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalSessionStarted,
		Harness:           board.HarnessClaude,
		ExternalSessionID: "clear-me",
	})
	postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalSessionEnded,
		Harness:           board.HarnessClaude,
		ExternalSessionID: "clear-me",
	})
	clearReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/sessions/clear-done", nil)
	clearResp, err := http.DefaultClient.Do(clearReq)
	if err != nil {
		t.Fatalf("POST clear-done: %v", err)
	}
	clearResp.Body.Close()
	if clearResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on clear-done, got %d", clearResp.StatusCode)
	}
	remaining := getSessions(t, ts.URL)
	if len(remaining) != 1 || remaining[0].ID != "claude:keep-working" {
		t.Fatalf("expected only keep-working after clear-done, got %+v", remaining)
	}
}

func TestTicket03_ListSessionsReturnsDistinctWorkspacesAndHarnesses(t *testing.T) {
	clk := newFakeClock(time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC))
	srv, _, _ := newTestServer(t, clk)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalSessionStarted,
		Harness:           board.HarnessClaude,
		ExternalSessionID: "f1",
		Workspace:         "/tmp/repos/zeta",
	})
	postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalSessionStarted,
		Harness:           board.HarnessAntigravity,
		ExternalSessionID: "f2",
		Workspace:         "/tmp/repos/alpha",
	})
	postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalSessionStarted,
		Harness:           board.HarnessAntigravity,
		ExternalSessionID: "f3",
		Workspace:         "/tmp/repos/alpha",
	})

	resp, err := http.Get(ts.URL + "/api/sessions")
	if err != nil {
		t.Fatalf("GET /api/sessions: %v", err)
	}
	defer resp.Body.Close()
	var payload struct {
		Sessions   []board.Session `json:"sessions"`
		Workspaces []string        `json:"workspaces"`
		Harnesses  []string        `json:"harnesses"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(payload.Workspaces) != 2 || payload.Workspaces[0] != "alpha" || payload.Workspaces[1] != "zeta" {
		t.Fatalf("expected sorted workspaces [alpha zeta], got %v", payload.Workspaces)
	}
	if len(payload.Harnesses) != 2 || payload.Harnesses[0] != "antigravity" || payload.Harnesses[1] != "claude" {
		t.Fatalf("expected sorted harnesses [antigravity claude], got %v", payload.Harnesses)
	}
}

func TestTicket06_PeekLazyTranscriptsAndMissingFallback(t *testing.T) {
	clk := newFakeClock(time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC))
	srv, _, _ := newTestServer(t, clk)
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	dir := t.TempDir()

	// Antigravity transcript fixture
	agPath := filepath.Join(dir, "ag-transcript.jsonl")
	agContent := strings.Join([]string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","created_at":"2026-12-30T10:00:00Z","content":"<USER_REQUEST>\nBuild agent board\n</USER_REQUEST>\n<ADDITIONAL_METADATA>ignored</ADDITIONAL_METADATA>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","model":"gemini-neon-high","input_tokens":500,"output_tokens":80,"content":"Drafting spec now.","tool_calls":[{"name":"write_file","args":{"Path":"\"/Users/dev/workspace/agent-board/docs/SPEC.md\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","content":""}`,
		`{"step_index":3,"source":"MODEL","type":"PLANNER_RESPONSE","model":"gemini-neon-high","input_tokens":300,"output_tokens":60,"content":"All 9 tickets are ready."}`,
	}, "\n") + "\n"
	if err := os.WriteFile(agPath, []byte(agContent), 0o600); err != nil {
		t.Fatalf("write ag fixture: %v", err)
	}
	postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalSessionStarted,
		Harness:           board.HarnessAntigravity,
		ExternalSessionID: "p-ag",
		Workspace:         "/repo/board",
		TranscriptPath:    agPath,
	})
	resp, err := http.Get(ts.URL + "/api/sessions/antigravity:p-ag/peek")
	if err != nil {
		t.Fatalf("GET ag peek: %v", err)
	}
	var agPeek board.PeekResponse
	_ = json.NewDecoder(resp.Body).Decode(&agPeek)
	resp.Body.Close()
	if !agPeek.Transcript.Available || agPeek.Transcript.InitialPrompt != "Build agent board" || agPeek.Transcript.LastAssistantMessage != "All 9 tickets are ready." {
		t.Fatalf("unexpected ag peek: %+v", agPeek.Transcript)
	}
	if len(agPeek.Transcript.Messages) != 3 || agPeek.Transcript.ToolCallCount != 1 || len(agPeek.Transcript.FilesTouched) != 1 || agPeek.Transcript.InputTokens != 800 {
		t.Fatalf("expected full trail/tools/files/tokens in ag peek, got %+v", agPeek.Transcript)
	}

	// Claude Code transcript fixture (ignores isSidechain and tool_result user entries)
	ccPath := filepath.Join(dir, "cc-transcript.jsonl")
	ccContent := strings.Join([]string{
		`{"type":"user","isSidechain":true,"message":{"role":"user","content":"sidechain prompt"}}`,
		`{"type":"user","isSidechain":false,"message":{"role":"user","content":[{"type":"tool_result","content":"ok"}]}}`,
		`{"type":"user","isSidechain":false,"message":{"role":"user","content":"Fix database index"}}`,
		`{"type":"assistant","isSidechain":false,"message":{"role":"assistant","content":[{"type":"text","text":"Added composite index."}]}}`,
		`{"type":"assistant","isSidechain":true,"message":{"role":"assistant","content":[{"type":"text","text":"sidechain reply"}]}}`,
	}, "\n") + "\n"
	if err := os.WriteFile(ccPath, []byte(ccContent), 0o600); err != nil {
		t.Fatalf("write cc fixture: %v", err)
	}
	postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalSessionStarted,
		Harness:           board.HarnessClaude,
		ExternalSessionID: "p-cc",
		Workspace:         "/repo/api",
		TranscriptPath:    ccPath,
	})
	postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalSubagentStarted,
		Harness:           board.HarnessClaude,
		ExternalSessionID: "p-cc",
		SubagentID:        "sub-9",
		SubagentRole:      "research",
	})
	resp, err = http.Get(ts.URL + "/api/sessions/claude:p-cc/peek")
	if err != nil {
		t.Fatalf("GET cc peek: %v", err)
	}
	var ccPeek board.PeekResponse
	_ = json.NewDecoder(resp.Body).Decode(&ccPeek)
	resp.Body.Close()
	if !ccPeek.Transcript.Available || ccPeek.Transcript.InitialPrompt != "Fix database index" || ccPeek.Transcript.LastAssistantMessage != "Added composite index." {
		t.Fatalf("unexpected cc peek: %+v", ccPeek.Transcript)
	}
	if len(ccPeek.Subagents) != 1 || ccPeek.Subagents[0].SubagentID != "sub-9" {
		t.Fatalf("expected subagent sub-9 in peek, got %+v", ccPeek.Subagents)
	}

	// Missing transcript degrades gracefully (200 with available=false)
	_ = os.Remove(agPath)
	resp, err = http.Get(ts.URL + "/api/sessions/antigravity:p-ag/peek")
	if err != nil {
		t.Fatalf("GET missing peek: %v", err)
	}
	var missing board.PeekResponse
	_ = json.NewDecoder(resp.Body).Decode(&missing)
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK || missing.Transcript.Available || missing.Transcript.Note == "" {
		t.Fatalf("expected graceful missing fallback, got status=%d %+v", resp.StatusCode, missing.Transcript)
	}
}

type spyFocuser struct {
	calls  []board.FocusTarget
	result board.FocusResult
}

func (f *spyFocuser) Focus(_ context.Context, target board.FocusTarget) board.FocusResult {
	f.calls = append(f.calls, target)
	return f.result
}

func TestTicket07_FocusDelegatesToWindowFocuserAndReturnsFallback(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "board.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	spy := &spyFocuser{result: board.FocusResult{Focused: true, TargetApp: "iTerm"}}
	srv := server.New(server.Config{Store: st, Focuser: spy})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalSessionStarted,
		Harness:           board.HarnessClaude,
		ExternalSessionID: "foc-1",
		Workspace:         "/repo/app",
		ParentApp:         "iTerm",
	})

	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/sessions/claude:foc-1/focus", nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatalf("POST focus: %v", err)
	}
	var res board.FocusResult
	_ = json.NewDecoder(resp.Body).Decode(&res)
	resp.Body.Close()

	if !res.Focused || res.TargetApp != "iTerm" {
		t.Fatalf("expected focused iTerm, got %+v", res)
	}
	if len(spy.calls) != 1 || spy.calls[0].ParentApp != "iTerm" || spy.calls[0].Workspace != "/repo/app" {
		t.Fatalf("unexpected focus target: %+v", spy.calls)
	}

	spy.result = board.FocusResult{Focused: false, FallbackReason: "No originating terminal recorded"}
	req2, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/sessions/claude:foc-1/focus", nil)
	resp2, err := http.DefaultClient.Do(req2)
	if err != nil {
		t.Fatalf("POST focus fallback: %v", err)
	}
	var res2 board.FocusResult
	_ = json.NewDecoder(resp2.Body).Decode(&res2)
	resp2.Body.Close()
	if res2.Focused || !strings.Contains(res2.FallbackReason, "terminal") {
		t.Fatalf("expected fallback response, got %+v", res2)
	}
}

func TestTicket09_OnDemandImportDiscoveryExclusionAndSelectiveCommit(t *testing.T) {
	home := t.TempDir()
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC)
	clk := newFakeClock(now)

	// Seed a top-level Antigravity transcript fixture (USER_EXPLICIT + tool call touching a workspace file)
	agLogDir := filepath.Join(home, ".gemini", "antigravity", "brain", "ag-imp-1", ".system_generated", "logs")
	if err := os.MkdirAll(agLogDir, 0o755); err != nil {
		t.Fatalf("mkdir ag: %v", err)
	}
	agFile := filepath.Join(agLogDir, "transcript.jsonl")
	_ = os.WriteFile(agFile, []byte(strings.Join([]string{
		`{"step_index":0,"source":"USER_EXPLICIT","type":"USER_INPUT","content":"<USER_REQUEST>Refactor auth</USER_REQUEST>"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","model":"gemini-neon-high","input_tokens":100,"output_tokens":20,"tool_calls":[{"name":"edit_file","args":{"Path":"\"/Users/dev/workspace/auth-app/auth.go\""}}]}`,
		`{"step_index":2,"source":"MODEL","type":"PLANNER_RESPONSE","model":"gemini-neon-high","input_tokens":120,"output_tokens":45,"content":"Done refactoring."}`,
	}, "\n")+"\n"), 0o600)

	// Seed an internal subagent brain dir (SYSTEM_MESSAGE only, no USER_EXPLICIT) that MUST be skipped!
	subLogDir := filepath.Join(home, ".gemini", "antigravity", "brain", "ag-sub-only", ".system_generated", "logs")
	if err := os.MkdirAll(subLogDir, 0o755); err != nil {
		t.Fatalf("mkdir sub: %v", err)
	}
	_ = os.WriteFile(filepath.Join(subLogDir, "transcript.jsonl"), []byte(strings.Join([]string{
		`{"step_index":0,"source":"SYSTEM","type":"SYSTEM_MESSAGE","content":"Subagent task"}`,
		`{"step_index":1,"source":"MODEL","type":"PLANNER_RESPONSE","content":"Done subagent work."}`,
	}, "\n")+"\n"), 0o600)

	// Seed two Claude Code transcript fixtures (one already on board, one new)
	ccDir := filepath.Join(home, ".claude", "projects", "-repo-api")
	if err := os.MkdirAll(ccDir, 0o755); err != nil {
		t.Fatalf("mkdir cc: %v", err)
	}
	ccNew := filepath.Join(ccDir, "cc-new.jsonl")
	_ = os.WriteFile(ccNew, []byte(`{"type":"user","sessionId":"cc-new","cwd":"/repo/api","message":{"role":"user","content":"Add OpenTelemetry"}}`+"\n"+`{"type":"assistant","sessionId":"cc-new","message":{"role":"assistant","content":[{"type":"text","text":"Wired OTel spans."}]}}`+"\n"), 0o600)
	ccExisting := filepath.Join(ccDir, "cc-exist.jsonl")
	_ = os.WriteFile(ccExisting, []byte(`{"type":"user","sessionId":"cc-exist","cwd":"/repo/api","message":{"role":"user","content":"Already tracked"}}`+"\n"), 0o600)

	dbPath := filepath.Join(t.TempDir(), "board.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	srv := server.New(server.Config{Store: st, Clock: clk, HomeDir: home})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// Zero automatic startup scraping
	if initial := getSessions(t, ts.URL); len(initial) != 0 {
		t.Fatalf("expected 0 sessions on startup (no auto-scrape), got %+v", initial)
	}

	// Put cc-exist on the Board via Signal
	postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalSessionStarted,
		Harness:           board.HarnessClaude,
		ExternalSessionID: "cc-exist",
		Workspace:         "/repo/api",
	})

	// Discover excludes cc-exist and returns ag-imp-1 and cc-new
	resp, err := http.Get(ts.URL + "/api/import/discover?hours=72")
	if err != nil {
		t.Fatalf("GET discover: %v", err)
	}
	var disc struct {
		Sessions []board.DiscoveredSession `json:"sessions"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&disc)
	resp.Body.Close()

	if len(disc.Sessions) != 2 {
		t.Fatalf("expected 2 discovered candidates (excluding subagent), got %d: %+v", len(disc.Sessions), disc.Sessions)
	}
	for _, c := range disc.Sessions {
		if c.ExternalSessionID == "ag-sub-only" {
			t.Fatalf("subagent brain dir must not appear in import discovery: %+v", disc.Sessions)
		}
		if c.ExternalSessionID == "ag-imp-1" {
			if c.WorkspaceName != "auth-app" || c.Model != "gemini-neon-high" || c.TurnCount != 1 {
				t.Fatalf("expected inferred workspace/model/turns on ag-imp-1, got %+v", c)
			}
		}
	}

	// Selective import: pick only cc-new
	var selected []board.DiscoveredSession
	for _, c := range disc.Sessions {
		if c.ExternalSessionID == "cc-new" {
			selected = append(selected, c)
		}
	}
	body, _ := json.Marshal(map[string]any{"sessions": selected})
	impResp, err := http.Post(ts.URL+"/api/import", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("POST import: %v", err)
	}
	impResp.Body.Close()
	if impResp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on import, got %d", impResp.StatusCode)
	}

	after := getSessions(t, ts.URL)
	if len(after) != 2 {
		t.Fatalf("expected 2 sessions after selective import, got %+v", after)
	}
}

func TestTicket09_ImportedOlderDoneSessionPersistsAcrossRefresh(t *testing.T) {
	now := time.Now().UTC()
	oldTime := now.Add(-48 * time.Hour)
	clk := newFakeClock(now)

	dbPath := filepath.Join(t.TempDir(), "board.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()
	srv := server.New(server.Config{Store: st, Clock: clk})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	body, _ := json.Marshal(map[string]any{
		"sessions": []board.DiscoveredSession{
			{
				ID:                "antigravity:old-1",
				Harness:           board.HarnessAntigravity,
				ExternalSessionID: "old-1",
				Title:             "Old imported session",
				State:             board.StateDone,
				Preview:           "Finished 2 days ago",
				LastActivityAt:    oldTime,
			},
		},
	})
	resp, err := http.Post(ts.URL+"/api/import", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("POST import: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("expected 200 on import, got %d", resp.StatusCode)
	}

	// Simulate page refresh: GET /api/sessions must still return the manually imported session.
	got := getSessions(t, ts.URL)
	if len(got) != 1 || got[0].ID != "antigravity:old-1" {
		t.Fatalf("expected imported session to stay visible on refresh, got %+v", got)
	}
	if got[0].LastSignalAt.After(oldTime.Add(time.Second)) {
		t.Fatalf("expected historical LastSignalAt preserved, got %v (want ~%v)", got[0].LastSignalAt, oldTime)
	}
}

type spyMessenger struct {
	calls  []board.MessageTarget
	result board.MessageResult
	onDone func(error)
}

func (m *spyMessenger) Send(_ context.Context, target board.MessageTarget, onDone func(error)) board.MessageResult {
	m.calls = append(m.calls, target)
	m.onDone = onDone
	return m.result
}

func TestTicket10_SendMessageAndSessionFocusMetadata(t *testing.T) {
	clk := newFakeClock(time.Date(2026, 12, 30, 12, 0, 0, 0, time.UTC))
	dbPath := filepath.Join(t.TempDir(), "board.db")
	st, err := store.Open(dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer st.Close()

	foc := &spyFocuser{result: board.FocusResult{Focused: true, TargetApp: "iTerm", Note: "Opened resume tab"}}
	msg := &spyMessenger{result: board.MessageResult{Sent: true, Mode: "resume_cli", Note: "Sent to Claude Code."}}
	srv := server.New(server.Config{Store: st, Clock: clk, Focuser: foc, Messenger: msg})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalSessionStarted,
		Harness:           board.HarnessClaude,
		ExternalSessionID: "m-cc-1",
		Workspace:         "/repo/app",
		Title:             "Fix auth",
	})
	postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalTurnStopped,
		Harness:           board.HarnessClaude,
		ExternalSessionID: "m-cc-1",
		StopReason:        "NO_TOOL_CALL",
	})

	// Focus forwards Title and returns Note
	fReq, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/sessions/claude:m-cc-1/focus", nil)
	fResp, err := http.DefaultClient.Do(fReq)
	if err != nil {
		t.Fatalf("POST focus: %v", err)
	}
	var fRes board.FocusResult
	_ = json.NewDecoder(fResp.Body).Decode(&fRes)
	fResp.Body.Close()
	if len(foc.calls) != 1 || foc.calls[0].Title != "Fix auth" || fRes.Note != "Opened resume tab" {
		t.Fatalf("unexpected focus result: calls=%+v res=%+v", foc.calls, fRes)
	}

	// Send message for Claude moves Needs Review -> Working immediately
	body := strings.NewReader(`{"message":"Now add tests"}`)
	mResp, err := http.Post(ts.URL+"/api/sessions/claude:m-cc-1/message", "application/json", body)
	if err != nil {
		t.Fatalf("POST message: %v", err)
	}
	var mRes board.MessageResult
	_ = json.NewDecoder(mResp.Body).Decode(&mRes)
	mResp.Body.Close()
	if !mRes.Sent || mRes.Session == nil || mRes.Session.State != board.StateWorking {
		t.Fatalf("expected working session after send, got %+v", mRes)
	}

	// Completion callback moves Working -> Needs Review
	msg.onDone(nil)
	if got := getSessions(t, ts.URL); got[0].State != board.StateNeedsReview {
		t.Fatalf("expected needs_review after callback, got %+v", got[0])
	}

	// Antigravity returns unsupported fallback with no state mutation (never opens a new chat)
	postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalSessionStarted,
		Harness:           board.HarnessAntigravity,
		ExternalSessionID: "m-ag-1",
		Title:             "AG thread",
	})
	postSignal(t, ts.URL, board.Signal{
		Type:              board.SignalTurnStopped,
		Harness:           board.HarnessAntigravity,
		ExternalSessionID: "m-ag-1",
		StopReason:        "NO_TOOL_CALL",
	})
	msg.result = board.MessageResult{
		Sent:           false,
		FallbackReason: "Antigravity does not expose an external API to reply inside an existing conversation.",
	}
	agResp, err := http.Post(ts.URL+"/api/sessions/antigravity:m-ag-1/message", "application/json", strings.NewReader(`{"message":"hi"}`))
	if err != nil {
		t.Fatalf("POST ag message: %v", err)
	}
	var agRes board.MessageResult
	_ = json.NewDecoder(agResp.Body).Decode(&agRes)
	agResp.Body.Close()
	if agRes.Sent || agRes.Session != nil || !strings.Contains(agRes.FallbackReason, "Antigravity") {
		t.Fatalf("expected unsupported fallback with no state mutation, got %+v", agRes)
	}
}

func TestTicket11_OpenCodeSQLiteDiscoverPeekAndReply(t *testing.T) {
	home := t.TempDir()
	now := time.Now().UTC()
	nowMs := now.UnixMilli()

	ocDir := filepath.Join(home, ".local", "share", "opencode")
	if err := os.MkdirAll(ocDir, 0o755); err != nil {
		t.Fatalf("mkdir opencode: %v", err)
	}
	ocDBPath := filepath.Join(ocDir, "opencode.db")
	ocDB, err := sql.Open("sqlite", ocDBPath)
	if err != nil {
		t.Fatalf("open fixture opencode.db: %v", err)
	}
	schema := `
CREATE TABLE session (
	id TEXT PRIMARY KEY,
	project_id TEXT NOT NULL,
	parent_id TEXT,
	slug TEXT NOT NULL,
	directory TEXT NOT NULL,
	title TEXT NOT NULL,
	version TEXT NOT NULL,
	time_created INTEGER NOT NULL,
	time_updated INTEGER NOT NULL,
	time_archived INTEGER,
	model TEXT,
	tokens_input INTEGER DEFAULT 0,
	tokens_output INTEGER DEFAULT 0
);
CREATE TABLE message (
	id TEXT PRIMARY KEY,
	session_id TEXT NOT NULL,
	time_created INTEGER NOT NULL,
	time_updated INTEGER NOT NULL,
	data TEXT NOT NULL
);
CREATE TABLE part (
	id TEXT PRIMARY KEY,
	message_id TEXT NOT NULL,
	session_id TEXT NOT NULL,
	time_created INTEGER NOT NULL,
	time_updated INTEGER NOT NULL,
	data TEXT NOT NULL
);`
	if _, err := ocDB.Exec(schema); err != nil {
		t.Fatalf("schema opencode.db: %v", err)
	}
	// Parent session + child subagent session
	_, err = ocDB.Exec(
		`INSERT INTO session (id, project_id, parent_id, slug, directory, title, version, time_created, time_updated, model, tokens_input, tokens_output) VALUES
		('ses_parent', 'p1', NULL, 's1', '/repo/game', 'Add physics loop', '2.3.0', ?, ?, 'minimax-m3', 500, 120),
		('ses_child', 'p1', 'ses_parent', 's2', '/repo/game', 'Subtask', '2.3.0', ?, ?, 'minimax-m3', 50, 10)`,
		nowMs-10000, nowMs, nowMs-5000, nowMs-1000,
	)
	if err != nil {
		t.Fatalf("insert sessions: %v", err)
	}
	_, err = ocDB.Exec(
		`INSERT INTO message (id, session_id, time_created, time_updated, data) VALUES
		('m1', 'ses_parent', ?, ?, '{"role":"user","model":{"modelID":"minimax-m3"}}'),
		('m2', 'ses_parent', ?, ?, '{"role":"assistant","modelID":"minimax-m3","tokens":{"input":500,"output":120}}')`,
		nowMs-9000, nowMs-9000, nowMs-8000, nowMs-8000,
	)
	if err != nil {
		t.Fatalf("insert messages: %v", err)
	}
	_, err = ocDB.Exec(
		`INSERT INTO part (id, message_id, session_id, time_created, time_updated, data) VALUES
		('p1', 'm1', 'ses_parent', ?, ?, '{"type":"text","text":"Implement fixed timestep"}'),
		('p2', 'm2', 'ses_parent', ?, ?, '{"type":"tool","tool":"edit","state":{"input":{"filePath":"/repo/game/loop.ts"}}}'),
		('p3', 'm2', 'ses_parent', ?, ?, '{"type":"text","text":"Added 60fps accumulator loop."}')`,
		nowMs-9000, nowMs-9000, nowMs-8500, nowMs-8500, nowMs-8000, nowMs-8000,
	)
	if err != nil {
		t.Fatalf("insert parts: %v", err)
	}
	_ = ocDB.Close()

	clk := newFakeClock(now)
	st, err := store.Open(filepath.Join(t.TempDir(), "board.db"))
	if err != nil {
		t.Fatalf("open board db: %v", err)
	}
	defer st.Close()
	msg := &spyMessenger{result: board.MessageResult{Sent: true, Mode: "resume_cli", Note: "Sent to OpenCode."}}
	srv := server.New(server.Config{Store: st, Clock: clk, HomeDir: home, Messenger: msg})
	ts := httptest.NewServer(srv.Handler())
	defer ts.Close()

	// Discover includes parent OpenCode session and excludes child subagent session
	resp, err := http.Get(ts.URL + "/api/import/discover?hours=0")
	if err != nil {
		t.Fatalf("GET discover: %v", err)
	}
	var disc struct {
		Sessions []board.DiscoveredSession `json:"sessions"`
	}
	_ = json.NewDecoder(resp.Body).Decode(&disc)
	resp.Body.Close()

	if len(disc.Sessions) != 1 || disc.Sessions[0].ID != "opencode:ses_parent" || disc.Sessions[0].WorkspaceName != "game" || disc.Sessions[0].TurnCount != 1 {
		t.Fatalf("unexpected opencode discover result: %+v", disc.Sessions)
	}

	// Import and Peek full trail
	body, _ := json.Marshal(map[string]any{"sessions": disc.Sessions})
	impResp, err := http.Post(ts.URL+"/api/import", "application/json", bytes.NewReader(body))
	if err != nil {
		t.Fatalf("POST import: %v", err)
	}
	impResp.Body.Close()

	peekResp, err := http.Get(ts.URL + "/api/sessions/opencode:ses_parent/peek")
	if err != nil {
		t.Fatalf("GET peek: %v", err)
	}
	var peek board.PeekResponse
	_ = json.NewDecoder(peekResp.Body).Decode(&peek)
	peekResp.Body.Close()

	if !peek.Transcript.Available || len(peek.Transcript.Messages) != 2 || peek.Transcript.ToolCallCount != 1 || peek.Transcript.InputTokens != 500 || peek.Transcript.OutputTokens != 120 {
		t.Fatalf("unexpected opencode peek: %+v", peek.Transcript)
	}
	if len(peek.Transcript.FilesTouched) != 1 || peek.Transcript.FilesTouched[0] != "/repo/game/loop.ts" {
		t.Fatalf("expected /repo/game/loop.ts in files_touched, got %v", peek.Transcript.FilesTouched)
	}

	// Direct reply moves session to Working then back to Needs Review on completion
	mResp, err := http.Post(ts.URL+"/api/sessions/opencode:ses_parent/message", "application/json", strings.NewReader(`{"message":"Add pause toggle"}`))
	if err != nil {
		t.Fatalf("POST message: %v", err)
	}
	var mRes board.MessageResult
	_ = json.NewDecoder(mResp.Body).Decode(&mRes)
	mResp.Body.Close()
	if !mRes.Sent || mRes.Session == nil || mRes.Session.State != board.StateWorking {
		t.Fatalf("expected working after opencode message, got %+v", mRes)
	}
	msg.onDone(nil)
	if got := getSessions(t, ts.URL); got[0].State != board.StateNeedsReview {
		t.Fatalf("expected needs_review after callback, got %+v", got[0])
	}
}

