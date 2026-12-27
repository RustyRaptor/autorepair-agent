package core

import (
	"math/rand"
	"testing"
	"time"
)

var t0 = time.Date(2026, 12, 26, 0, 0, 0, 0, time.UTC)

func TestProbeFailedOpensRecoverWithBudget(t *testing.T) {
	s, act, err := Step(Session{}, Event{Kind: EvProbeFailed, Incident: "inc-1"}, t0, DefaultBudgets())
	if err != nil {
		t.Fatal(err)
	}
	if s.Phase != PhaseRecover || s.Attempts != 0 || s.Incident != "inc-1" {
		t.Fatalf("session %+v", s)
	}
	if act.Kind != ActRemedy {
		t.Fatalf("action %v", act.Kind)
	}
}

func TestProbePassedResetsTheLoop(t *testing.T) {
	s := Session{Phase: PhasePatchLLM, Attempts: 3, Incident: "inc", ConsecutiveFailures: 4}
	got, act, err := Step(s, Event{Kind: EvProbePassed}, t0, DefaultBudgets())
	if err != nil {
		t.Fatal(err)
	}
	if got.Phase != PhaseDetect || got.Attempts != 0 || got.Incident != "" || got.ConsecutiveFailures != 0 {
		t.Fatalf("session %+v", got)
	}
	if got.NextDue.Sub(t0) != 2*time.Hour {
		t.Fatalf("next due %v", got.NextDue.Sub(t0))
	}
	if act.Kind != ActIdle {
		t.Fatalf("action %v", act.Kind)
	}
}

func TestEachPhaseSpendsItsBudgetThenEscalates(t *testing.T) {
	b := DefaultBudgets()
	cases := []struct {
		phase     Phase
		attempts  int
		interval  time.Duration
		nextPhase Phase
	}{
		{PhaseRecover, 3, 5 * time.Hour, PhaseSearchDeterministic},
		{PhaseSearchDeterministic, 3, 5 * time.Hour, PhaseSearchLLM},
		{PhaseSearchLLM, 2, 10 * time.Minute, PhasePatchLLM},
	}
	for _, c := range cases {
		s := Session{Phase: c.phase, Incident: "inc"}
		now := t0
		for i := 1; i <= c.attempts; i++ {
			var err error
			s, _, err = Step(s, Event{Kind: EvAttemptFailed}, now, b)
			if err != nil {
				t.Fatal(err)
			}
			if i < c.attempts {
				if s.Phase != c.phase || s.Attempts != i {
					t.Fatalf("%s attempt %d: %+v", c.phase, i, s)
				}
				if s.NextDue.Sub(now) != c.interval {
					t.Fatalf("%s attempt %d interval %v", c.phase, i, s.NextDue.Sub(now))
				}
			}
		}
		if s.Phase != c.nextPhase || s.Attempts != 0 {
			t.Fatalf("%s after budget: %+v", c.phase, s)
		}
	}
}

func TestPatchPhaseGivesUpAndResetsAfterFive(t *testing.T) {
	b := DefaultBudgets()
	s := Session{Phase: PhasePatchLLM, Incident: "inc"}
	now := t0
	var act Action
	for i := 0; i < b.PatchAttempts; i++ {
		var err error
		s, act, err = Step(s, Event{Kind: EvRolledBack, Production: "boom"}, now, b)
		if err != nil {
			t.Fatal(err)
		}
	}
	if act.Kind != ActNotify {
		t.Fatalf("expected a failure notification, got %v", act.Kind)
	}
	if s.Phase != PhaseDetect || s.Attempts != 0 {
		t.Fatalf("terminal state %+v", s)
	}
}

func TestRolledBackCarriesTheProductionError(t *testing.T) {
	s, act, err := Step(Session{Phase: PhasePatchLLM, Incident: "inc"}, Event{Kind: EvRolledBack, Production: "canary failed: trace x"}, t0, DefaultBudgets())
	if err != nil {
		t.Fatal(err)
	}
	if act.Kind != ActSandboxPatch || act.Detail != "canary failed: trace x" {
		t.Fatalf("action %+v", act)
	}
	if s.NextDue.After(t0) {
		t.Fatal("a rolled back patch retries at once")
	}
}

func TestStepRejectsUnknownVersionAndEvent(t *testing.T) {
	if _, _, err := Step(Session{Version: 99}, Event{Kind: EvProbePassed}, t0, DefaultBudgets()); err == nil {
		t.Fatal("unknown version accepted")
	}
	if _, _, err := Step(Session{}, Event{Kind: EventKind(77)}, t0, DefaultBudgets()); err == nil {
		t.Fatal("unknown event accepted")
	}
}

// TestInvariants holds across randomly generated event sequences.
func TestInvariants(t *testing.T) {
	b := DefaultBudgets()
	rng := rand.New(rand.NewSource(1))
	for i := 0; i < 4000; i++ {
		s := Session{}
		now := t0
		for j := 0; j < 60; j++ {
			ev := Event{Kind: EventKind(rng.Intn(5)), Incident: "inc"}
			next, act, err := Step(s, ev, now, b)
			if err != nil {
				t.Fatalf("step: %v", err)
			}
			if next.Attempts > b.Attempts(next.Phase)-1 && next.Phase != PhaseDetect {
				t.Fatalf("attempts %d exceeds budget for %s", next.Attempts, next.Phase)
			}
			if act.Kind != ActIdle && act.Phase != next.Phase {
				t.Fatalf("action phase %s != session phase %s", act.Phase, next.Phase)
			}
			s = next
			now = now.Add(time.Duration(rng.Intn(3600)) * time.Second)
		}
		if s.Phase != PhaseDetect && s.Attempts > b.Attempts(s.Phase) {
			t.Fatalf("final session violates the budget: %+v", s)
		}
	}
}
