package dogebot

import (
	"context"
	"errors"
	"fmt"

	"github.com/RustyRaptor/autorepair-agent/internal/upstream"
)

// DiffFetcher returns the unified diff of an upstream pull request.
type DiffFetcher interface {
	Diff(ctx context.Context, owner, name string, number int) (string, error)
}

// Patcher applies a diff to the workspace and runs the target's tests.
type Patcher interface {
	ApplyAndTest(ctx context.Context, patch string) error
}

// Applier is the dogebot candidate applier: fetch the diff, check it stays on
// the change surface, then let the sandbox test it before it is promoted.
type Applier struct {
	Diffs   DiffFetcher
	Patcher Patcher
	// Promote makes a passing candidate live. Nil means not wired yet.
	Promote func(ctx context.Context, incident string, number int) error
	// Surface is the list of paths a patch may touch.
	Surface []string
}

// Apply implements the daemon's CandidateApplier contract.
func (a *Applier) Apply(ctx context.Context, incident string, number int) error {
	if a.Diffs == nil || a.Patcher == nil {
		return errors.New("candidate applier is not configured")
	}
	diff, err := a.Diffs.Diff(ctx, "yt-dlp", "ejs", number)
	if err != nil {
		return fmt.Errorf("fetch diff #%d: %w", number, err)
	}
	if err := upstream.ValidatePatchSurface(diff, a.surface()); err != nil {
		return fmt.Errorf("#%d rejected: %w", number, err)
	}
	if err := a.Patcher.ApplyAndTest(ctx, diff); err != nil {
		return fmt.Errorf("#%d failed its tests: %w", number, err)
	}
	if a.Promote == nil {
		return fmt.Errorf("#%d passed its tests but promotion is not wired", number)
	}
	if err := a.Promote(ctx, incident, number); err != nil {
		return fmt.Errorf("promote #%d: %w", number, err)
	}
	return nil
}

func (a *Applier) surface() []string {
	if len(a.Surface) > 0 {
		return a.Surface
	}
	return []string{"src/yt/solver/solvers.ts"}
}
