package adapter

import (
	"fmt"
	"strings"
	"time"

	"github.com/jaimingodhani/agent-board/internal/board"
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
