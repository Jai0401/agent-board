package cli

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"sort"
	"strings"
	"time"

	"github.com/jaimingodhani/agent-board/internal/adapter"
	"github.com/jaimingodhani/agent-board/internal/board"
)

// ImportOptions configures the on-demand CLI session importer.
type ImportOptions struct {
	HomeDir string
	Hours   int
	Port    int
	All     bool
	Stdout  io.Writer
	Now     func() time.Time
}

// RunImport discovers recent local Harness Sessions and posts selected ones to the daemon.
func RunImport(opts ImportOptions) error {
	home := strings.TrimSpace(opts.HomeDir)
	if home == "" {
		var err error
		home, err = os.UserHomeDir()
		if err != nil {
			return fmt.Errorf("resolve home dir: %w", err)
		}
	}
	hours := opts.Hours
	if hours <= 0 {
		hours = 72
	}
	port := opts.Port
	if port <= 0 {
		port = 4242
	}
	out := opts.Stdout
	if out == nil {
		out = os.Stdout
	}
	now := time.Now().UTC()
	if opts.Now != nil {
		now = opts.Now().UTC()
	}
	since := now.Add(-time.Duration(hours) * time.Hour)

	found := make([]board.DiscoveredSession, 0)
	for _, ad := range adapter.Registry() {
		list, err := ad.DiscoverRecent(home, since)
		if err != nil {
			continue
		}
		found = append(found, list...)
	}
	sort.Slice(found, func(i, j int) bool {
		return found[i].LastActivityAt.After(found[j].LastActivityAt)
	})

	if len(found) == 0 {
		fmt.Fprintf(out, "No recent sessions found in the last %dh.\n", hours)
		return nil
	}

	if !opts.All {
		fmt.Fprintf(out, "Found %d recent session(s) (pass --all to import into http://127.0.0.1:%d):\n", len(found), port)
		for _, c := range found {
			fmt.Fprintf(out, "  - [%s] %s (%s)\n", c.Harness, c.Title, c.ExternalSessionID)
		}
		return nil
	}

	body, err := json.Marshal(map[string]any{"sessions": found})
	if err != nil {
		return err
	}
	endpoint := fmt.Sprintf("http://127.0.0.1:%d/api/import", port)
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Post(endpoint, "application/json", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("post to daemon at %s: %w", endpoint, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		raw, _ := io.ReadAll(io.LimitReader(resp.Body, 512))
		return fmt.Errorf("daemon returned %d: %s", resp.StatusCode, strings.TrimSpace(string(raw)))
	}
	var res struct {
		Imported []board.Session `json:"imported"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil {
		return err
	}
	fmt.Fprintf(out, "Imported %d session(s).\n", len(res.Imported))
	return nil
}
