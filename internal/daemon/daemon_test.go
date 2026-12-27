package daemon

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/RustyRaptor/autorepair-agent/internal/core"
	"github.com/RustyRaptor/autorepair-agent/internal/ports"
	"github.com/RustyRaptor/autorepair-agent/internal/store"
	"github.com/RustyRaptor/autorepair-agent/internal/upstream"
)

type fakeAdapter struct {
	healthy   bool
	remedies  []ports.Remedy
	applied   []string
	events    []ports.Event
	probeErr  error
	applyErr  error
	probeCall int
	failures  []ports.Failure
}

func (f *fakeAdapter) Name() string { return "fake" }
func (f *fakeAdapter) Probe(context.Context) (ports.Health, error) {
	f.probeCall++
	if f.probeErr != nil {
		return ports.Health{}, f.probeErr
	}
	if f.healthy {
		return ports.Health{OK: true}, nil
	}
	return ports.Health{OK: false, Failure: &ports.Failure{Class: ports.ClassClient, Signature: "allclientsfailedexception"}}, nil
}

func (f *fakeAdapter) Failures(context.Context, time.Time) ([]ports.Failure, error) {
	return f.failures, nil
}

func (f *fakeAdapter) Remedies() []ports.Remedy { return f.remedies }

func (f *fakeAdapter) Apply(_ context.Context, r ports.Remedy) error {
	if f.applyErr != nil {
		return f.applyErr
	}
	f.applied = append(f.applied, r.Name)
	return nil
}
func (f *fakeAdapter) Upstreams() []ports.Upstream { return nil }
func (f *fakeAdapter) Workspace(context.Context, ports.Failure) (ports.Workspace, error) {
	return ports.Workspace{}, nil
}

func (f *fakeAdapter) Notify(_ context.Context, e ports.Event) error {
	f.events = append(f.events, e)
	return nil
}

var t0 = time.Date(2026, 12, 27, 0, 0, 0, 0, time.UTC)

func newDaemon(t *testing.T, a *fakeAdapter) *Daemon {
	t.Helper()
	d, _ := newClockedDaemon(t, a)
	return d
}

// newClockedDaemon also returns the clock so a test can advance it.
func newClockedDaemon(t *testing.T, a *fakeAdapter) (*Daemon, *time.Time) {
	t.Helper()
	clock := t0
	d := &Daemon{
		Adapter: a, Store: store.New(t.TempDir()), Config: DefaultConfig(),
		Now: func() time.Time { return clock },
		Log: io.Discard,
	}
	return d, &clock
}

func TestHealthyProbeSchedulesNextCheckTwoHoursOut(t *testing.T) {
	a := &fakeAdapter{healthy: true}
	d := newDaemon(t, a)
	worked, err := d.Tick(context.Background())
	if err != nil || !worked {
		t.Fatalf("worked %v err %v", worked, err)
	}
	session, _ := d.Store.Load()
	if session.Phase != core.PhaseDetect || session.NextDue.Sub(t0) != 2*time.Hour {
		t.Fatalf("session %+v", session)
	}
	if len(a.events) != 0 {
		t.Fatalf("a healthy probe must not notify: %v", a.events)
	}
}

func TestFailedProbeOpensAnIncidentAndNotifies(t *testing.T) {
	a := &fakeAdapter{remedies: []ports.Remedy{{Name: "restart-bot", Kind: ports.RemedyRestart}}}
	d := newDaemon(t, a)
	if _, err := d.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	session, _ := d.Store.Load()
	if session.Phase != core.PhaseRecover || session.Incident == "" {
		t.Fatalf("session %+v", session)
	}
	if len(a.events) != 1 || !strings.Contains(a.events[0].Detail, "client-failure") {
		t.Fatalf("events %+v", a.events)
	}
}

func TestRecoverAppliesTheNextRemedyUntilHealthy(t *testing.T) {
	a := &fakeAdapter{remedies: []ports.Remedy{{Name: "restart-bot"}, {Name: "restart-cipher"}}}
	d, clock := newClockedDaemon(t, a)
	// Phase 0 failed -> phase 1.
	if _, err := d.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	// First remedy, still broken.
	if _, err := d.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(a.applied) != 1 || a.applied[0] != "restart-bot" {
		t.Fatalf("applied %v", a.applied)
	}
	// The target recovers: the next due tick probes healthy and resets.
	a.healthy = true
	*clock = clock.Add(5 * time.Hour)
	if _, err := d.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	session, _ := d.Store.Load()
	if session.Phase != core.PhaseDetect || session.Attempts != 0 {
		t.Fatalf("session %+v", session)
	}
}

func TestNotDueDoesNothing(t *testing.T) {
	a := &fakeAdapter{healthy: true}
	d := newDaemon(t, a)
	if err := d.Store.Save(core.Session{Version: core.SessionVersion, NextDue: t0.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	worked, err := d.Tick(context.Background())
	if err != nil || worked || a.probeCall != 0 {
		t.Fatalf("worked %v err %v probes %d", worked, err, a.probeCall)
	}
}

func TestUnwiredPhaseNotifiesAndCountsTheAttempt(t *testing.T) {
	a := &fakeAdapter{}
	d := newDaemon(t, a)
	if err := d.Store.Save(core.Session{Version: core.SessionVersion, Phase: core.PhaseSearchDeterministic, Incident: "inc"}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	session, _ := d.Store.Load()
	if session.Attempts != 1 || session.Phase != core.PhaseSearchDeterministic {
		t.Fatalf("session %+v", session)
	}
	if len(a.events) != 1 || a.events[0].Outcome != "blocked" {
		t.Fatalf("events %+v", a.events)
	}
}

func TestProbeErrorIsReportedNotSwallowed(t *testing.T) {
	a := &fakeAdapter{probeErr: context.DeadlineExceeded}
	d := newDaemon(t, a)
	if _, err := d.Tick(context.Background()); err == nil {
		t.Fatal("probe error swallowed")
	}
}

type fakeFinder struct {
	hits  []upstream.Matched
	err   error
	calls int
}

func (f *fakeFinder) Find(context.Context, ports.Failure, []ports.Upstream, float64) ([]upstream.Matched, error) {
	f.calls++
	return f.hits, f.err
}

func TestSearchNotifiesAHitAndCountsTheAttempt(t *testing.T) {
	a := &fakeAdapter{}
	a.failures = []ports.Failure{{Class: ports.ClassChallenge, Text: "Error solving n challenge request"}}
	d := newDaemon(t, a)
	d.Finder = &fakeFinder{hits: []upstream.Matched{{Candidate: upstream.Candidate{Number: 79, Title: "addOnDisposeCallback"}, Score: 0.81}}}
	if err := d.Store.Save(core.Session{Version: core.SessionVersion, Phase: core.PhaseSearchDeterministic, Incident: "inc"}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(a.events) != 1 || a.events[0].Outcome != "matched" || !strings.Contains(a.events[0].Detail, "#79") {
		t.Fatalf("events %+v", a.events)
	}
	session, _ := d.Store.Load()
	if session.Attempts != 1 {
		t.Fatalf("session %+v", session)
	}
}

func TestSearchWithNoHitsCountsTheAttemptWithoutNotifying(t *testing.T) {
	a := &fakeAdapter{failures: []ports.Failure{{Class: ports.ClassChallenge, Text: "x"}}}
	d := newDaemon(t, a)
	d.Finder = &fakeFinder{}
	if err := d.Store.Save(core.Session{Version: core.SessionVersion, Phase: core.PhaseSearchDeterministic, Incident: "inc"}); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if len(a.events) != 0 {
		t.Fatalf("no hit must not notify: %+v", a.events)
	}
	session, _ := d.Store.Load()
	if session.Attempts != 1 {
		t.Fatalf("session %+v", session)
	}
}

type fakeApplier struct {
	err    error
	called int
	number int
}

func (f *fakeApplier) Apply(_ context.Context, _ string, number int) error {
	f.called++
	f.number = number
	return f.err
}

func searchReady(t *testing.T, ap *fakeApplier) (*Daemon, *fakeAdapter) {
	t.Helper()
	a := &fakeAdapter{failures: []ports.Failure{{Class: ports.ClassChallenge, Text: "Error solving n challenge request"}}}
	d := newDaemon(t, a)
	d.Finder = &fakeFinder{hits: []upstream.Matched{{Candidate: upstream.Candidate{Number: 80, Title: "fix", IsPR: true}, Score: 0.9}}}
	d.Candidates = ap
	if err := d.Store.Save(core.Session{Version: core.SessionVersion, Phase: core.PhaseSearchDeterministic, Incident: "inc"}); err != nil {
		t.Fatal(err)
	}
	return d, a
}

func TestMatchedCandidateIsAppliedAndPromoted(t *testing.T) {
	ap := &fakeApplier{}
	d, a := searchReady(t, ap)
	if _, err := d.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ap.called != 1 || ap.number != 80 {
		t.Fatalf("applier calls %d number %d", ap.called, ap.number)
	}
	session, _ := d.Store.Load()
	if session.Phase != core.PhaseDetect || session.Incident != "" {
		t.Fatalf("a promoted candidate must reset the loop: %+v", session)
	}
	outcomes := []string{}
	for _, e := range a.events {
		outcomes = append(outcomes, e.Outcome)
	}
	if len(outcomes) < 2 || outcomes[0] != "matched" || outcomes[1] != "promoted" {
		t.Fatalf("events %v", outcomes)
	}
}

func TestRejectedCandidateKeepsThePhaseAndCountsTheAttempt(t *testing.T) {
	ap := &fakeApplier{err: errors.New("regression: 05a4ffc0-main-n")}
	d, _ := searchReady(t, ap)
	if _, err := d.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	session, _ := d.Store.Load()
	if session.Phase != core.PhaseSearchDeterministic || session.Attempts != 1 || session.Incident == "" {
		t.Fatalf("session %+v", session)
	}
}

type fakeModel struct {
	number int
	err    error
}

func (f *fakeModel) Select(context.Context, ports.Failure, []ports.Upstream) (int, error) {
	return f.number, f.err
}

type fakePatcher struct {
	err    error
	calls  int
	prodIn string
}

func (f *fakePatcher) Patch(_ context.Context, _ string, prodErr string) error {
	f.calls++
	f.prodIn = prodErr
	return f.err
}

func phaseReady(t *testing.T, phase core.Phase) *Daemon {
	t.Helper()
	a := &fakeAdapter{failures: []ports.Failure{{Class: ports.ClassChallenge, Text: "Error solving n challenge request"}}}
	d := newDaemon(t, a)
	if err := d.Store.Save(core.Session{Version: core.SessionVersion, Phase: phase, Incident: "inc", LastProductionError: "canary failed: trace x"}); err != nil {
		t.Fatal(err)
	}
	return d
}

func TestModelSearchAppliesTheChosenPR(t *testing.T) {
	ap := &fakeApplier{}
	d := phaseReady(t, core.PhaseSearchLLM)
	d.Model = &fakeModel{number: 77}
	d.Candidates = ap
	if _, err := d.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if ap.number != 77 {
		t.Fatalf("applier got %d", ap.number)
	}
	session, _ := d.Store.Load()
	if session.Phase != core.PhaseDetect {
		t.Fatalf("session %+v", session)
	}
}

func TestModelSearchWithNoPRCountsTheAttempt(t *testing.T) {
	d := phaseReady(t, core.PhaseSearchLLM)
	d.Model = &fakeModel{number: 0}
	if _, err := d.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	session, _ := d.Store.Load()
	if session.Attempts != 1 || session.Phase != core.PhaseSearchLLM {
		t.Fatalf("session %+v", session)
	}
}

func TestPatchPhasePassesTheProductionErrorToThePatcher(t *testing.T) {
	d := phaseReady(t, core.PhasePatchLLM)
	p := &fakePatcher{}
	d.Patcher = p
	if _, err := d.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	if p.calls != 1 || p.prodIn != "canary failed: trace x" {
		t.Fatalf("patcher got prodErr %q calls %d", p.prodIn, p.calls)
	}
	session, _ := d.Store.Load()
	if session.Phase != core.PhaseDetect {
		t.Fatalf("session %+v", session)
	}
}

func TestPatchFailureCountsTheAttempt(t *testing.T) {
	d := phaseReady(t, core.PhasePatchLLM)
	d.Patcher = &fakePatcher{err: errors.New("tests failed")}
	if _, err := d.Tick(context.Background()); err != nil {
		t.Fatal(err)
	}
	session, _ := d.Store.Load()
	if session.Attempts != 1 || session.Phase != core.PhasePatchLLM {
		t.Fatalf("session %+v", session)
	}
}
