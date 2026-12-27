// Command autorepaird is the self-repair daemon. It owns the schedule and drives
// an adapter through the phase 0-4 machine.
package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/signal"
	"syscall"

	"github.com/RustyRaptor/autorepair-agent/adapters/dogebot"
	"github.com/RustyRaptor/autorepair-agent/internal/core"
	"github.com/RustyRaptor/autorepair-agent/internal/daemon"
	"github.com/RustyRaptor/autorepair-agent/internal/store"
	"github.com/RustyRaptor/autorepair-agent/internal/upstream"
)

func main() {
	if err := run(os.Args[1:], os.Stdout); err != nil {
		_, _ = fmt.Fprintln(os.Stderr, "autorepaird:", err)
		os.Exit(1)
	}
}

// run is the whole imperative shell: parse flags, load config, build the
// adapter, run the loop until the context ends.
func run(args []string, out io.Writer) error {
	if len(args) > 0 && args[0] == "status" {
		return printStatus(args[1:], out)
	}
	path, err := defaultConfigPath()
	if err != nil {
		return err
	}
	cfg, err := loadConfig(path)
	if err != nil {
		return err
	}
	github := upstream.DefaultGitHub(os.Getenv("GITHUB_TOKEN"))
	d := &daemon.Daemon{
		Adapter: dogebot.New(cfg.Dogebot),
		Store:   store.New(cfg.StateDir),
		Config:  daemon.DefaultConfig(),
		Log:     out,
		// Phase 2 reads GitHub; the token is optional and raises the rate limit.
		Finder: github,
		// Candidates are tested in the target workspace; promotion is not wired.
		Candidates: &dogebot.Applier{
			Diffs:   github,
			Patcher: &dogebot.PatchTester{Workspace: cfg.Dogebot.WorkspaceDir, TestCommand: cfg.Dogebot.TestCommand},
		},
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	if err := d.Run(ctx); err != nil {
		return fmt.Errorf("daemon loop: %w", err)
	}
	return nil
}

// printStatus answers "what phase, what attempt, next when" from the session.
func printStatus(args []string, out io.Writer) error {
	path, err := defaultConfigPath()
	if err != nil {
		return err
	}
	if len(args) > 0 {
		path = args[0]
	}
	cfg, err := loadConfig(path)
	if err != nil {
		return err
	}
	session, err := store.New(cfg.StateDir).Load()
	if err != nil {
		return fmt.Errorf("load session: %w", err)
	}
	_, _ = fmt.Fprintf(out, "phase=%s attempts=%d/%d next=%s incident=%s failures=%d\n",
		session.Phase, session.Attempts, core.DefaultBudgets().Attempts(session.Phase),
		session.NextDue.Format("2006-01-02T15:04:05Z07:00"), session.Incident, session.ConsecutiveFailures)
	return nil
}
