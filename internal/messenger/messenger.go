package messenger

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/jaimingodhani/agent-board/internal/board"
)

// OSMessenger dispatches messages using documented Harness CLI/URI interfaces.
type OSMessenger struct{}

func New() board.SessionMessenger {
	return OSMessenger{}
}

func findExecutable(name string, fallbacks ...string) (string, error) {
	if p, err := exec.LookPath(name); err == nil {
		return p, nil
	}
	for _, f := range fallbacks {
		if info, err := os.Stat(f); err == nil && !info.IsDir() {
			return f, nil
		}
	}
	return "", exec.ErrNotFound
}

func runAsyncCLI(cmd *exec.Cmd, workspace string, onDone func(err error)) {
	if ws := strings.TrimSpace(workspace); ws != "" {
		if info, statErr := os.Stat(ws); statErr == nil && info.IsDir() {
			cmd.Dir = ws
		}
	}
	go func() {
		runErr := cmd.Run()
		if onDone != nil {
			onDone(runErr)
		}
	}()
}

func (OSMessenger) Send(_ context.Context, target board.MessageTarget, onDone func(err error)) board.MessageResult {
	msg := strings.TrimSpace(target.Message)
	if msg == "" {
		return board.MessageResult{
			Sent:           false,
			FallbackReason: "Message cannot be empty.",
		}
	}

	switch target.Harness {
	case board.HarnessClaude:
		claudeBin, err := findExecutable("claude")
		if err != nil {
			return board.MessageResult{
				Sent:           false,
				FallbackReason: "claude CLI not found in PATH.",
			}
		}
		cmd := exec.Command(claudeBin, "--resume", target.ExternalSessionID, "-p", msg)
		runAsyncCLI(cmd, target.Workspace, onDone)
		return board.MessageResult{
			Sent: true,
			Mode: "resume_cli",
			Note: "Sent follow-up turn to Claude Code session.",
		}

	case board.HarnessOpenCode:
		var fallbacks []string
		if home, err := os.UserHomeDir(); err == nil {
			fallbacks = append(fallbacks, filepath.Join(home, ".opencode", "bin", "opencode"))
		}
		ocBin, err := findExecutable("opencode", fallbacks...)
		if err != nil {
			return board.MessageResult{
				Sent:           false,
				FallbackReason: "opencode CLI not found in PATH.",
			}
		}
		cmd := exec.Command(ocBin, "run", "--session", target.ExternalSessionID, msg)
		runAsyncCLI(cmd, target.Workspace, onDone)
		return board.MessageResult{
			Sent: true,
			Mode: "resume_cli",
			Note: "Sent follow-up turn to OpenCode session.",
		}

	case board.HarnessAntigravity:
		return board.MessageResult{
			Sent:           false,
			FallbackReason: "Antigravity does not expose an external API to reply inside an existing conversation — use Open in Harness to reply directly.",
		}

	default:
		return board.MessageResult{
			Sent:           false,
			FallbackReason: "Direct messaging is not supported for this Harness.",
		}
	}
}
