package messenger

import (
	"context"
	"fmt"
	"net/url"
	"os"
	"os/exec"
	"runtime"
	"strings"

	"github.com/jaimingodhani/agent-board/internal/board"
)

// OSMessenger dispatches messages using documented Harness CLI/URI interfaces.
type OSMessenger struct{}

func New() board.SessionMessenger {
	return OSMessenger{}
}

func (OSMessenger) Send(ctx context.Context, target board.MessageTarget, onDone func(err error)) board.MessageResult {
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
		if runtime.GOOS != "darwin" {
			return board.MessageResult{
				Sent:           false,
				FallbackReason: "Opening antigravity:// URIs is currently supported on macOS.",
			}
		}
		uri := "antigravity://open?prompt=" + url.QueryEscape(msg)
		if err := exec.CommandContext(ctx, "open", uri).Run(); err != nil {
			return board.MessageResult{
				Sent:           false,
				FallbackReason: fmt.Sprintf("Could not open Antigravity URI: %v", err),
			}
		}
		return board.MessageResult{
			Sent: true,
			Mode: "compose_uri",
			Note: "Opened pre-filled prompt in Antigravity (Antigravity does not expose an external API to reply inside an existing chat).",
		}

	default:
		return board.MessageResult{
			Sent:           false,
			FallbackReason: "Direct messaging is not supported for this Harness.",
		}
	}
}
