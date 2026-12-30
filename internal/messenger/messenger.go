package messenger

import (
	"context"
	"os"
	"os/exec"
	"strings"

	"github.com/jaimingodhani/agent-board/internal/board"
)

// OSMessenger dispatches messages using documented Harness CLI/URI interfaces.
type OSMessenger struct{}

func New() board.SessionMessenger {
	return OSMessenger{}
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
		claudeBin, err := exec.LookPath("claude")
		if err != nil {
			return board.MessageResult{
				Sent:           false,
				FallbackReason: "claude CLI not found in PATH.",
			}
		}
		cmd := exec.Command(claudeBin, "--resume", target.ExternalSessionID, "-p", msg)
		if ws := strings.TrimSpace(target.Workspace); ws != "" {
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
		return board.MessageResult{
			Sent: true,
			Mode: "resume_cli",
			Note: "Sent follow-up turn to Claude Code session.",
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
