package main

import (
	"context"
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"syscall"
	"time"

	"github.com/jaimingodhani/agent-board/internal/cli"
	"github.com/jaimingodhani/agent-board/internal/server"
	"github.com/jaimingodhani/agent-board/internal/store"
)

func defaultDBPath() string {
	dir, err := os.UserConfigDir()
	if err != nil {
		if home, herr := os.UserHomeDir(); herr == nil {
			dir = filepath.Join(home, ".config")
		} else {
			dir = "."
		}
	}
	return filepath.Join(dir, "agent-board", "board.db")
}

func defaultPort() int {
	if raw := os.Getenv("AGENT_BOARD_PORT"); raw != "" {
		if p, err := strconv.Atoi(raw); err == nil && p > 0 && p <= 65535 {
			return p
		}
	}
	return 4242
}

func runServe(args []string) error {
	fs := flag.NewFlagSet("serve", flag.ContinueOnError)
	port := fs.Int("port", defaultPort(), "Loopback port to bind on 127.0.0.1 (or AGENT_BOARD_PORT)")
	dbPath := fs.String("db", defaultDBPath(), "Path to SQLite metadata database")
	if err := fs.Parse(args); err != nil {
		return err
	}

	st, err := store.Open(*dbPath)
	if err != nil {
		return fmt.Errorf("open database: %w", err)
	}
	defer st.Close()

	srv := server.New(server.Config{Store: st})
	addr := fmt.Sprintf("127.0.0.1:%d", *port)
	httpSrv := &http.Server{
		Addr:              addr,
		Handler:           srv.Handler(),
		ReadHeaderTimeout: 5 * time.Second,
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	go func() {
		ticker := time.NewTicker(30 * time.Second)
		defer ticker.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
				if _, err := srv.SweepStale(); err != nil {
					log.Printf("stale sweep error: %v", err)
				}
			}
		}
	}()

	errCh := make(chan error, 1)
	go func() {
		log.Printf("agent-board listening on http://%s (db: %s)", addr, *dbPath)
		errCh <- httpSrv.ListenAndServe()
	}()

	select {
	case err := <-errCh:
		if err != nil && err != http.ErrServerClosed {
			return err
		}
		return nil
	case <-ctx.Done():
		shutdownCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		return httpSrv.Shutdown(shutdownCtx)
	}
}

func runHook(args []string) int {
	fs := flag.NewFlagSet("hook", flag.ContinueOnError)
	port := fs.Int("port", defaultPort(), "Daemon loopback port (or AGENT_BOARD_PORT)")
	// Extract harness positional arg whether before or after flags.
	var harness string
	var flagArgs []string
	for _, a := range args {
		if harness == "" && len(a) > 0 && a[0] != '-' {
			harness = a
			continue
		}
		flagArgs = append(flagArgs, a)
	}
	_ = fs.Parse(flagArgs)
	return cli.RunHook(cli.HookOptions{
		Harness: harness,
		Port:    *port,
		Stdin:   os.Stdin,
		Stdout:  os.Stdout,
	})
}

func runInstall(args []string, uninstall bool) error {
	name := "install"
	if uninstall {
		name = "uninstall"
	}
	fs := flag.NewFlagSet(name, flag.ContinueOnError)
	dryRun := fs.Bool("dry-run", false, "Preview changes without writing files")
	binary := fs.String("binary", "", "Path to agent-board binary (defaults to current executable)")
	home := fs.String("home", "", "Home directory containing Harness configs (defaults to $HOME)")
	port := fs.Int("port", defaultPort(), "Daemon loopback port (or AGENT_BOARD_PORT)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	opts := cli.InstallOptions{
		HomeDir: *home,
		Binary:  *binary,
		Port:    *port,
		DryRun:  *dryRun,
		Stdout:  os.Stdout,
	}
	if uninstall {
		return cli.Uninstall(opts)
	}
	return cli.Install(opts)
}

func runImport(args []string) error {
	fs := flag.NewFlagSet("import", flag.ContinueOnError)
	all := fs.Bool("all", false, "Import all discovered recent sessions into the running daemon")
	hours := fs.Int("hours", 72, "Look back window in hours")
	home := fs.String("home", "", "Home directory containing Harness transcripts (defaults to $HOME)")
	port := fs.Int("port", defaultPort(), "Daemon loopback port (or AGENT_BOARD_PORT)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	return cli.RunImport(cli.ImportOptions{
		HomeDir: *home,
		Hours:   *hours,
		Port:    *port,
		All:     *all,
		Stdout:  os.Stdout,
	})
}

func main() {
	if len(os.Args) < 2 {
		fmt.Fprintf(os.Stderr, "usage: agent-board <serve|hook|install|uninstall|import> [flags]\n")
		os.Exit(1)
	}
	var err error
	switch os.Args[1] {
	case "serve":
		err = runServe(os.Args[2:])
	case "hook":
		os.Exit(runHook(os.Args[2:]))
	case "install":
		err = runInstall(os.Args[2:], false)
	case "uninstall":
		err = runInstall(os.Args[2:], true)
	case "import":
		err = runImport(os.Args[2:])
	default:
		err = fmt.Errorf("unknown subcommand %q (expected serve, hook, install, uninstall, import)", os.Args[1])
	}
	if err != nil {
		fmt.Fprintf(os.Stderr, "agent-board: %v\n", err)
		os.Exit(1)
	}
}
