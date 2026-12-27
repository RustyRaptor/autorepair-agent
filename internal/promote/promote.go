// Package promote applies a candidate to a target and proves it before keeping
// it. The journal is written before anything changes, so a crash mid-promotion
// rolls back on the next start instead of trusting a half applied deploy.
package promote

import (
	"context"
	"errors"
	"fmt"
)

// Target is whatever can be deployed onto and health-checked.
type Target interface {
	// Current names what is deployed right now.
	Current(ctx context.Context) (string, error)
	// Apply makes the given revision live.
	Apply(ctx context.Context, revision string) error
	// Canary proves the live target works; the error text is the production
	// failure a later model attempt needs.
	Canary(ctx context.Context) error
}

// Record is the promotion journal: what was live and what was tried.
type Record struct {
	Incident  string `json:"incident"`
	Previous  string `json:"previous"`
	Candidate string `json:"candidate"`
}

// Journal stores the record durably before a promotion is applied.
type Journal interface {
	Save(ctx context.Context, record Record) error
	Load(ctx context.Context) (Record, bool, error)
	Clear(ctx context.Context) error
}

// Outcome is what happened to one promotion.
type Outcome struct {
	Promoted bool
	// ProductionError is the canary failure text when the candidate rolled back.
	ProductionError string
}

// Promote journals, applies, canaries and rolls back on failure.
func Promote(ctx context.Context, target Target, journal Journal, incident, candidate string) (Outcome, error) {
	previous, err := target.Current(ctx)
	if err != nil {
		return Outcome{}, fmt.Errorf("read current revision: %w", err)
	}
	if err := journal.Save(ctx, Record{Incident: incident, Previous: previous, Candidate: candidate}); err != nil {
		return Outcome{}, fmt.Errorf("journal promotion: %w", err)
	}
	if err := target.Apply(ctx, candidate); err != nil {
		if rollbackErr := rollBack(ctx, target, journal, previous); rollbackErr != nil {
			return Outcome{}, rollbackErr
		}
		return Outcome{ProductionError: err.Error()}, fmt.Errorf("apply candidate: %w", err)
	}
	if canaryErr := target.Canary(ctx); canaryErr != nil {
		if rollbackErr := rollBack(ctx, target, journal, previous); rollbackErr != nil {
			return Outcome{ProductionError: canaryErr.Error()}, rollbackErr
		}
		return Outcome{ProductionError: canaryErr.Error()}, nil
	}
	if err := journal.Clear(ctx); err != nil {
		return Outcome{}, fmt.Errorf("clear journal: %w", err)
	}
	return Outcome{Promoted: true}, nil
}

// Recover rolls back a promotion a crash interrupted. It is safe to call on
// every start: with no journal record it does nothing.
func Recover(ctx context.Context, target Target, journal Journal) error {
	record, ok, err := journal.Load(ctx)
	if err != nil {
		return fmt.Errorf("read journal: %w", err)
	}
	if !ok {
		return nil
	}
	return rollBack(ctx, target, journal, record.Previous)
}

func rollBack(ctx context.Context, target Target, journal Journal, previous string) error {
	if previous == "" {
		return errors.New("journal has no previous revision to roll back to")
	}
	if err := target.Apply(ctx, previous); err != nil {
		return fmt.Errorf("roll back to %s: %w", previous, err)
	}
	if err := journal.Clear(ctx); err != nil {
		return fmt.Errorf("clear journal after rollback: %w", err)
	}
	return nil
}
