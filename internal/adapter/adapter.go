package adapter

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"github.com/jaimingodhani/agent-board/internal/board"
)

const (
	peekHeadBytes = 64 * 1024
	peekTailBytes = 128 * 1024
	maxPeekRunes  = 600
)

// readBoundedJSONL reads at most the first headLimit bytes and last tailLimit bytes of path
// so huge multi-megabyte transcripts stay fast and memory-light.
func readBoundedJSONL(path string, headLimit, tailLimit int64) (headLines, tailLines []string, ok bool, note string) {
	p := strings.TrimSpace(path)
	if p == "" {
		return nil, nil, false, "No transcript path recorded for this Session."
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, nil, false, "Transcript file is missing or unreadable on disk."
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return nil, nil, false, "Unable to inspect transcript file."
	}
	size := info.Size()
	if size == 0 {
		return nil, nil, false, "Transcript file is empty."
	}

	if size <= headLimit+tailLimit {
		buf, err := io.ReadAll(f)
		if err != nil {
			return nil, nil, false, "Unable to read transcript file."
		}
		lines := splitNonEmptyLines(buf)
		return lines, lines, true, ""
	}

	headBuf := make([]byte, headLimit)
	hn, err := f.ReadAt(headBuf, 0)
	if err != nil && err != io.EOF {
		return nil, nil, false, "Unable to read start of transcript."
	}
	headLines = splitNonEmptyLines(headBuf[:hn])

	tailOffset := size - tailLimit
	tailBuf := make([]byte, tailLimit)
	tn, err := f.ReadAt(tailBuf, tailOffset)
	if err != nil && err != io.EOF {
		return headLines, nil, len(headLines) > 0, ""
	}
	rawTail := tailBuf[:tn]
	// Drop the likely truncated first partial line when starting mid-file.
	if nl := bytes.IndexByte(rawTail, '\n'); nl >= 0 && nl+1 < len(rawTail) {
		rawTail = rawTail[nl+1:]
	}
	tailLines = splitNonEmptyLines(rawTail)
	return headLines, tailLines, true, ""
}

func splitNonEmptyLines(b []byte) []string {
	raw := strings.Split(string(b), "\n")
	out := make([]string, 0, len(raw))
	for _, line := range raw {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			out = append(out, trimmed)
		}
	}
	return out
}

func clipSnippet(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	r := []rune(s)
	if len(r) <= maxPeekRunes {
		return s
	}
	return strings.TrimSpace(string(r[:maxPeekRunes-1])) + "…"
}

func newDiscoveredSession(
	harness board.Harness,
	extID, workspace, transcriptPath string,
	modTime time.Time,
	peek board.PeekTranscript,
	fallbackTitle string,
) board.DiscoveredSession {
	title := board.TruncateRunes(peek.InitialPrompt, board.MaxTitleRunes)
	if title == "" {
		title = fallbackTitle
	}
	preview := board.TruncateRunes(peek.LastAssistantMessage, board.MaxPreviewRunes)
	if preview == "" {
		preview = board.TruncateRunes(peek.InitialPrompt, board.MaxPreviewRunes)
	}
	state := board.StateDone
	if peek.LastAssistantMessage != "" && time.Since(modTime) <= board.DoneVisibleFor {
		state = board.StateNeedsReview
	}
	return board.DiscoveredSession{
		ID:                board.SessionID(harness, extID),
		Harness:           harness,
		ExternalSessionID: extID,
		Workspace:         workspace,
		WorkspaceName:     board.DeriveWorkspaceName(workspace),
		Title:             title,
		State:             state,
		Preview:           preview,
		TranscriptPath:    transcriptPath,
		LastActivityAt:    modTime.UTC(),
	}
}

// HookEnv carries lightweight process environment metadata available during hook execution.
type HookEnv struct {
	TermProgram string
}

// Adapter bridges a single Harness's native lifecycle signals, transcripts, and session storage.
type Adapter interface {
	Name() board.Harness
	TranslateHook(raw []byte, env HookEnv) ([]board.Signal, error)
	ReadPeek(transcriptPath string) (board.PeekTranscript, error)
	DiscoverRecent(homeDir string, since time.Time) ([]board.DiscoveredSession, error)
}

// Registry returns the first-party Adapters keyed by canonical Harness name.
func Registry() map[board.Harness]Adapter {
	ag := AntigravityAdapter{}
	cc := ClaudeAdapter{}
	return map[board.Harness]Adapter{
		ag.Name(): ag,
		cc.Name(): cc,
	}
}

// Lookup returns the Adapter for harness, if registered.
func Lookup(harness string) (Adapter, error) {
	reg := Registry()
	key := board.Harness(strings.ToLower(strings.TrimSpace(harness)))
	ad, ok := reg[key]
	if !ok {
		return nil, fmt.Errorf("unknown harness adapter %q", harness)
	}
	return ad, nil
}
