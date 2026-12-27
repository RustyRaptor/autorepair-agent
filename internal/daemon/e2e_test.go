package daemon

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/RustyRaptor/autorepair-agent/internal/core"
	"github.com/RustyRaptor/autorepair-agent/internal/ports"
	"github.com/RustyRaptor/autorepair-agent/internal/upstream"
)

// tickAt advances the clock until the session is due and runs one tick.
func tickAt(t *testing.T, d *Daemon, clock *time.Time, step time.Duration) {
	t.Helper()
	*clock = clock.Add(step)
	if _, err := d.Tick(context.Background()); err != nil {
		t.Fatalf("tick at %s: %v", clock.Format(time.RFC3339), err)
	}
}

// TestSimulatedFailureWalksEveryPhaseAndResets exercises phases 0 to 4 from a
// single incident: detect fails, remedies fail, deterministic search misses,
// the model finds nothing, the patch loop exhausts its budget, the loop gives
// up with a notification and returns to phase 0 healthy.
func TestSimulatedFailureWalksEveryPhaseAndResets(t *testing.T) {
	a := &fakeAdapter{
		remedies: []ports.Remedy{{Name: "restart-bot"}, {Name: "restart-cipher"}, {Name: "clear-cache"}},
		failures: []ports.Failure{{Class: ports.ClassChallenge, Text: "TypeError: a.addOnDisposeCallback is not a function"}},
	}
	d, clock := newClockedDaemon(t, a)
	d.Finder = &fakeFinder{}
	d.Candidates = &fakeApplier{err: errors.New("tests failed")}
	d.Model = &fakeModel{number: 0}
	d.Patcher = &fakePatcher{err: errors.New("no passing patch")}

	seen := []core.Phase{}
	record := func() {
		session, err := d.Store.Load()
		if err != nil {
			t.Fatal(err)
		}
		if len(seen) == 0 || seen[len(seen)-1] != session.Phase {
			seen = append(seen, session.Phase)
		}
	}

	// Phase 0: the probe fails and opens the incident.
	*clock = clock.Add(2 * time.Hour)
	if _, err := d.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	record()

	// Phase 1: three remedies, three failures.
	for i := 0; i < 3; i++ {
		tickAt(t, d, clock, 5*time.Hour)
		record()
	}
	// Phase 2: three deterministic searches with no match.
	for i := 0; i < 3; i++ {
		tickAt(t, d, clock, 5*time.Hour)
		record()
	}
	// Phase 3: two model searches that pick nothing.
	for i := 0; i < 2; i++ {
		tickAt(t, d, clock, 10*time.Minute)
		record()
	}
	// Phase 4: five production patches that all fail.
	for i := 0; i < 5; i++ {
		tickAt(t, d, clock, 2*time.Hour)
		record()
	}

	want := []core.Phase{core.PhaseRecover, core.PhaseSearchDeterministic, core.PhaseSearchLLM, core.PhasePatchLLM, core.PhaseDetect}
	if len(seen) != len(want) {
		t.Fatalf("phase walk %v, want %v", seen, want)
	}
	for i := range want {
		if seen[i] != want[i] {
			t.Fatalf("phase walk %v, want %v", seen, want)
		}
	}

	session, _ := d.Store.Load()
	if session.Phase != core.PhaseDetect || session.Attempts != 0 || session.Incident != "" {
		t.Fatalf("after giving up the loop must reset: %+v", session)
	}
	if session.NextDue.Sub(*clock) != 2*time.Hour {
		t.Fatalf("reset should schedule detect two hours out, got %s", session.NextDue.Sub(*clock))
	}

	// The give-up reached the notification channel.
	gaveUp := false
	for _, e := range a.events {
		if e.Outcome == "notify" && strings.Contains(e.Detail, "gave up") {
			gaveUp = true
		}
	}
	if !gaveUp {
		t.Fatalf("no give-up notification in %+v", a.events)
	}
}

// TestSimulatedFailureRecoversAtPhase2 proves the happy path stops escalating:
// a phase-2 candidate that passes resets the loop without reaching a model.
func TestSimulatedFailureRecoversAtPhase2(t *testing.T) {
	a := &fakeAdapter{
		remedies: []ports.Remedy{{Name: "restart-bot"}},
		failures: []ports.Failure{{Class: ports.ClassChallenge, Text: "Error solving n challenge request"}},
	}
	d, clock := newClockedDaemon(t, a)
	d.Finder = &fakeFinder{hits: []upstream.Matched{{Candidate: upstream.Candidate{Number: 80, IsPR: true}, Score: 0.9}}}
	applier := &fakeApplier{}
	d.Candidates = applier
	d.Model = &fakeModel{number: 99} // must never be called

	*clock = clock.Add(2 * time.Hour)
	if _, err := d.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 3; i++ { // exhaust phase 1
		tickAt(t, d, clock, 5*time.Hour)
	}
	tickAt(t, d, clock, 5*time.Hour) // phase 2 applies the candidate

	session, _ := d.Store.Load()
	if session.Phase != core.PhaseDetect || session.Incident != "" {
		t.Fatalf("phase-2 success must reset: %+v", session)
	}
	if applier.number != 80 {
		t.Fatalf("applier got %d, want 80", applier.number)
	}
}
