// Package ports defines what an adapter must supply. The framework never knows
// what a target is; it only calls these interfaces. Nothing here does I/O.
package ports

import (
	"context"
	"time"
)

// FailureClass routes an incident to the right phase. A client-side failure is
// not a solver bug and must not trigger an upstream code search.
type FailureClass string

const (
	// ClassClient is the playback client failing: update or restart, never search.
	ClassClient FailureClass = "client-failure"
	// ClassChallenge is the solver failing: search upstream issues and PRs.
	ClassChallenge FailureClass = "challenge-failure"
	// ClassUnknown could not be classified; treated like a challenge failure.
	ClassUnknown FailureClass = "unknown"
)

// Failure is one normalised error report from the target.
type Failure struct {
	Class     FailureClass      `json:"class"`
	Text      string            `json:"text"`
	Signature string            `json:"signature"`
	Meta      map[string]string `json:"meta,omitempty"`
}

// Health is the result of a real probe of the target.
type Health struct {
	OK      bool
	Failure *Failure
}

// RemedyKind says what a remedy does, so the framework can order and report it.
type RemedyKind string

const (
	// RemedyUpdate installs available updates.
	RemedyUpdate RemedyKind = "update"
	// RemedyRestart restarts a process or container.
	RemedyRestart RemedyKind = "restart"
	// RemedyCache clears a cache.
	RemedyCache RemedyKind = "cache"
	// RemedyCustom is anything else an adapter declares.
	RemedyCustom RemedyKind = "custom"
)

// Remedy is one deterministic action the adapter can apply.
type Remedy struct {
	Name        string
	Kind        RemedyKind
	Description string
}

// Upstream is a repository whose issues and PRs may hold a fix.
type Upstream struct {
	Owner string
	Name  string
}

// Workspace is a checkout a sandbox may read, plus how to test it.
type Workspace struct {
	Dir         string
	TestCommand []string
	// ChangeSurface is the list of paths a patch may touch, relative to Dir.
	ChangeSurface []string
}

// Event is what the target told the framework, for the notification channel.
type Event struct {
	Incident string
	Phase    string
	Outcome  string
	Detail   string
	At       time.Time
}

// Waiter is implemented by adapters whose remedies need a moment to settle
// (a container restart). The loop waits for readiness before re-probing.
type Waiter interface {
	WaitReady(ctx context.Context) error
}

// Adapter is the whole contract between the framework and one target.
type Adapter interface {
	// Name identifies the adapter in logs and state.
	Name() string
	// Probe performs a real health check of the target.
	Probe(ctx context.Context) (Health, error)
	// Failures returns the normalised errors observed since a timestamp.
	Failures(ctx context.Context, since time.Time) ([]Failure, error)
	// Remedies lists the deterministic actions in the order to try them.
	Remedies() []Remedy
	// Apply carries out one remedy.
	Apply(ctx context.Context, remedy Remedy) error
	// Upstreams lists the repositories to search for a fix.
	Upstreams() []Upstream
	// Workspace prepares a checkout of the target for a sandbox run.
	Workspace(ctx context.Context, failure Failure) (Workspace, error)
	// Notify reports an event to the single notification channel.
	Notify(ctx context.Context, event Event) error
}
