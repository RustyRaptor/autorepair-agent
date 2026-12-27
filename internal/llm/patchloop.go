package llm

import (
	"context"
	"fmt"
)

// PatchLoop is phase 4 as the daemon sees it: build a sandbox session, iterate
// until a patch passes, then hand the passing patch to Promote.
type PatchLoop struct {
	// Session builds a fresh sandbox session for one attempt.
	Session func(ctx context.Context, feedback string) (PatchSession, error)
	// Feedback seeds the first proposal with everything known before phase 4.
	Feedback func(incident, productionError string) string
	Budget   int
	Validate func(patch string) error
	Promote  func(ctx context.Context, patch string) error
}

// Patch implements the daemon's Patcher contract.
func (l *PatchLoop) Patch(ctx context.Context, incident, productionError string) error {
	if l.Session == nil || l.Promote == nil {
		return fmt.Errorf("patch loop is not configured")
	}
	sess, err := l.Session(ctx, feedbackOf(l, incident, productionError))
	if err != nil {
		return fmt.Errorf("open sandbox session: %w", err)
	}
	result, err := Iterate(ctx, sess, l.budget(), l.Validate)
	if err != nil {
		return err
	}
	if err := l.Promote(ctx, result.Patch); err != nil {
		return fmt.Errorf("promote patch: %w", err)
	}
	return nil
}

func (l *PatchLoop) budget() int {
	if l.Budget > 0 {
		return l.Budget
	}
	return 5
}

func feedbackOf(l *PatchLoop, incident, productionError string) string {
	if l.Feedback != nil {
		return l.Feedback(incident, productionError)
	}
	base := "incident " + incident + ": repair the failing solver."
	if productionError != "" {
		base += "\nThe last promoted patch failed in production with:\n" + productionError
	}
	return base
}
