package core

import (
	"testing"
	"time"
)

func TestDefaultBudgetsMatchRequirements(t *testing.T) {
	b := DefaultBudgets()
	cases := []struct {
		phase    Phase
		attempts int
		interval time.Duration
	}{
		{PhaseDetect, 1, 2 * time.Hour},
		{PhaseRecover, 3, 5 * time.Hour},
		{PhaseSearchDeterministic, 3, 5 * time.Hour},
		{PhaseSearchLLM, 2, 10 * time.Minute},
		{PhasePatchLLM, 5, 0},
	}
	for _, c := range cases {
		if got := b.Attempts(c.phase); got != c.attempts {
			t.Fatalf("%s attempts: got %d want %d", c.phase, got, c.attempts)
		}
		if got := b.Interval(c.phase); got != c.interval {
			t.Fatalf("%s interval: got %s want %s", c.phase, got, c.interval)
		}
	}
}

func TestPhaseNamesAreDistinct(t *testing.T) {
	seen := map[string]Phase{}
	for _, p := range []Phase{PhaseDetect, PhaseRecover, PhaseSearchDeterministic, PhaseSearchLLM, PhasePatchLLM} {
		name := p.String()
		if name == "unknown" {
			t.Fatalf("phase %d has no name", p)
		}
		if other, ok := seen[name]; ok {
			t.Fatalf("phases %d and %d share %q", other, p, name)
		}
		seen[name] = p
	}
	if Phase(99).String() != "unknown" {
		t.Fatal("out of range phase must report unknown")
	}
}

func TestSessionDue(t *testing.T) {
	now := time.Date(2026, 12, 26, 12, 0, 0, 0, time.UTC)
	if !(Session{}).Due(now) {
		t.Fatal("a fresh session is due immediately")
	}
	if (Session{NextDue: now.Add(time.Minute)}).Due(now) {
		t.Fatal("must wait for next due")
	}
	if !(Session{NextDue: now}).Due(now) {
		t.Fatal("due at the exact time")
	}
}
