package board

import (
	"fmt"
	"path/filepath"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	MaxPreviewRunes = 160
	MaxTitleRunes   = 96
	StaleAfter      = 30 * time.Minute
	DoneVisibleFor  = 24 * time.Hour
)

// SessionID returns the canonical composite identifier for a Session.
func SessionID(harness Harness, externalID string) string {
	return fmt.Sprintf("%s:%s", strings.ToLower(strings.TrimSpace(string(harness))), strings.TrimSpace(externalID))
}

// DeriveWorkspaceName extracts a short human label from a Workspace path.
func DeriveWorkspaceName(workspace string) string {
	trimmed := strings.TrimSpace(workspace)
	if trimmed == "" {
		return ""
	}
	base := filepath.Base(trimmed)
	if base == "." || base == string(filepath.Separator) {
		return trimmed
	}
	return base
}

// TruncateRunes trims s to a single line capped at limit runes.
func TruncateRunes(s string, limit int) string {
	s = strings.Join(strings.Fields(s), " ")
	if limit <= 0 || utf8.RuneCountInString(s) <= limit {
		return s
	}
	r := []rune(s)
	if limit <= 1 {
		return string(r[:limit])
	}
	return strings.TrimSpace(string(r[:limit-1])) + "…"
}

// ApplySignal computes the updated Session state from a canonical Signal.
// Subagent signals are handled separately by the store/server without mutating state.
func ApplySignal(cur *Session, sig Signal, now time.Time) Session {
	now = now.UTC()
	var s Session
	isNew := cur == nil
	if isNew {
		s = Session{
			ID:                SessionID(sig.Harness, sig.ExternalSessionID),
			Harness:           Harness(strings.ToLower(strings.TrimSpace(string(sig.Harness)))),
			ExternalSessionID: strings.TrimSpace(sig.ExternalSessionID),
			State:             StateWorking,
			CreatedAt:         now,
			StateChangedAt:    now,
			LastSignalAt:      now,
		}
	} else {
		s = *cur
	}

	prevState := s.State

	if ws := strings.TrimSpace(sig.Workspace); ws != "" {
		s.Workspace = ws
		s.WorkspaceName = DeriveWorkspaceName(ws)
	}
	if tp := strings.TrimSpace(sig.TranscriptPath); tp != "" {
		s.TranscriptPath = tp
	}
	if m := strings.TrimSpace(sig.Model); m != "" {
		s.Model = m
	}
	if pa := strings.TrimSpace(sig.ParentApp); pa != "" {
		s.ParentApp = pa
	}
	if title := TruncateRunes(sig.Title, MaxTitleRunes); title != "" && (s.Title == "" || sig.Type == SignalSessionStarted || sig.Type == SignalTurnStarted) {
		s.Title = title
	}
	if s.Title == "" {
		s.Title = "Untitled session"
	}

	switch sig.Type {
	case SignalSessionStarted:
		s.State = StateWorking
		s.Stale = false
		s.AcknowledgedAt = nil
		s.ActiveTool = ""
		s.ToolStartedAt = nil
		if preview := TruncateRunes(sig.Preview, MaxPreviewRunes); preview != "" {
			s.Preview = preview
		}

	case SignalTurnStarted:
		s.State = StateWorking
		s.Stale = false
		s.AcknowledgedAt = nil
		if preview := TruncateRunes(sig.Preview, MaxPreviewRunes); preview != "" {
			s.Preview = preview
		} else if title := TruncateRunes(sig.Title, MaxPreviewRunes); title != "" {
			s.Preview = title
		}

	case SignalToolStarted:
		s.State = StateWorking
		s.Stale = false
		s.AcknowledgedAt = nil
		tool := strings.TrimSpace(sig.ToolName)
		s.ActiveTool = tool
		t := now
		s.ToolStartedAt = &t
		if preview := TruncateRunes(sig.Preview, MaxPreviewRunes); preview != "" {
			s.Preview = preview
		}

	case SignalToolFinished:
		s.State = StateWorking
		s.Stale = false
		s.ActiveTool = ""
		s.ToolStartedAt = nil
		if preview := TruncateRunes(sig.Preview, MaxPreviewRunes); preview != "" {
			s.Preview = preview
		}

	case SignalInputNeeded:
		s.State = StateNeedsInput
		s.Stale = false
		s.AcknowledgedAt = nil
		s.ActiveTool = ""
		s.ToolStartedAt = nil
		if preview := TruncateRunes(sig.Preview, MaxPreviewRunes); preview != "" {
			s.Preview = preview
		} else if tool := strings.TrimSpace(sig.ToolName); tool != "" {
			s.Preview = TruncateRunes("Waiting on "+tool, MaxPreviewRunes)
		}

	case SignalTurnStopped:
		s.ActiveTool = ""
		s.ToolStartedAt = nil
		s.Stale = false
		reason := strings.ToUpper(strings.TrimSpace(sig.StopReason))
		switch reason {
		case "ERROR":
			s.State = StateNeedsInput
		case "USER_CANCELED", "USER_CANCELLED", "CANCELED", "CANCELLED":
			s.State = StateDone
		default:
			s.State = StateNeedsReview
		}
		if preview := TruncateRunes(sig.Preview, MaxPreviewRunes); preview != "" {
			s.Preview = preview
		}

	case SignalSessionEnded:
		s.ActiveTool = ""
		s.ToolStartedAt = nil
		if s.State == StateWorking {
			s.State = StateDone
		}
		if preview := TruncateRunes(sig.Preview, MaxPreviewRunes); preview != "" {
			s.Preview = preview
		}
	}

	s.LastSignalAt = now
	if isNew || s.State != prevState {
		s.StateChangedAt = now
	}
	return s
}
