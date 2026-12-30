package focus

import (
	"context"
	"fmt"
	"os/exec"
	"runtime"
	"strings"

	"github.com/jaimingodhani/agent-board/internal/board"
)

// OSFocuser activates native Harness windows on macOS via `open -a` and degrades gracefully elsewhere.
type OSFocuser struct{}

func New() board.WindowFocuser {
	return OSFocuser{}
}

func (OSFocuser) Focus(ctx context.Context, target board.FocusTarget) board.FocusResult {
	if runtime.GOOS != "darwin" {
		return board.FocusResult{
			Focused:        false,
			FallbackReason: "Window focus is currently supported on macOS — copy the Workspace path or Session ID.",
		}
	}

	var app string
	switch target.Harness {
	case board.HarnessAntigravity:
		app = "Antigravity"
	case board.HarnessClaude:
		app = strings.TrimSpace(target.ParentApp)
		if app == "" {
			return board.FocusResult{
				Focused:        false,
				FallbackReason: "No originating terminal recorded — copy the Workspace path or Session ID.",
			}
		}
	default:
		app = strings.TrimSpace(target.ParentApp)
		if app == "" {
			return board.FocusResult{
				Focused:        false,
				FallbackReason: "No focus target for this Harness — copy the Workspace path or Session ID.",
			}
		}
	}

	cmd := exec.CommandContext(ctx, "open", "-a", app)
	if err := cmd.Run(); err != nil {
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
