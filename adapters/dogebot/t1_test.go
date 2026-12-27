package dogebot

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/RustyRaptor/autorepair-agent/internal/core"
	"github.com/RustyRaptor/autorepair-agent/internal/daemon"
	"github.com/RustyRaptor/autorepair-agent/internal/llm"
	"github.com/RustyRaptor/autorepair-agent/internal/ports"
	"github.com/RustyRaptor/autorepair-agent/internal/promote"
	"github.com/RustyRaptor/autorepair-agent/internal/store"
	"github.com/RustyRaptor/autorepair-agent/internal/upstream"
)

// simTarget is the simulated environment: a real workspace and quadlet file, a
// fake host runner, a fake model, and a canary the test can break on purpose.
type simTarget struct {
	t         *testing.T
	root      string
	workspace string
	unit      string
	built     []string
	testsRun  int
	testsFail bool
	canaryErr error
}

func newSim(t *testing.T) *simTarget {
	t.Helper()
	root := t.TempDir()
	ws := filepath.Join(root, "workspace")
	solver := filepath.Join(ws, "ejs/src/yt/solver/solvers.ts")
	if err := os.MkdirAll(filepath.Dir(solver), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(solver, []byte("export const broken = true\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	unit := filepath.Join(root, "dogebot-yt-cipher.container")
	if err := os.WriteFile(unit, []byte("[Container]\nImage=localhost/cipher:old\nExec=x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return &simTarget{t: t, root: root, workspace: ws, unit: unit}
}

// run emulates the handful of host commands the adapter issues.
func (s *simTarget) run(_ context.Context, name string, args ...string) ([]byte, error) {
	line := name + " " + strings.Join(args, " ")
	switch {
	case strings.Contains(line, "music-failure.json"):
		return []byte(`{"id":"e1","kind":"playback-error","video":"v1"}`), nil
	case strings.Contains(line, "logs"):
		return []byte("Error solving n challenge request using deno: TypeError: a.addOnDisposeCallback is not a function\n"), nil
	case strings.Contains(line, "inspect"):
		return []byte("true\n"), nil
	case strings.Contains(line, "systemctl"):
		return nil, nil
	case strings.Contains(line, "podman build"):
		for i, a := range args {
			if a == "-t" && i+1 < len(args) {
				s.built = append(s.built, args[i+1])
			}
		}
		return nil, nil
	case strings.Contains(line, "apply"):
		// The diff is applied by shadowing the solver with the patched version.
		return nil, os.WriteFile(filepath.Join(s.workspace, "ejs/src/yt/solver/solvers.ts"), []byte("export const fixed = true\n"), 0o600)
	case strings.Contains(line, "apply --check"):
		return nil, nil
	case strings.Contains(line, "checkout"):
		return nil, os.WriteFile(filepath.Join(s.workspace, "ejs/src/yt/solver/solvers.ts"), []byte("export const broken = true\n"), 0o600)
	default:
		s.testsRun++
		if s.testsFail {
			return []byte("Regression: still broken"), errors.New("exit status 1")
		}
		return []byte("PASS"), nil
	}
}

// patchLoop wires the real phase-4 stack against the simulated target.
func (s *simTarget) patchLoop() *llm.PatchLoop {
	q := &Quadlet{Path: s.unit, Unit: "dogebot-yt-cipher.service", Run: s.run}
	q.CanaryFunc = func(context.Context) error { return s.canaryErr }
	builder := &CandidateBuilder{
		Run: s.run, Workspace: s.workspace, SolverPath: "ejs/src/yt/solver/solvers.ts",
		BaseImage: "localhost/cipher:base", Quadlet: q,
		Journal: FileJournal{Path: filepath.Join(s.root, "promote.json")},
	}
	return &llm.PatchLoop{
		Budget: 3,
		Session: func(_ context.Context, _ string) (llm.PatchSession, error) {
			return &PatchSession{
				Client: &fakeCompleter{answer: "```diff\ndiff --git a/ejs/src/yt/solver/solvers.ts b/ejs/src/yt/solver/solvers.ts\n+fixed\n```"},
				Run:    s.run, Workspace: s.workspace, TestCommand: []string{"bun", "test"}, Prompt: "fix",
			}, nil
		},
		Validate: func(p string) error {
			return upstream.ValidatePatchSurface(p, []string{"ejs/src/yt/solver/solvers.ts"})
		},
		Promote: func(ctx context.Context, _ string) error { return builder.Promote(ctx, "phase-4") },
	}
}

func (s *simTarget) daemon() *daemon.Daemon {
	clock := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	d := &daemon.Daemon{
		Adapter: New(Config{Bot: "bot"}, WithRunner(s.run)),
		Store:   store.New(filepath.Join(s.root, "state")),
		Config:  daemon.DefaultConfig(),
		Now:     func() time.Time { return clock },
		Patcher: s.patchLoop(),
	}
	if err := d.Store.Save(core.Session{Version: core.SessionVersion, Phase: core.PhasePatchLLM, Incident: "inc"}); err != nil {
		s.t.Fatal(err)
	}
	return d
}

// T1-1: the loop patches the target end to end.
func TestT1PatchSucceedsEndToEnd(t *testing.T) {
	s := newSim(t)
	d := s.daemon()
	if _, err := d.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	unit, err := os.ReadFile(s.unit)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(unit), "autorepair-") {
		t.Fatalf("candidate not promoted: %s", unit)
	}
	session, _ := d.Store.Load()
	if session.Phase != core.PhaseDetect || session.Incident != "" {
		t.Fatalf("a successful patch must reset the loop: %+v", session)
	}
	if len(s.built) != 1 {
		t.Fatalf("candidate builds: %v", s.built)
	}
}

// T1-2: a canary failure restores the quadlet byte-identical.
func TestT1CanaryFailureRollsBackByteIdentical(t *testing.T) {
	s := newSim(t)
	before, err := os.ReadFile(s.unit)
	if err != nil {
		t.Fatal(err)
	}
	s.canaryErr = fmt.Errorf("playback still failing")
	d := s.daemon()
	if _, err := d.Tick(context.Background()); err != nil {
		t.Fatalf("a rolled back patch is a counted attempt, not a tick error: %v", err)
	}
	after, err := os.ReadFile(s.unit)
	if err != nil {
		t.Fatal(err)
	}
	if string(before) != string(after) {
		t.Fatalf("quadlet changed after rollback:\nbefore %s\nafter  %s", before, after)
	}
	session, _ := d.Store.Load()
	if session.Phase != core.PhasePatchLLM || session.Attempts != 1 {
		t.Fatalf("a rollback must keep the phase with the attempt counted: %+v", session)
	}
}

// T1-3: a crash mid-promotion is rolled back by Recover on the next start.
func TestT1CrashMidPromotionRecoversOnStart(t *testing.T) {
	s := newSim(t)
	q := &Quadlet{Path: s.unit, Unit: "u.service", Run: s.run}
	j := FileJournal{Path: filepath.Join(s.root, "promote.json")}
	// A previous run journaled the promotion and then died after the apply.
	if err := j.Save(context.Background(), promote.Record{Incident: "inc", Previous: "localhost/cipher:old", Candidate: "localhost/cipher:new"}); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(s.unit, []byte("[Container]\nImage=localhost/cipher:new\nExec=x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := promote.Recover(context.Background(), q, j); err != nil {
		t.Fatal(err)
	}
	unit, err := os.ReadFile(s.unit)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(unit), "Image=localhost/cipher:old") {
		t.Fatalf("crashed promotion not rolled back: %s", unit)
	}
	if _, ok, _ := j.Load(context.Background()); ok {
		t.Fatal("journal not cleared after recovery")
	}
}

// T1-5: a model answer with no diff block is counted, not applied.
func TestT1GarbageModelAnswerIsCountedNotApplied(t *testing.T) {
	s := newSim(t)
	loop := s.patchLoop()
	loop.Session = func(_ context.Context, _ string) (llm.PatchSession, error) {
		return &PatchSession{
			Client: &fakeCompleter{answer: "I could not find a fix."}, Run: s.run,
			Workspace: s.workspace, TestCommand: []string{"bun", "test"}, Prompt: "fix",
		}, nil
	}
	d := s.daemon()
	d.Patcher = loop
	if _, err := d.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	unit, _ := os.ReadFile(s.unit)
	if !strings.Contains(string(unit), "Image=localhost/cipher:old") {
		t.Fatalf("a garbage answer promoted something: %s", unit)
	}
	session, _ := d.Store.Load()
	if session.Attempts != 1 || session.Phase != core.PhasePatchLLM {
		t.Fatalf("garbage answer not counted: %+v", session)
	}
}

// T1-4: five failed patch attempts give up, notify and close the incident.
func TestT1PatchBudgetExhaustionGivesUpCleanly(t *testing.T) {
	s := newSim(t)
	s.canaryErr = errors.New("canary failed")
	d := s.daemon()
	clock := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	d.Now = func() time.Time { return clock }
	for i := 0; i < 5; i++ {
		if _, err := d.Tick(context.Background()); err != nil {
			t.Fatal(err)
		}
		clock = clock.Add(15 * time.Minute)
	}
	session, _ := d.Store.Load()
	if session.Phase != core.PhaseDetect || session.Incident != "" {
		t.Fatalf("exhaustion must reset the loop: %+v", session)
	}
}

// T1-7: a phase-2 match goes through the real applier, tester and builder.
func TestT1Phase2CandidateUsesTheRealBuilder(t *testing.T) {
	s := newSim(t)
	q := &Quadlet{Path: s.unit, Unit: "u.service", Run: s.run}
	q.CanaryFunc = func(context.Context) error { return nil }
	builder := &CandidateBuilder{
		Run: s.run, Workspace: s.workspace, SolverPath: "ejs/src/yt/solver/solvers.ts",
		BaseImage: "localhost/cipher:base", Quadlet: q,
		Journal: FileJournal{Path: filepath.Join(s.root, "promote.json")},
	}
	applier := &Applier{
		Diffs:   &fixedDiffs{diff: "diff --git a/ejs/src/yt/solver/solvers.ts b/ejs/src/yt/solver/solvers.ts\n+fixed\n"},
		Patcher: &PatchTester{Run: s.run, Workspace: s.workspace, TestCommand: []string{"bun", "test"}},
		Surface: []string{"ejs/src/yt/solver/solvers.ts"},
		Promote: func(ctx context.Context, _ string, _ int) error { return builder.Promote(ctx, "phase-2") },
	}
	d := s.daemon()
	d.Finder = &fixedFinder{}
	d.Candidates = applier
	d.Model = nil // phase 2 must not need the model
	if err := d.Store.Save(core.Session{Version: core.SessionVersion, Phase: core.PhaseSearchDeterministic, Incident: "inc"}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	unit, _ := os.ReadFile(s.unit)
	if !strings.Contains(string(unit), "autorepair-") {
		t.Fatalf("phase-2 candidate not promoted: %s", unit)
	}
	session, _ := d.Store.Load()
	if session.Phase != core.PhaseDetect || session.Incident != "" {
		t.Fatalf("phase-2 success must reset the loop: %+v", session)
	}
}

// T1-8: a restart re-reads the session and never re-spends a budget.
func TestT1RestartDoesNotRespendBudget(t *testing.T) {
	s := newSim(t)
	s.canaryErr = errors.New("canary failed")
	d := s.daemon()
	clock := time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)
	d.Now = func() time.Time { return clock }
	if _, err := d.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	after, _ := d.Store.Load()
	if after.Attempts != 1 {
		t.Fatalf("first attempt not counted: %+v", after)
	}
	// A fresh process loads the same store and must see the spent attempt.
	fresh := &daemon.Daemon{
		Adapter: New(Config{Bot: "bot"}, WithRunner(s.run)),
		Store:   d.Store, Config: daemon.DefaultConfig(),
		Patcher: d.Patcher, Now: func() time.Time { return clock },
	}
	reloaded, _ := fresh.Store.Load()
	if reloaded.Attempts != after.Attempts || !reloaded.NextDue.Equal(after.NextDue) {
		t.Fatalf("restart lost the budget: %+v vs %+v", reloaded, after)
	}
	// Phase 4 retries at once by design, so the next tick spends attempt 2 of the
	// same budget rather than restarting the count.
	if _, err := fresh.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	next, _ := fresh.Store.Load()
	if next.Attempts != after.Attempts+1 {
		t.Fatalf("restart re-spent the budget: %+v", next)
	}
}

type fixedDiffs struct{ diff string }

func (f *fixedDiffs) Diff(context.Context, string, string, int) (string, error) { return f.diff, nil }

type fixedFinder struct{}

func (fixedFinder) Find(context.Context, ports.Failure, []ports.Upstream, float64) ([]upstream.Matched, error) {
	return []upstream.Matched{{Candidate: upstream.Candidate{Number: 80, IsPR: true}, Score: 0.9}}, nil
}
