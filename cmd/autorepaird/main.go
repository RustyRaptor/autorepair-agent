// Command autorepaird is the self-repair daemon. It owns the schedule and drives
// an adapter through the phase 0-4 machine.
package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"

	"github.com/RustyRaptor/autorepair-agent/adapters/dogebot"
	"github.com/RustyRaptor/autorepair-agent/internal/core"
	"github.com/RustyRaptor/autorepair-agent/internal/daemon"
	"github.com/RustyRaptor/autorepair-agent/internal/llm"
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
	adapter := dogebot.New(cfg.Dogebot)
	quadlet := &dogebot.Quadlet{Path: cfg.Dogebot.QuadletPath, Unit: cfg.Dogebot.QuadletUnit}
	quadlet.CanaryFunc = func(ctx context.Context) error {
		health, err := adapter.Probe(ctx)
		if err != nil {
			return fmt.Errorf("canary probe: %w", err)
		}
		if !health.OK {
			return errors.New("canary: playback still failing")
		}
		return nil
	}
	builder := &dogebot.CandidateBuilder{
		Workspace: cfg.Dogebot.WorkspaceDir, SolverPath: cfg.Dogebot.SolverPath,
		BaseImage: cfg.Dogebot.BaseImage, Quadlet: quadlet,
		Journal: dogebot.FileJournal{Path: filepath.Join(cfg.StateDir, "promote.json")},
	}
	d := &daemon.Daemon{
		Adapter: adapter,
		Store:   store.New(cfg.StateDir),
		Config:  daemon.DefaultConfig(),
		Log:     out,
		// Phase 2 reads GitHub; the token is optional and raises the rate limit.
		Finder: github,
		// Phase 3 asks the model to pick from the same candidate list.
		Model: &llm.Selector{Client: llm.DefaultClient(os.Getenv("FREE_PI_API_KEY")), Source: github},
		// Candidates are tested in the target workspace; promotion is not wired.
		Candidates: &dogebot.Applier{
			Diffs:   github,
			Patcher: &dogebot.PatchTester{Workspace: cfg.Dogebot.WorkspaceDir, TestCommand: cfg.Dogebot.TestCommand},
			Promote: func(ctx context.Context, incident string, _ int) error {
				return builder.Promote(ctx, incident)
			},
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
