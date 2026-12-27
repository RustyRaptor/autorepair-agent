package dogebot

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func builder(t *testing.T, run Runner) (*CandidateBuilder, string) {
	t.Helper()
	ws := t.TempDir()
	solver := filepath.Join(ws, "src/yt/solver/solvers.ts")
	if err := os.MkdirAll(filepath.Dir(solver), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(solver, []byte("export const patched = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	q, unitPath := quadlet(t)
	return &CandidateBuilder{
		Run: run, Workspace: ws, SolverPath: "src/yt/solver/solvers.ts",
		BaseImage: "localhost/dogebot-yt-cipher:bun-912033c",
		Quadlet:   q, Journal: FileJournal{Path: filepath.Join(t.TempDir(), "promote.json")},
	}, unitPath
}

func TestPromoteBuildsAndRollsForward(t *testing.T) {
	var built string
	run := func(_ context.Context, name string, args ...string) ([]byte, error) {
		if name == "podman" && strings.Contains(strings.Join(args, " "), "build") {
			built = strings.Join(args, " ")
		}
		return nil, nil
	}
	b, unitPath := builder(t, run)
	b.Quadlet.CanaryFunc = func(context.Context) error { return nil }
	if err := b.Promote(context.Background(), "inc"); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(built, "dogebot-yt-cipher:autorepair-") {
		t.Fatalf("candidate not built: %q", built)
	}
	unit, err := os.ReadFile(unitPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(unit), "autorepair-") {
		t.Fatalf("candidate not promoted: %s", unit)
	}
}

func TestPromoteRollsBackWhenTheCanaryFails(t *testing.T) {
	run := func(_ context.Context, _ string, _ ...string) ([]byte, error) { return nil, nil }
	b, unitPath := builder(t, run)
	b.Quadlet.CanaryFunc = func(context.Context) error { return os.ErrDeadlineExceeded }
	if err := b.Promote(context.Background(), "inc"); err == nil {
		t.Fatal("a failed canary must be reported")
	}
	unit, _ := os.ReadFile(unitPath)
	if !strings.Contains(string(unit), "Image=old") {
		t.Fatalf("unit not rolled back: %s", unit)
	}
}

func TestPromoteNeedsConfiguration(t *testing.T) {
	if err := (&CandidateBuilder{}).Promote(context.Background(), "inc"); err == nil {
		t.Fatal("unconfigured builder promoted something")
	}
}
