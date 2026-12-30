package adapter

import (
	"bufio"
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/jaimingodhani/agent-board/internal/board"
)

const (
	maxPeekRunes      = 1200
	maxMessageRunes   = 4000
	maxTrailMessages  = 200
	maxFilesTouched   = 30
	maxTopTools       = 10
	scannerInitBuffer = 64 * 1024
	scannerMaxBuffer  = 16 * 1024 * 1024
)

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
	oc := OpenCodeAdapter{}
	return map[board.Harness]Adapter{
		ag.Name(): ag,
		cc.Name(): cc,
		oc.Name(): oc,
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

// streamJSONL streams every non-empty line in path with a generous buffer for large transcripts.
func streamJSONL(path string, fn func(line []byte)) (ok bool, note string) {
	p := strings.TrimSpace(path)
	if p == "" {
		return false, "No transcript path recorded for this Session."
	}
	f, err := os.Open(p)
	if err != nil {
		return false, "Transcript file is missing or unreadable on disk."
	}
	defer f.Close()

	info, err := f.Stat()
	if err != nil {
		return false, "Unable to inspect transcript file."
	}
	if info.Size() == 0 {
		return false, "Transcript file is empty."
	}

	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, scannerInitBuffer), scannerMaxBuffer)
	for sc.Scan() {
		trimmed := bytes.TrimSpace(sc.Bytes())
		if len(trimmed) > 0 {
			fn(trimmed)
		}
	}
	if err := sc.Err(); err != nil {
		// Still report ok if we parsed earlier lines cleanly.
		return true, ""
	}
	return true, ""
}

func clipRunes(s string, limit int) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	r := []rune(s)
	if len(r) <= limit {
		return s
	}
	return strings.TrimSpace(string(r[:limit-1])) + "…"
}

func clipSnippet(s string) string {
	return clipRunes(s, maxPeekRunes)
}

func unquoteArgPath(raw any) string {
	s, ok := raw.(string)
	if !ok {
		return ""
	}
	s = strings.TrimSpace(s)
	// Antigravity transcript tool_calls sometimes double-encode JSON strings inside args.
	if len(s) >= 2 && s[0] == '"' && s[len(s)-1] == '"' {
		s = strings.TrimSpace(s[1 : len(s)-1])
	}
	if !filepath.IsAbs(s) {
		return ""
	}
	return filepath.Clean(s)
}

// inferWorkspaceFromPaths guesses the active repository/project root from absolute paths touched by tools.
func inferWorkspaceFromPaths(paths []string) string {
	if len(paths) == 0 {
		return ""
	}
	counts := make(map[string]int)
	for _, p := range paths {
		if !filepath.IsAbs(p) {
			continue
		}
		if strings.Contains(p, "/.gemini/antigravity/") || strings.Contains(p, "/.claude/") {
			continue
		}
		dir := p
		if info, err := os.Stat(p); err == nil && !info.IsDir() {
			dir = filepath.Dir(p)
		} else if !strings.HasSuffix(p, string(filepath.Separator)) && filepath.Ext(p) != "" {
			dir = filepath.Dir(p)
		}
		root := findProjectRoot(dir)
		if root != "" {
			counts[root]++
		}
	}
	var best string
	var bestCount int
	for root, n := range counts {
		if n > bestCount || (n == bestCount && len(root) < len(best)) {
			best = root
			bestCount = n
		}
	}
	return best
}

func findProjectRoot(start string) string {
	cur := filepath.Clean(start)
	// Walk up looking for a .git boundary first.
	walk := cur
	for {
		if _, err := os.Stat(filepath.Join(walk, ".git")); err == nil {
			return walk
		}
		parent := filepath.Dir(walk)
		if parent == walk {
			break
		}
		walk = parent
	}
	// Fallback: first directory directly inside a common workspace container.
	parts := strings.Split(filepath.ToSlash(cur), "/")
	for i, part := range parts {
		if (part == "workspace" || part == "projects" || part == "repos" || part == "src" || part == "code") && i+1 < len(parts) && parts[i+1] != "" {
			return filepath.FromSlash(strings.Join(parts[:i+2], "/"))
		}
	}
	return cur
}

func topTools(counts map[string]int, limit int) []board.ToolCount {
	if len(counts) == 0 {
		return nil
	}
	out := make([]board.ToolCount, 0, len(counts))
	for name, count := range counts {
		if name == "" || count <= 0 {
			continue
		}
		out = append(out, board.ToolCount{Name: name, Count: count})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	if limit > 0 && len(out) > limit {
		out = out[:limit]
	}
	return out
}

func capMessages(msgs []board.TranscriptMessage, max int) ([]board.TranscriptMessage, bool) {
	truncated := false
	if max > 0 && len(msgs) > max {
		msgs = msgs[len(msgs)-max:]
		truncated = true
	}
	out := make([]board.TranscriptMessage, len(msgs))
	for i, m := range msgs {
		m.Content = clipRunes(m.Content, maxMessageRunes)
		out[i] = m
	}
	return out, truncated
}

func dedupeFiles(primary, secondary []string, limit int) []string {
	seen := make(map[string]struct{}, limit)
	out := make([]string, 0, min(len(primary)+len(secondary), limit))
	add := func(list []string) {
		for _, p := range list {
			if p == "" {
				continue
			}
			if strings.Contains(p, "/.gemini/antigravity/") && strings.Contains(p, "/.system_generated/") {
				continue
			}
			if _, ok := seen[p]; ok {
				continue
			}
			seen[p] = struct{}{}
			out = append(out, p)
			if len(out) >= limit {
				return
			}
		}
	}
	add(primary)
	if len(out) < limit {
		add(secondary)
	}
	return out
}

func uniqueStrings(in []string) []string {
	if len(in) == 0 {
		return nil
	}
	seen := make(map[string]struct{}, len(in))
	out := make([]string, 0, len(in))
	for _, s := range in {
		if s == "" {
			continue
		}
		if _, ok := seen[s]; ok {
			continue
		}
		seen[s] = struct{}{}
		out = append(out, s)
	}
	return out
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
		Model:             peek.Model,
		TurnCount:         peek.UserTurns,
		TranscriptPath:    transcriptPath,
		LastActivityAt:    modTime.UTC(),
	}
}
