package llm

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// PatchSession is the sandbox as phase 4 sees it: ask the model for a patch,
// apply it, run the tests. The controller owns the sandbox and the model call;
// this package only drives the loop.
type PatchSession interface {
	// Propose asks for a patch, given any feedback from the previous attempt.
	Propose(ctx context.Context, feedback string) (string, error)
	// Apply puts the patch into the sandbox workspace.
	Apply(ctx context.Context, patch string) error
	// Test runs the target's tests and returns their output; an error means the
	// tests failed and its text is the feedback for the next attempt.
	Test(ctx context.Context) (string, error)
}

// PatchResult is what the loop produced.
type PatchResult struct {
	Patch      string `json:"patch"`
	Iterations int    `json:"iterations"`
	TestOutput string `json:"test_output"`
}

// Iterate drives the phase-4 sandbox loop: propose, validate, apply, test, and
// on failure feed the test output back into the next proposal, up to budget
// iterations. A patch is only returned when it applied and the tests passed.
func Iterate(ctx context.Context, sess PatchSession, budget int, validate func(string) error) (PatchResult, error) {
	if budget <= 0 {
		return PatchResult{}, errors.New("iterate budget must be positive")
	}
	if validate == nil {
		validate = func(string) error { return nil }
	}
	feedback := ""
	var last PatchResult
	for i := 1; i <= budget; i++ {
		if err := ctx.Err(); err != nil {
			return last, fmt.Errorf("iteration %d canceled: %w", i, err)
		}
		got := oneAttempt(ctx, sess, validate, feedback)
		last.Iterations = i
		last.TestOutput = got.testOut
		if got.fatal != nil {
			return last, fmt.Errorf("iteration %d: %w", i, got.fatal)
		}
		if got.patch != "" {
			last.Patch = got.patch
			return last, nil
		}
		feedback = got.feedback
	}
	return last, fmt.Errorf("no passing patch after %d iterations", budget)
}

// attemptOutcome is one pass of the loop: either a passing patch, feedback for
// the next proposal, or a fatal error that ends the loop.
type attemptOutcome struct {
	patch    string
	testOut  string
	feedback string
	fatal    error
}

// oneAttempt proposes, checks, applies and tests one patch.
func oneAttempt(ctx context.Context, sess PatchSession, validate func(string) error, feedback string) attemptOutcome {
	patch, err := sess.Propose(ctx, feedback)
	if err != nil {
		return attemptOutcome{fatal: fmt.Errorf("propose: %w", err)}
	}
	if err := validate(patch); err != nil {
		return attemptOutcome{feedback: "the patch was rejected: " + err.Error()}
	}
	if err := sess.Apply(ctx, patch); err != nil {
		return attemptOutcome{feedback: "the patch did not apply: " + err.Error()}
	}
	testOut, testErr := sess.Test(ctx)
	if testErr != nil {
		return attemptOutcome{testOut: testOut, feedback: "the tests failed: " + strings.TrimSpace(testErr.Error()+testOut)}
	}
	return attemptOutcome{patch: patch, testOut: testOut}
}
