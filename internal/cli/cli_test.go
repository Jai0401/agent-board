package cli_test

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/jaimingodhani/agent-board/internal/adapter"
	"github.com/jaimingodhani/agent-board/internal/board"
	"github.com/jaimingodhani/agent-board/internal/cli"
	"github.com/jaimingodhani/agent-board/internal/server"
	"github.com/jaimingodhani/agent-board/internal/store"
)

func serverPort(t *testing.T, rawURL string) int {
	t.Helper()
	u, err := url.Parse(rawURL)
	if err != nil {
		t.Fatalf("parse URL: %v", err)
	}
	p, err := strconv.Atoi(u.Port())
	if err != nil {
		t.Fatalf("parse port: %v", err)
	}
	return p
}

func startBoardServer(t *testing.T) *httptest.Server {
	t.Helper()
	st, err := store.Open(filepath.Join(t.TempDir(), "board.db"))
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	srv := server.New(server.Config{Store: st})
	ts := httptest.NewServer(srv.Handler())
	t.Cleanup(ts.Close)
	return ts
}

func listSessions(t *testing.T, baseURL string) []board.Session {
	t.Helper()
	resp, err := http.Get(baseURL + "/api/sessions")
	if err != nil {
		t.Fatalf("GET /api/sessions: %v", err)
	}
	defer resp.Body.Close()
	var payload struct {
		Sessions []board.Session `json:"sessions"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&payload); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return payload.Sessions
}

func TestTicket04_AntigravityHookTranslations(t *testing.T) {
	ts := startBoardServer(t)
	port := serverPort(t, ts.URL)

	run := func(payload string) {
		var out bytes.Buffer
		code := cli.RunHook(cli.HookOptions{
			Harness: "antigravity",
			Port:    port,
			Stdin:   strings.NewReader(payload),
			Stdout:  &out,
		})
		if code != 0 || strings.TrimSpace(out.String()) != "{}" {
			t.Fatalf("expected code=0 stdout={}, got code=%d stdout=%q", code, out.String())
		}
	}

	run(`{"hookEventName":"SessionStart","conversationId":"ag-1","workspacePaths":["/repo/app"],"modelName":"neon","lastUserInput":"Build board"}`)
	if got := listSessions(t, ts.URL); len(got) != 1 || got[0].State != board.StateWorking || got[0].WorkspaceName != "app" {
		t.Fatalf("after SessionStart expected working in app, got %+v", got)
	}

	run(`{"hookEventName":"PreToolUse","conversationId":"ag-1","toolCall":{"name":"run_command"}}`)
	if got := listSessions(t, ts.URL); got[0].State != board.StateWorking || got[0].ActiveTool != "run_command" {
		t.Fatalf("after PreToolUse run_command expected working+tool, got %+v", got[0])
	}

	run(`{"hookEventName":"PostToolUse","conversationId":"ag-1","toolCall":{"name":"run_command"}}`)
	if got := listSessions(t, ts.URL); got[0].State != board.StateWorking || got[0].ActiveTool != "" {
		t.Fatalf("after PostToolUse expected cleared tool, got %+v", got[0])
	}

	run(`{"hookEventName":"PreToolUse","conversationId":"ag-1","toolCall":{"name":"ask_question"}}`)
	if got := listSessions(t, ts.URL); got[0].State != board.StateNeedsInput {
		t.Fatalf("after ask_question expected needs_input, got %+v", got[0])
	}

	run(`{"hookEventName":"Stop","conversationId":"ag-1","terminationReason":"NO_TOOL_CALL"}`)
	if got := listSessions(t, ts.URL); got[0].State != board.StateNeedsReview {
		t.Fatalf("after Stop NO_TOOL_CALL expected needs_review, got %+v", got[0])
	}

	run(`{"hookEventName":"Stop","conversationId":"ag-1","terminationReason":"ERROR","error":"boom"}`)
	if got := listSessions(t, ts.URL); got[0].State != board.StateNeedsInput || got[0].Preview != "boom" {
		t.Fatalf("after Stop ERROR expected needs_input+boom, got %+v", got[0])
	}

	run(`{"hookEventName":"Stop","conversationId":"ag-1","terminationReason":"USER_CANCELED"}`)
	if got := listSessions(t, ts.URL); got[0].State != board.StateDone {
		t.Fatalf("after Stop USER_CANCELED expected done, got %+v", got[0])
	}
}

func TestTicket04_HookFailOpenOfflineAndSlow(t *testing.T) {
	// Closed port (offline daemon)
	var out bytes.Buffer
	code := cli.RunHook(cli.HookOptions{
		Harness: "antigravity",
		Port:    59999,
		Stdin:   strings.NewReader(`{"hookEventName":"SessionStart","conversationId":"off-1"}`),
		Stdout:  &out,
	})
	if code != 0 || strings.TrimSpace(out.String()) != "{}" {
		t.Fatalf("offline hook must fail open: code=%d out=%q", code, out.String())
	}

	// Slow server (>200ms) must time out cleanly within ~50ms
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(250 * time.Millisecond)
		w.WriteHeader(http.StatusOK)
	}))
	defer slow.Close()

	out.Reset()
	start := time.Now()
	code = cli.RunHook(cli.HookOptions{
		Harness: "antigravity",
		Port:    serverPort(t, slow.URL),
		Stdin:   strings.NewReader(`{"hookEventName":"PreInvocation","conversationId":"slow-1"}`),
		Stdout:  &out,
		Timeout: 50 * time.Millisecond,
	})
	elapsed := time.Since(start)
	if code != 0 || strings.TrimSpace(out.String()) != "{}" {
		t.Fatalf("slow hook must fail open: code=%d out=%q", code, out.String())
	}
	if elapsed > 180*time.Millisecond {
		t.Fatalf("slow hook took too long: %v", elapsed)
	}
}

func TestTicket05_ClaudeHookTranslationsAndParentApp(t *testing.T) {
	ts := startBoardServer(t)
	port := serverPort(t, ts.URL)

	run := func(payload string) {
		var out bytes.Buffer
		code := cli.RunHook(cli.HookOptions{
			Harness: "claude",
			Port:    port,
			Stdin:   strings.NewReader(payload),
			Stdout:  &out,
			Env:     adapter.HookEnv{TermProgram: "iTerm.app"},
		})
		if code != 0 || strings.TrimSpace(out.String()) != "{}" {
			t.Fatalf("expected code=0 stdout={}, got code=%d stdout=%q", code, out.String())
		}
	}

	run(`{"hook_event_name":"SessionStart","session_id":"cc-1","cwd":"/repo/api"}`)
	run(`{"hook_event_name":"UserPromptSubmit","session_id":"cc-1","cwd":"/repo/api","prompt":"Add rate limiting"}`)
	got := listSessions(t, ts.URL)
	if len(got) != 1 || got[0].Harness != board.HarnessClaude || got[0].ParentApp != "iTerm" || got[0].Title != "Add rate limiting" {
		t.Fatalf("unexpected claude session: %+v", got)
	}

	run(`{"hook_event_name":"PreToolUse","session_id":"cc-1","tool_name":"Bash"}`)
	if got := listSessions(t, ts.URL); got[0].ActiveTool != "Bash" || got[0].State != board.StateWorking {
		t.Fatalf("expected working+Bash, got %+v", got[0])
	}

	run(`{"hook_event_name":"Notification","session_id":"cc-1","notification_type":"permission_prompt","message":"Allow Bash?"}`)
	if got := listSessions(t, ts.URL); got[0].State != board.StateNeedsInput || got[0].Preview != "Allow Bash?" {
		t.Fatalf("expected needs_input from permission_prompt, got %+v", got[0])
	}

	run(`{"hook_event_name":"SubagentStart","session_id":"cc-1","agent_id":"a-1","agent_type":"Explore"}`)
	run(`{"hook_event_name":"SubagentStop","session_id":"cc-1","agent_id":"a-1","agent_type":"Explore"}`)
	if got := listSessions(t, ts.URL); len(got) != 1 || got[0].TotalSubagents != 1 || got[0].ActiveSubagents != 0 {
		t.Fatalf("expected 1 finished subagent rolled up on parent, got %+v", got)
	}

	// Stop -> Needs Review, then SessionEnd preserves Needs Review
	run(`{"hook_event_name":"Stop","session_id":"cc-1"}`)
	run(`{"hook_event_name":"SessionEnd","session_id":"cc-1"}`)
	if got := listSessions(t, ts.URL); got[0].State != board.StateNeedsReview {
		t.Fatalf("expected SessionEnd to preserve needs_review, got %+v", got[0])
	}

	// SessionEnd on a Working session closes it to Done
	run(`{"hook_event_name":"SessionStart","session_id":"cc-2","cwd":"/repo/web"}`)
	run(`{"hook_event_name":"SessionEnd","session_id":"cc-2"}`)
	for _, s := range listSessions(t, ts.URL) {
		if s.ID == "claude:cc-2" && s.State != board.StateDone {
			t.Fatalf("expected working session closed to done on SessionEnd, got %+v", s)
		}
	}
}

func TestTicket08_InstallDryRunBackupIdempotencyAndUninstall(t *testing.T) {
	home := t.TempDir()
	agPath := filepath.Join(home, ".gemini", "config", "hooks.json")
	ccPath := filepath.Join(home, ".claude", "settings.json")

	// Seed existing Claude settings with a user hook that must be preserved.
	if err := os.MkdirAll(filepath.Dir(ccPath), 0o755); err != nil {
		t.Fatalf("mkdir claude: %v", err)
	}
	seedClaude := `{
  "effortLevel": "xhigh",
  "hooks": {
    "Stop": [
      {
        "matcher": "",
        "hooks": [{"type": "command", "command": "/usr/local/bin/my-user-hook"}]
      }
    ]
  }
}
`
	if err := os.WriteFile(ccPath, []byte(seedClaude), 0o600); err != nil {
		t.Fatalf("write seed claude: %v", err)
	}

	fixedNow := func() time.Time { return time.Date(2026, 12, 30, 12, 30, 0, 0, time.UTC) }
	var out bytes.Buffer

	// Dry run leaves disk completely untouched.
	err := cli.Install(cli.InstallOptions{
		HomeDir: home,
		Binary:  "/opt/agent-board",
		DryRun:  true,
		Stdout:  &out,
		Now:     fixedNow,
	})
	if err != nil {
		t.Fatalf("dry-run install: %v", err)
	}
	if _, err := os.Stat(agPath); !os.IsNotExist(err) {
		t.Fatalf("dry-run must not create %s", agPath)
	}
	if got, _ := os.ReadFile(ccPath); string(got) != seedClaude {
		t.Fatalf("dry-run must not mutate %s", ccPath)
	}

	// Real install creates AG config, merges CC config, creates backup for CC.
	out.Reset()
	opts := cli.InstallOptions{
		HomeDir: home,
		Binary:  "/opt/agent-board",
		Stdout:  &out,
		Now:     fixedNow,
	}
	if err := cli.Install(opts); err != nil {
		t.Fatalf("install: %v", err)
	}
	if _, err := os.Stat(ccPath + ".bak.20261230-123000"); err != nil {
		t.Fatalf("expected timestamped backup for claude settings: %v", err)
	}
	agData, _ := os.ReadFile(agPath)
	if !strings.Contains(string(agData), `"agent-board"`) || !strings.Contains(string(agData), `hook antigravity`) {
		t.Fatalf("unexpected antigravity hooks.json: %s", agData)
	}

	// Repeated install is strictly idempotent (zero duplicate entries).
	if err := cli.Install(opts); err != nil {
		t.Fatalf("second install: %v", err)
	}
	ccRaw, _ := os.ReadFile(ccPath)
	var ccObj map[string]any
	if err := json.Unmarshal(ccRaw, &ccObj); err != nil {
		t.Fatalf("parse claude settings: %v", err)
	}
	stopHooks := ccObj["hooks"].(map[string]any)["Stop"].([]any)
	if len(stopHooks) != 2 {
		t.Fatalf("expected exactly 2 Stop hook groups (user + agent-board), got %d: %s", len(stopHooks), ccRaw)
	}
	if ccObj["effortLevel"] != "xhigh" {
		t.Fatalf("expected user setting effortLevel preserved, got %v", ccObj["effortLevel"])
	}

	// Uninstall removes only agent-board entries and preserves user hook.
	if err := cli.Uninstall(opts); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	agAfter, _ := os.ReadFile(agPath)
	if strings.Contains(string(agAfter), `"agent-board"`) {
		t.Fatalf("expected agent-board removed from antigravity hooks.json: %s", agAfter)
	}
	ccAfter, _ := os.ReadFile(ccPath)
	if strings.Contains(string(ccAfter), "hook claude") || !strings.Contains(string(ccAfter), "my-user-hook") {
		t.Fatalf("expected only agent-board removed from claude settings: %s", ccAfter)
	}
}

func TestTicket09_CLIImportDiscoversAndImports(t *testing.T) {
	home := t.TempDir()
	agLogDir := filepath.Join(home, ".gemini", "antigravity", "brain", "cli-ag-1", ".system_generated", "logs")
	if err := os.MkdirAll(agLogDir, 0o755); err != nil {
		t.Fatalf("mkdir ag: %v", err)
	}
	_ = os.WriteFile(
		filepath.Join(agLogDir, "transcript.jsonl"),
		[]byte(`{"type":"USER_INPUT","content":"<USER_REQUEST>CLI import test</USER_REQUEST>"}`+"\n"+`{"type":"PLANNER_RESPONSE","content":"Complete."}`+"\n"),
		0o600,
	)

	ts := startBoardServer(t)
	port := serverPort(t, ts.URL)

	var out bytes.Buffer
	// Preview mode does not import
	if err := cli.RunImport(cli.ImportOptions{HomeDir: home, Hours: 72, Port: port, All: false, Stdout: &out}); err != nil {
		t.Fatalf("preview import: %v", err)
	}
	if !strings.Contains(out.String(), "cli-ag-1") {
		t.Fatalf("expected preview to list cli-ag-1, got: %s", out.String())
	}
	if got := listSessions(t, ts.URL); len(got) != 0 {
		t.Fatalf("expected 0 sessions after preview import, got %+v", got)
	}

	// --all imports into daemon
	out.Reset()
	if err := cli.RunImport(cli.ImportOptions{HomeDir: home, Hours: 72, Port: port, All: true, Stdout: &out}); err != nil {
		t.Fatalf("all import: %v", err)
	}
	if got := listSessions(t, ts.URL); len(got) != 1 || got[0].ExternalSessionID != "cli-ag-1" {
		t.Fatalf("expected cli-ag-1 imported, got %+v", got)
	}
}

func TestTicket11_OpenCodeHookAndPluginInstallUninstall(t *testing.T) {
	ts := startBoardServer(t)
	port := serverPort(t, ts.URL)

	run := func(payload string) {
		var out bytes.Buffer
		code := cli.RunHook(cli.HookOptions{
			Harness: "opencode",
			Port:    port,
			Stdin:   strings.NewReader(payload),
			Stdout:  &out,
			Env:     adapter.HookEnv{TermProgram: "ghostty"},
		})
		if code != 0 || strings.TrimSpace(out.String()) != "{}" {
			t.Fatalf("expected fail-open code=0 stdout={}, got code=%d out=%q", code, out.String())
		}
	}

	run(`{"type":"session.created","sessionID":"oc-1","directory":"/repo/game","title":"Build level"}`)
	got := listSessions(t, ts.URL)
	if len(got) != 1 || got[0].Harness != board.HarnessOpenCode || got[0].ParentApp != "Ghostty" || got[0].State != board.StateWorking {
		t.Fatalf("unexpected opencode session: %+v", got)
	}

	run(`{"type":"tool.execute.before","sessionID":"oc-1","tool":"bash"}`)
	if got := listSessions(t, ts.URL); got[0].ActiveTool != "bash" {
		t.Fatalf("expected active tool bash, got %+v", got[0])
	}

	run(`{"type":"permission.asked","sessionID":"oc-1","message":"Allow bash?"}`)
	if got := listSessions(t, ts.URL); got[0].State != board.StateNeedsInput || got[0].Preview != "Allow bash?" {
		t.Fatalf("expected needs_input on permission.asked, got %+v", got[0])
	}

	run(`{"type":"session.created","sessionID":"oc-sub","parentID":"oc-1","title":"Explorer"}`)
	run(`{"type":"session.idle","sessionID":"oc-sub","parentID":"oc-1"}`)
	if got := listSessions(t, ts.URL); len(got) != 1 || got[0].TotalSubagents != 1 || got[0].ActiveSubagents != 0 {
		t.Fatalf("expected opencode subagent rollup on parent, got %+v", got)
	}

	run(`{"type":"session.idle","sessionID":"oc-1"}`)
	if got := listSessions(t, ts.URL); got[0].State != board.StateNeedsReview {
		t.Fatalf("expected needs_review on session.idle, got %+v", got[0])
	}

	// Verify plugin install / idempotency / uninstall
	home := t.TempDir()
	pluginPath := filepath.Join(home, ".config", "opencode", "plugins", "agent-board.js")
	fixedNow := func() time.Time { return time.Date(2026, 12, 30, 20, 0, 0, 0, time.UTC) }
	opts := cli.InstallOptions{HomeDir: home, Binary: "/opt/agent-board", Port: 4242, Now: fixedNow, Stdout: &bytes.Buffer{}}
	if err := cli.Install(opts); err != nil {
		t.Fatalf("install: %v", err)
	}
	raw, err := os.ReadFile(pluginPath)
	if err != nil || !strings.Contains(string(raw), `harness: "opencode"`) || !strings.Contains(string(raw), "http://127.0.0.1:4242/api/signals") {
		t.Fatalf("unexpected opencode plugin: err=%v content=%s", err, raw)
	}
	if err := cli.Uninstall(opts); err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if _, err := os.Stat(pluginPath); !os.IsNotExist(err) {
		t.Fatalf("expected opencode plugin removed on uninstall")
	}
}
