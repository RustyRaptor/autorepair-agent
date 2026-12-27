package dogebot

import (
	"context"
	"errors"
	"strings"
	"testing"
)

const candidateDiff = "diff --git a/src/yt/solver/solvers.ts b/src/yt/solver/solvers.ts\nindex 1..2 100644\n--- a/src/yt/solver/solvers.ts\n+++ b/src/yt/solver/solvers.ts\n@@ -1 +1 @@\n-a\n+b\n"

type fakeDiffs struct {
	diff  string
	err   error
	calls int
}

func (f *fakeDiffs) Diff(context.Context, string, string, int) (string, error) {
	f.calls++
	return f.diff, f.err
}

type fakePatcher struct {
	err   error
	patch string
}

func (f *fakePatcher) ApplyAndTest(_ context.Context, patch string) error {
	f.patch = patch
	return f.err
}

func TestApplyRejectsADiffOutsideTheSurface(t *testing.T) {
	a := &Applier{Diffs: &fakeDiffs{diff: "diff --git a/package.json b/package.json\n"}, Patcher: &fakePatcher{}}
	if err := a.Apply(context.Background(), "inc", 80); err == nil || !strings.Contains(err.Error(), "rejected") {
		t.Fatalf("expected a surface rejection, got %v", err)
	}
}

func TestApplyFailsWhenTestsFail(t *testing.T) {
	p := &fakePatcher{err: errors.New("Regression: 05a4ffc0-main-n")}
	a := &Applier{Diffs: &fakeDiffs{diff: candidateDiff}, Patcher: p}
	err := a.Apply(context.Background(), "inc", 80)
	if err == nil || !strings.Contains(err.Error(), "failed its tests") {
		t.Fatalf("test failure hidden: %v", err)
	}
	if p.patch != candidateDiff {
		t.Fatal("the diff was not handed to the patcher")
	}
}

func TestApplyPromotesAPassingCandidate(t *testing.T) {
	promoted := 0
	a := &Applier{Diffs: &fakeDiffs{diff: candidateDiff}, Patcher: &fakePatcher{}, Promote: func(context.Context, string, int) error {
		promoted++
		return nil
	}}
	if err := a.Apply(context.Background(), "inc", 80); err != nil {
		t.Fatal(err)
	}
	if promoted != 1 {
		t.Fatalf("promote calls %d", promoted)
	}
}

func TestApplyWithoutPromotionSaysSo(t *testing.T) {
	a := &Applier{Diffs: &fakeDiffs{diff: candidateDiff}, Patcher: &fakePatcher{}}
	if err := a.Apply(context.Background(), "inc", 80); err == nil || !strings.Contains(err.Error(), "not wired") {
		t.Fatalf("got %v", err)
	}
}

func TestApplyNeedsItsDependencies(t *testing.T) {
	if err := (&Applier{}).Apply(context.Background(), "inc", 1); err == nil {
		t.Fatal("unconfigured applier accepted a candidate")
	}
}
