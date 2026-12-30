package cli

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const (
	antigravityHookKey = "agent-board"
	claudeHookMarker   = "hook claude"
)

// InstallOptions configures install and uninstall operations.
type InstallOptions struct {
	HomeDir string
	Binary  string
	Port    int
	DryRun  bool
	Stdout  io.Writer
	Now     func() time.Time
}

func (o InstallOptions) resolve() (home, bin string, port int, out io.Writer, now time.Time, err error) {
	home = strings.TrimSpace(o.HomeDir)
	if home == "" {
		home, err = os.UserHomeDir()
		if err != nil {
			return "", "", 0, nil, time.Time{}, fmt.Errorf("resolve home dir: %w", err)
		}
	}
	bin = strings.TrimSpace(o.Binary)
	if bin == "" {
		bin, err = os.Executable()
		if err != nil {
			bin = "agent-board"
		}
	}
	port = o.Port
	if port <= 0 {
		port = 4242
	}
	out = o.Stdout
	if out == nil {
		out = os.Stdout
	}
	if o.Now != nil {
		now = o.Now()
	} else {
		now = time.Now()
	}
	return home, bin, port, out, now, nil
}

// Install idempotently merges Agent Board hooks into Antigravity, Claude Code, and OpenCode configs.
func Install(opts InstallOptions) error {
	home, bin, port, out, now, err := opts.resolve()
	if err != nil {
		return err
	}
	agPath := filepath.Join(home, ".gemini", "config", "hooks.json")
	ccPath := filepath.Join(home, ".claude", "settings.json")
	ocPath := filepath.Join(home, ".config", "opencode", "plugins", "agent-board.js")

	if err := installAntigravity(agPath, bin, port, opts.DryRun, now, out); err != nil {
		return err
	}
	if err := installClaude(ccPath, bin, port, opts.DryRun, now, out); err != nil {
		return err
	}
	if err := installOpenCode(ocPath, home, port, opts.DryRun, now, out); err != nil {
		return err
	}
	return nil
}

// Uninstall removes only Agent Board-managed hooks/plugins from Antigravity, Claude Code, and OpenCode.
func Uninstall(opts InstallOptions) error {
	home, _, _, out, now, err := opts.resolve()
	if err != nil {
		return err
	}
	agPath := filepath.Join(home, ".gemini", "config", "hooks.json")
	ccPath := filepath.Join(home, ".claude", "settings.json")
	ocPath := filepath.Join(home, ".config", "opencode", "plugins", "agent-board.js")

	if err := uninstallAntigravity(agPath, opts.DryRun, now, out); err != nil {
		return err
	}
	if err := uninstallClaude(ccPath, opts.DryRun, now, out); err != nil {
		return err
	}
	if err := uninstallOpenCode(ocPath, opts.DryRun, now, out); err != nil {
		return err
	}
	return nil
}

func quoteCommand(bin, harness string, port int) string {
	cmd := fmt.Sprintf("%q hook %s", bin, harness)
	if port != 4242 {
		cmd = fmt.Sprintf("%s --port %d", cmd, port)
	}
	return cmd
}

func readJSONObject(path string) (map[string]any, bool, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return map[string]any{}, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if len(strings.TrimSpace(string(raw))) == 0 {
		return map[string]any{}, true, nil
	}
	var obj map[string]any
	if err := json.Unmarshal(raw, &obj); err != nil {
		return nil, true, fmt.Errorf("parse %s: %w", path, err)
	}
	if obj == nil {
		obj = map[string]any{}
	}
	return obj, true, nil
}

func writeJSONWithBackup(path string, obj map[string]any, existed, dryRun bool, now time.Time, out io.Writer, action string) error {
	data, err := json.MarshalIndent(obj, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')

	if dryRun {
		fmt.Fprintf(out, "[dry-run] %s %s\n%s", action, path, data)
		return nil
	}

	if existed {
		prev, err := os.ReadFile(path)
		if err == nil && string(prev) == string(data) {
			fmt.Fprintf(out, "unchanged %s\n", path)
			return nil
		}
		backup := fmt.Sprintf("%s.bak.%s", path, now.UTC().Format("20060102-150405"))
		if err := os.WriteFile(backup, prev, 0o600); err != nil {
			return fmt.Errorf("write backup %s: %w", backup, err)
		}
		fmt.Fprintf(out, "backup %s\n", backup)
	} else {
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			return err
		}
	}

	if err := os.WriteFile(path, data, 0o600); err != nil {
		return err
	}
	fmt.Fprintf(out, "%s %s\n", action, path)
	return nil
}

func antigravityEntry(bin string, port int) map[string]any {
	cmd := quoteCommand(bin, "antigravity", port)
	flat := []any{map[string]any{"type": "command", "command": cmd, "timeout": 5}}
	grouped := []any{map[string]any{
		"matcher": "*",
		"hooks":   []any{map[string]any{"type": "command", "command": cmd, "timeout": 5}},
	}}
	return map[string]any{
		"SessionStart":   flat,
		"PreInvocation":  flat,
		"PreToolUse":     grouped,
		"PostToolUse":    grouped,
		"PostInvocation": flat,
		"Stop":           flat,
	}
}

func installAntigravity(path, bin string, port int, dryRun bool, now time.Time, out io.Writer) error {
	obj, existed, err := readJSONObject(path)
	if err != nil {
		return err
	}
	obj[antigravityHookKey] = antigravityEntry(bin, port)
	return writeJSONWithBackup(path, obj, existed, dryRun, now, out, "updated")
}

func uninstallAntigravity(path string, dryRun bool, now time.Time, out io.Writer) error {
	obj, existed, err := readJSONObject(path)
	if err != nil {
		return err
	}
	if !existed {
		fmt.Fprintf(out, "skip %s (not found)\n", path)
		return nil
	}
	if _, ok := obj[antigravityHookKey]; !ok {
		fmt.Fprintf(out, "unchanged %s\n", path)
		return nil
	}
	delete(obj, antigravityHookKey)
	return writeJSONWithBackup(path, obj, true, dryRun, now, out, "removed hooks from")
}

var claudeEvents = []string{
	"SessionStart",
	"UserPromptSubmit",
	"PreToolUse",
	"PostToolUse",
	"Notification",
	"SubagentStart",
	"SubagentStop",
	"Stop",
	"SessionEnd",
}

func isAgentBoardClaudeCommand(cmd string) bool {
	return strings.Contains(cmd, "agent-board") && strings.Contains(cmd, claudeHookMarker)
}

func isAgentBoardClaudeGroup(group any) bool {
	gm, ok := group.(map[string]any)
	if !ok {
		return false
	}
	hooks, ok := gm["hooks"].([]any)
	if !ok || len(hooks) == 0 {
		return false
	}
	for _, h := range hooks {
		hm, ok := h.(map[string]any)
		if !ok {
			return false
		}
		cmd, _ := hm["command"].(string)
		if !isAgentBoardClaudeCommand(cmd) {
			return false
		}
	}
	return true
}

func stripAgentBoardClaudeHooks(existing []any) []any {
	out := make([]any, 0, len(existing))
	for _, item := range existing {
		if isAgentBoardClaudeGroup(item) {
			continue
		}
		if gm, ok := item.(map[string]any); ok {
			if hooks, ok := gm["hooks"].([]any); ok {
				filtered := make([]any, 0, len(hooks))
				for _, h := range hooks {
					if hm, ok := h.(map[string]any); ok {
						if cmd, _ := hm["command"].(string); isAgentBoardClaudeCommand(cmd) {
							continue
						}
					}
					filtered = append(filtered, h)
				}
				if len(filtered) == 0 {
					continue
				}
				clone := make(map[string]any, len(gm))
				for k, v := range gm {
					clone[k] = v
				}
				clone["hooks"] = filtered
				out = append(out, clone)
				continue
			}
		}
		out = append(out, item)
	}
	return out
}

func installClaude(path, bin string, port int, dryRun bool, now time.Time, out io.Writer) error {
	obj, existed, err := readJSONObject(path)
	if err != nil {
		return err
	}
	hooksMap, _ := obj["hooks"].(map[string]any)
	if hooksMap == nil {
		hooksMap = map[string]any{}
	}
	cmd := quoteCommand(bin, "claude", port)
	managedGroup := map[string]any{
		"matcher": "",
		"hooks": []any{
			map[string]any{
				"type":    "command",
				"command": cmd,
				"timeout": 5,
			},
		},
	}
	for _, ev := range claudeEvents {
		existing, _ := hooksMap[ev].([]any)
		cleaned := stripAgentBoardClaudeHooks(existing)
		hooksMap[ev] = append(cleaned, managedGroup)
	}
	obj["hooks"] = hooksMap
	return writeJSONWithBackup(path, obj, existed, dryRun, now, out, "updated")
}

func uninstallClaude(path string, dryRun bool, now time.Time, out io.Writer) error {
	obj, existed, err := readJSONObject(path)
	if err != nil {
		return err
	}
	if !existed {
		fmt.Fprintf(out, "skip %s (not found)\n", path)
		return nil
	}
	hooksMap, _ := obj["hooks"].(map[string]any)
	if hooksMap == nil {
		fmt.Fprintf(out, "unchanged %s\n", path)
		return nil
	}
	changed := false
	for _, ev := range claudeEvents {
		existing, ok := hooksMap[ev].([]any)
		if !ok {
			continue
		}
		cleaned := stripAgentBoardClaudeHooks(existing)
		if len(cleaned) != len(existing) {
			changed = true
		}
		if len(cleaned) == 0 {
			delete(hooksMap, ev)
		} else {
			hooksMap[ev] = cleaned
		}
	}
	if !changed {
		fmt.Fprintf(out, "unchanged %s\n", path)
		return nil
	}
	if len(hooksMap) == 0 {
		delete(obj, "hooks")
	} else {
		obj["hooks"] = hooksMap
	}
	return writeJSONWithBackup(path, obj, true, dryRun, now, out, "removed hooks from")
}

func openCodePluginSource(home string, port int) string {
	dbPath := filepath.Join(home, ".local", "share", "opencode", "opencode.db")
	return fmt.Sprintf(`// Managed by agent-board (https://github.com/jaimingodhani/agent-board)
const ENDPOINT = "http://127.0.0.1:%d/api/signals";
const OPENCODE_DB = %q;

function post(signal) {
  try {
    fetch(ENDPOINT, {
      method: "POST",
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(signal),
      signal: AbortSignal.timeout(50),
    }).catch(() => {});
  } catch {}
}

export const AgentBoardPlugin = async ({ directory }) => {
  const parentApp = process.env.TERM_PROGRAM || "";
  const base = (sessionID) => ({
    harness: "opencode",
    session_id: sessionID,
    workspace: directory || "",
    transcript_path: sessionID ? OPENCODE_DB + "#" + sessionID : "",
    parent_app: parentApp,
  });

  return {
    event: async ({ event }) => {
      if (!event || !event.type) return;
      const p = event.properties || {};
      const info = p.info || {};
      const sessionID = p.sessionID || info.id || "";
      if (!sessionID) return;
      const parentID = info.parentID || p.parentID || "";

      switch (event.type) {
        case "session.created":
          if (parentID) {
            post({ ...base(parentID), type: "subagent_started", parent_session_id: parentID, subagent_id: sessionID, subagent_role: info.title || "" });
          } else {
            post({ ...base(sessionID), type: "session_started", title: info.title || "" });
          }
          break;
        case "session.status": {
          const st = p.status && typeof p.status === "object" ? p.status.type : p.status;
          if (st === "busy" || st === "retry") {
            post({ ...base(sessionID), type: "turn_started" });
          } else if (st === "idle") {
            post({ ...base(sessionID), type: "turn_stopped", stop_reason: "NO_TOOL_CALL" });
          }
          break;
        }
        case "permission.asked":
        case "permission.updated":
          post({ ...base(sessionID), type: "input_needed", preview: p.title || p.message || "Permission required" });
          break;
        case "session.error":
          post({ ...base(sessionID), type: "input_needed", preview: (p.error && p.error.message) || String(p.error || "Session error") });
          break;
        case "session.idle":
          if (parentID) {
            post({ ...base(parentID), type: "subagent_finished", parent_session_id: parentID, subagent_id: sessionID });
          } else {
            post({ ...base(sessionID), type: "turn_stopped", stop_reason: "NO_TOOL_CALL" });
          }
          break;
        case "session.deleted":
          post({ ...base(sessionID), type: "session_ended" });
          break;
      }
    },
    "tool.execute.before": async (input) => {
      if (!input || !input.sessionID) return;
      post({ ...base(input.sessionID), type: "tool_started", tool_name: input.tool || "" });
    },
    "tool.execute.after": async (input) => {
      if (!input || !input.sessionID) return;
      post({ ...base(input.sessionID), type: "tool_finished", tool_name: input.tool || "" });
    },
  };
};

export default AgentBoardPlugin;
`, port, dbPath)
}

func installOpenCode(path, home string, port int, dryRun bool, now time.Time, out io.Writer) error {
	content := openCodePluginSource(home, port)
	if dryRun {
		fmt.Fprintf(out, "[dry-run] updated %s\n%s", path, content)
		return nil
	}
	prev, err := os.ReadFile(path)
	if err == nil {
		if string(prev) == content {
			fmt.Fprintf(out, "unchanged %s\n", path)
			return nil
		}
		backup := fmt.Sprintf("%s.bak.%s", path, now.UTC().Format("20060102-150405"))
		if bErr := os.WriteFile(backup, prev, 0o600); bErr != nil {
			return fmt.Errorf("write backup %s: %w", backup, bErr)
		}
		fmt.Fprintf(out, "backup %s\n", backup)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	} else {
		if mErr := os.MkdirAll(filepath.Dir(path), 0o755); mErr != nil {
			return mErr
		}
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		return err
	}
	fmt.Fprintf(out, "updated %s\n", path)
	return nil
}

func uninstallOpenCode(path string, dryRun bool, now time.Time, out io.Writer) error {
	prev, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		fmt.Fprintf(out, "skip %s (not found)\n", path)
		return nil
	}
	if err != nil {
		return err
	}
	if dryRun {
		fmt.Fprintf(out, "[dry-run] remove %s\n", path)
		return nil
	}
	backup := fmt.Sprintf("%s.bak.%s", path, now.UTC().Format("20060102-150405"))
	if bErr := os.WriteFile(backup, prev, 0o600); bErr != nil {
		return fmt.Errorf("write backup %s: %w", backup, bErr)
	}
	fmt.Fprintf(out, "backup %s\n", backup)
	if err := os.Remove(path); err != nil {
		return err
	}
	fmt.Fprintf(out, "removed %s\n", path)
	return nil
}
