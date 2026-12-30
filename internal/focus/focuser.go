package focus

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strings"

	"github.com/jaimingodhani/agent-board/internal/board"
)

// OSFocuser activates native Harness windows and resumes specific sessions on macOS.
type OSFocuser struct{}

func New() board.WindowFocuser {
	return OSFocuser{}
}

func shellQuote(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func appleScriptString(s string) string {
	s = strings.ReplaceAll(s, `\`, `\\`)
	s = strings.ReplaceAll(s, `"`, `\"`)
	return `"` + s + `"`
}

func copyToClipboard(ctx context.Context, text string) bool {
	if strings.TrimSpace(text) == "" {
		return false
	}
	cmd := exec.CommandContext(ctx, "pbcopy")
	cmd.Stdin = strings.NewReader(text)
	return cmd.Run() == nil
}

func buildResumeCommand(workspace, baseCmd, sessionID string) string {
	resume := baseCmd + " " + shellQuote(strings.TrimSpace(sessionID))
	if ws := strings.TrimSpace(workspace); ws != "" {
		return "cd " + shellQuote(ws) + " && " + resume
	}
	return resume
}

func focusTerminalResume(ctx context.Context, parentApp, cmdStr string) board.FocusResult {
	app := strings.TrimSpace(parentApp)

	if app == "iTerm" {
		script := fmt.Sprintf(`tell application "iTerm"
	activate
	if (count of windows) = 0 then
		create window with default profile
	else
		tell current window to create tab with default profile
	end if
	tell current session of current window to write text %s
end tell`, appleScriptString(cmdStr))
		if err := exec.CommandContext(ctx, "osascript", "-e", script).Run(); err == nil {
			return board.FocusResult{
				Focused:   true,
				TargetApp: "iTerm",
				Note:      fmt.Sprintf("Opened iTerm tab running `%s`.", cmdStr),
			}
		}
	}

	if app == "Terminal" || app == "" {
		script := fmt.Sprintf(`tell application "Terminal"
	activate
	do script %s
end tell`, appleScriptString(cmdStr))
		if err := exec.CommandContext(ctx, "osascript", "-e", script).Run(); err == nil {
			return board.FocusResult{
				Focused:   true,
				TargetApp: "Terminal",
				Note:      fmt.Sprintf("Opened Terminal running `%s`.", cmdStr),
			}
		}
	}

	if app != "" {
		if err := exec.CommandContext(ctx, "open", "-a", app).Run(); err == nil {
			copied := ""
			note := fmt.Sprintf("Focused %s.", app)
			if copyToClipboard(ctx, cmdStr) {
				copied = cmdStr
				note = fmt.Sprintf("Focused %s and copied `%s` to clipboard.", app, cmdStr)
			}
			return board.FocusResult{
				Focused:   true,
				TargetApp: app,
				Copied:    copied,
				Note:      note,
			}
		}
	}

	if copyToClipboard(ctx, cmdStr) {
		return board.FocusResult{
			Focused:        false,
			Copied:         cmdStr,
			FallbackReason: fmt.Sprintf("Could not launch terminal — copied `%s` to clipboard.", cmdStr),
		}
	}
	return board.FocusResult{
		Focused:        false,
		FallbackReason: "No originating terminal recorded — copy the Workspace path or Session ID.",
	}
}

func (OSFocuser) Focus(ctx context.Context, target board.FocusTarget) board.FocusResult {
	if runtime.GOOS != "darwin" {
		return board.FocusResult{
			Focused:        false,
			FallbackReason: "Window focus is currently supported on macOS — copy the Workspace path or Session ID.",
		}
	}

	switch target.Harness {
	case board.HarnessAntigravity:
		if err := exec.CommandContext(ctx, "open", "-a", "Antigravity").Run(); err != nil {
			return board.FocusResult{
				Focused:        false,
				TargetApp:      "Antigravity",
				FallbackReason: "Could not activate Antigravity — copy the Workspace path or Session ID.",
			}
		}
		copyText := strings.TrimSpace(target.Title)
		if copyText == "" || copyText == "Untitled session" {
			copyText = strings.TrimSpace(target.ExternalSessionID)
		}
		copied := ""
		note := "Focused Antigravity — Antigravity does not support conversation deep-links yet."
		if copyToClipboard(ctx, copyText) {
			copied = copyText
			note = "Focused Antigravity — Antigravity does not support conversation deep-links yet, so the session title was copied for sidebar search."
		}
		return board.FocusResult{
			Focused:   true,
			TargetApp: "Antigravity",
			Copied:    copied,
			Note:      note,
		}

	case board.HarnessClaude:
		return focusTerminalResume(ctx, target.ParentApp, buildResumeCommand(target.Workspace, "claude --resume", target.ExternalSessionID))

	case board.HarnessOpenCode:
		return focusTerminalResume(ctx, target.ParentApp, buildResumeCommand(target.Workspace, "opencode --session", target.ExternalSessionID))

	default:
		app := strings.TrimSpace(target.ParentApp)
		if app == "" {
			return board.FocusResult{
				Focused:        false,
				FallbackReason: "No focus target for this Harness — copy the Workspace path or Session ID.",
			}
		}
		if err := exec.CommandContext(ctx, "open", "-a", app).Run(); err != nil {
			return board.FocusResult{
				Focused:        false,
				TargetApp:      app,
				FallbackReason: fmt.Sprintf("Could not activate %s — copy the Workspace path or Session ID.", app),
			}
		}
		return board.FocusResult{
			Focused:   true,
			TargetApp: app,
		}
	}
}
