// Package daemon turns the pure phase machine into a running loop: it loads the
// session, asks the adapter what happened, steps the machine and persists.
package daemon

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/RustyRaptor/autorepair-agent/internal/core"
	"github.com/RustyRaptor/autorepair-agent/internal/ports"
	"github.com/RustyRaptor/autorepair-agent/internal/store"
	"github.com/RustyRaptor/autorepair-agent/internal/upstream"
)

// Config is the loop's timing.
type Config struct {
	Budgets      core.Budgets
	PollInterval time.Duration
	AuditKeep    int
}

// DefaultConfig polls every 30 seconds and keeps 500 audit lines.
func DefaultConfig() Config {
	return Config{Budgets: core.DefaultBudgets(), PollInterval: 30 * time.Second, AuditKeep: 500}
}

// Finder matches a failure against upstream issues and PRs (phase 2).
type Finder interface {
	Find(ctx context.Context, failure ports.Failure, repos []ports.Upstream, threshold float64) ([]upstream.Matched, error)
}

// CandidateApplier takes a matched upstream PR, tests it in a sandbox and makes
// it live if it passes. Nil means candidates cannot be applied yet.
type CandidateApplier interface {
	Apply(ctx context.Context, incident string, number int) error
}

// ModelSearch is phase 3: the restricted model search that returns a PR number
// (0 for none). Nil means phase 3 is not wired yet.
type ModelSearch interface {
	Select(ctx context.Context, failure ports.Failure, repos []ports.Upstream) (int, error)
}

// Patcher is phase 4: author, test and promote a patch. Nil means not wired.
type Patcher interface {
	Patch(ctx context.Context, incident string, productionError string) error
}

// Daemon owns one adapter and the loop around it.
type Daemon struct {
	Adapter ports.Adapter
	Store   store.Store
	Config  Config
	Now     func() time.Time
	Log     io.Writer
	// Finder drives phase 2. Nil means phase 2 is not wired yet.
	Finder Finder
	// Threshold is the phase-2 match threshold (upstream.DefaultThreshold).
	Threshold float64
	// Candidates applies and tests a matched PR. Nil leaves phase 2 discovery-only.
	Candidates CandidateApplier
	// Model runs the phase-3 restricted search. Nil leaves phase 3 unwired.
	Model ModelSearch
	// Patcher runs the phase-4 sandbox loop. Nil leaves phase 4 unwired.
	Patcher Patcher
}

// Run loops until the context ends.
func (d *Daemon) Run(ctx context.Context) error {
	for {
		if _, err := d.Tick(ctx); err != nil {
			d.logf("tick: %v", err)
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(d.pullInterval()):
		}
	}
}

// Tick performs at most one phase action. It reports whether anything happened.
func (d *Daemon) Tick(ctx context.Context) (bool, error) {
	session, err := d.Store.Load()
	if err != nil {
		return false, fmt.Errorf("load session: %w", err)
	}
	now := d.now()
	if !session.Due(now) {
		return false, nil
	}
	return d.dispatch(ctx, session, now)
}

// dispatch picks the phase's action, or reports it as not wired.
func (d *Daemon) dispatch(ctx context.Context, session core.Session, now time.Time) (bool, error) {
	switch {
	case session.Phase == core.PhaseDetect:
		return d.detect(ctx, session, now)
	case session.Phase == core.PhaseRecover:
		return d.recover(ctx, session, now)
	case session.Phase == core.PhaseSearchDeterministic && d.Finder != nil:
		return d.search(ctx, session, now)
	case session.Phase == core.PhaseSearchLLM && d.Model != nil:
		return d.modelSearch(ctx, session, now)
	case session.Phase == core.PhasePatchLLM && d.Patcher != nil:
		return d.patch(ctx, session, now)
	default:
		return d.notWired(ctx, session, now)
	}
}

// detect probes the target and opens an incident on failure.
func (d *Daemon) detect(ctx context.Context, session core.Session, now time.Time) (bool, error) {
	health, err := d.Adapter.Probe(ctx)
	if err != nil {
		return false, fmt.Errorf("probe: %w", err)
	}
	if health.OK {
		if err := d.step(ctx, session, core.Event{Kind: core.EvProbePassed}, now, "probe", "healthy"); err != nil {
			return false, err
		}
		return true, nil
	}
	incident := fmt.Sprintf("inc-%d", now.Unix())
	if err := d.notify(ctx, ports.Event{
		Incident: incident, Phase: "detect", Outcome: "failure",
		Detail: d.failureDetail(health), At: now,
	}); err != nil {
		d.logf("notify: %v", err)
	}
	if err := d.step(ctx, session, core.Event{Kind: core.EvProbeFailed, Incident: incident}, now, "probe", "failed"); err != nil {
		return false, err
	}
	return true, nil
}

// recover applies the next declared remedy, then re-probes.
func (d *Daemon) recover(ctx context.Context, session core.Session, now time.Time) (bool, error) {
	remedies := d.Adapter.Remedies()
	if len(remedies) == 0 {
		return false, d.failAttempt(ctx, session, now, "no remedies declared")
	}
	remedy := remedies[session.Attempts%len(remedies)]
	if err := d.Adapter.Apply(ctx, remedy); err != nil {
		return true, d.failAttempt(ctx, session, now, "remedy "+remedy.Name+" failed: "+err.Error())
	}
	// A restart needs time: probing immediately races the container and burns
	// an attempt on a transient error.
	if waiter, ok := d.Adapter.(ports.Waiter); ok {
		if err := waiter.WaitReady(ctx); err != nil {
			return true, d.failAttempt(ctx, session, now, "target not ready after "+remedy.Name+": "+err.Error())
		}
	}
	health, err := d.Adapter.Probe(ctx)
	if err != nil {
		return true, d.failAttempt(ctx, session, now, "probe after "+remedy.Name+": "+err.Error())
	}
	if health.OK {
		if err := d.notify(ctx, ports.Event{
			Incident: session.Incident, Phase: "recover", Outcome: "recovered",
			Detail: remedy.Name, At: now,
		}); err != nil {
			d.logf("notify: %v", err)
		}
		return true, d.step(ctx, session, core.Event{Kind: core.EvAttemptSucceeded, Incident: session.Incident}, now, remedy.Name, "recovered")
	}
	return true, d.failAttempt(ctx, session, now, remedy.Name+" did not restore health")
}

// search runs the deterministic upstream match (phase 2). A hit is reported to
// the channel; applying it is the candidate-test step that is not wired yet, so
// the attempt still counts as failed and the phase keeps its budget honest.
func (d *Daemon) search(ctx context.Context, session core.Session, now time.Time) (bool, error) {
	failure, err := d.currentFailure(ctx)
	if err != nil {
		return true, d.failAttempt(ctx, session, now, "read failure: "+err.Error())
	}
	hits, err := d.Finder.Find(ctx, failure, d.Adapter.Upstreams(), d.threshold())
	if err != nil {
		return true, d.failAttempt(ctx, session, now, "upstream search: "+err.Error())
	}
	if len(hits) == 0 {
		return true, d.failAttempt(ctx, session, now, "no matching upstream issue or PR")
	}
	top := hits[0]
	if err := d.notify(ctx, ports.Event{
		Incident: session.Incident, Phase: "search-deterministic", Outcome: "matched",
		Detail: fmt.Sprintf("#%d score %.2f: %s", top.Number, top.Score, top.Title), At: now,
	}); err != nil {
		d.logf("notify: %v", err)
	}
	if d.Candidates == nil {
		return true, d.failAttempt(ctx, session, now, fmt.Sprintf("candidate #%d found; applying is not wired yet", top.Number))
	}
	if err := d.Candidates.Apply(ctx, session.Incident, top.Number); err != nil {
		return true, d.failAttempt(ctx, session, now, fmt.Sprintf("candidate #%d rejected: %v", top.Number, err))
	}
	if err := d.notify(ctx, ports.Event{
		Incident: session.Incident, Phase: "search-deterministic",
		Outcome: "promoted", Detail: fmt.Sprintf("#%d", top.Number), At: now,
	}); err != nil {
		d.logf("notify: %v", err)
	}
	return true, d.step(ctx, session, core.Event{Kind: core.EvAttemptSucceeded, Incident: session.Incident}, now, "candidate", fmt.Sprintf("#%d promoted", top.Number))
}

// modelSearch is phase 3: ask the model to pick a PR, then apply it the same
// way phase 2 does.
func (d *Daemon) modelSearch(ctx context.Context, session core.Session, now time.Time) (bool, error) {
	failure, err := d.currentFailure(ctx)
	if err != nil {
		return true, d.failAttempt(ctx, session, now, "read failure: "+err.Error())
	}
	number, err := d.Model.Select(ctx, failure, d.Adapter.Upstreams())
	if err != nil {
		return true, d.failAttempt(ctx, session, now, "model search: "+err.Error())
	}
	if number == 0 {
		return true, d.failAttempt(ctx, session, now, "model found no related PR")
	}
	if d.Candidates == nil {
		return true, d.failAttempt(ctx, session, now, fmt.Sprintf("model chose #%d; applying is not wired", number))
	}
	if err := d.Candidates.Apply(ctx, session.Incident, number); err != nil {
		return true, d.failAttempt(ctx, session, now, fmt.Sprintf("model PR #%d rejected: %v", number, err))
	}
	return true, d.step(ctx, session, core.Event{Kind: core.EvAttemptSucceeded, Incident: session.Incident}, now, "model-search", fmt.Sprintf("#%d promoted", number))
}

// patch is phase 4: author, test and promote, feeding a production error back
// when a promoted patch is rolled back.
func (d *Daemon) patch(ctx context.Context, session core.Session, now time.Time) (bool, error) {
	if err := d.Patcher.Patch(ctx, session.Incident, session.LastProductionError); err != nil {
		return true, d.failAttempt(ctx, session, now, "patch: "+err.Error())
	}
	return true, d.step(ctx, session, core.Event{Kind: core.EvAttemptSucceeded, Incident: session.Incident}, now, "patch", "promoted")
}

// currentFailure reads the newest failure from the adapter.
func (d *Daemon) currentFailure(ctx context.Context) (ports.Failure, error) {
	list, err := d.Adapter.Failures(ctx, time.Now().AddDate(0, 0, -1))
	if err != nil {
		return ports.Failure{}, fmt.Errorf("read failures: %w", err)
	}
	if len(list) == 0 {
		return ports.Failure{}, errors.New("no failure recorded")
	}
	return list[0], nil
}

func (d *Daemon) threshold() float64 {
	if d.Threshold > 0 {
		return d.Threshold
	}
	return upstream.DefaultThreshold
}

// notWired records a failure for a phase whose action is not implemented yet, so
// the loop keeps its budget accounting instead of spinning.
func (d *Daemon) notWired(ctx context.Context, session core.Session, now time.Time) (bool, error) {
	detail := "phase " + session.Phase.String() + " is not wired yet"
	if err := d.notify(ctx, ports.Event{
		Incident: session.Incident, Phase: session.Phase.String(),
		Outcome: "blocked", Detail: detail, At: now,
	}); err != nil {
		d.logf("notify: %v", err)
	}
	return true, d.failAttempt(ctx, session, now, detail)
}

func (d *Daemon) failAttempt(ctx context.Context, session core.Session, now time.Time, detail string) error {
	return d.step(ctx, session, core.Event{Kind: core.EvAttemptFailed, Incident: session.Incident}, now, "attempt", detail)
}

// step advances the machine, saves it and writes one audit line.
func (d *Daemon) step(ctx context.Context, session core.Session, event core.Event, now time.Time, action, detail string) error {
	next, act, err := core.Step(session, event, now, d.config().Budgets)
	if err != nil {
		return fmt.Errorf("step: %w", err)
	}
	if err := d.Store.Save(next); err != nil {
		return fmt.Errorf("save session: %w", err)
	}
	if err := d.Store.Audit(store.Entry{
		Phase: session.Phase.String(), Action: action, Outcome: event.Kind.String(),
		Incident: next.Incident, Detail: detail,
	}); err != nil {
		d.logf("audit: %v", err)
	}
	if act.Kind == core.ActNotify && act.Detail != "" {
		if err := d.notify(ctx, ports.Event{Incident: act.Incident, Phase: act.Phase.String(), Outcome: act.Kind.String(), Detail: act.Detail, At: now}); err != nil {
			d.logf("notify: %v", err)
		}
	}
	if d.config().AuditKeep > 0 {
		if err := d.Store.Prune(d.config().AuditKeep); err != nil {
			d.logf("prune: %v", err)
		}
	}
	return nil
}

func (d *Daemon) notify(ctx context.Context, event ports.Event) error {
	if err := d.Adapter.Notify(ctx, event); err != nil {
		return fmt.Errorf("notify: %w", err)
	}
	return nil
}

func (d *Daemon) failureDetail(health ports.Health) string {
	if health.Failure == nil {
		return "probe failed"
	}
	return string(health.Failure.Class) + ": " + health.Failure.Signature
}

func (d *Daemon) config() Config {
	if d.Config.PollInterval == 0 {
		return DefaultConfig()
	}
	return d.Config
}

func (d *Daemon) now() time.Time {
	if d.Now != nil {
		return d.Now()
	}
	return time.Now()
}

func (d *Daemon) pullInterval() time.Duration { return d.config().PollInterval }

func (d *Daemon) logf(format string, args ...any) {
	if d.Log == nil {
		return
	}
	_, _ = fmt.Fprintf(d.Log, format+"\n", args...)
}
