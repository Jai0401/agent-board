package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"time"

	"github.com/jaimingodhani/agent-board/internal/adapter"
)

const HookTimeout = 50 * time.Millisecond

// HookOptions configures one synchronous hook invocation.
type HookOptions struct {
	Harness string
	Port    int
	Stdin   io.Reader
	Stdout  io.Writer
	Timeout time.Duration
	Env     adapter.HookEnv
}

// RunHook reads a Harness hook payload, posts canonical Signals with a strict timeout,
// and unconditionally writes "{}\n" and returns 0 so Harnesses are never blocked.
func RunHook(opts HookOptions) int {
	stdout := opts.Stdout
	if stdout == nil {
		stdout = os.Stdout
	}
	defer func() {
		_, _ = io.WriteString(stdout, "{}\n")
	}()

	ad, err := adapter.Lookup(opts.Harness)
	if err != nil {
		return 0
	}
	stdin := opts.Stdin
	if stdin == nil {
		stdin = os.Stdin
	}
	raw, err := io.ReadAll(io.LimitReader(stdin, 2<<20))
	if err != nil || len(bytes.TrimSpace(raw)) == 0 {
		return 0
	}
	env := opts.Env
	if env.TermProgram == "" {
		env.TermProgram = os.Getenv("TERM_PROGRAM")
	}
	signals, err := ad.TranslateHook(raw, env)
	if err != nil || len(signals) == 0 {
		return 0
	}

	port := opts.Port
	if port <= 0 {
		port = 4242
	}
	timeout := opts.Timeout
	if timeout <= 0 {
		timeout = HookTimeout
	}
	client := &http.Client{Timeout: timeout}
	endpoint := fmt.Sprintf("http://127.0.0.1:%d/api/signals", port)

	for _, sig := range signals {
		body, err := json.Marshal(sig)
		if err != nil {
			continue
		}
		req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
		if err != nil {
			continue
		}
		req.Header.Set("Content-Type", "application/json")
		resp, err := client.Do(req)
		if err != nil {
			return 0
		}
		_, _ = io.Copy(io.Discard, resp.Body)
		_ = resp.Body.Close()
	}
	return 0
}
