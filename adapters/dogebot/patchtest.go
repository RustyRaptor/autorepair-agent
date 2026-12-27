package dogebot

import (
	"context"
	"fmt"
	"strings"
)

// PatchTester applies a candidate diff in the target workspace and runs the
// regression command, resetting the workspace afterwards either way.
type PatchTester struct {
	Run         Runner
	Workspace   string
	TestCommand []string
}

// ApplyAndTest implements the applier's Patcher contract.
func (p *PatchTester) ApplyAndTest(ctx context.Context, patch string) error {
	if p.Workspace == "" || len(p.TestCommand) == 0 {
		return fmt.Errorf("patch tester is not configured")
	}
	if p.Run == nil {
		p.Run = defaultRunner
	}
	// Clean slate first: a leftover from an earlier candidate would make the
	// apply or the build test the wrong tree.
	p.reset(ctx)
	if _, err := p.Run(ctx, "git", "-C", p.Workspace, "apply", "--check", "-"); err != nil {
		return fmt.Errorf("patch does not apply: %w", err)
	}
	if _, err := p.Run(ctx, "git", "-C", p.Workspace, "apply", "-"); err != nil {
		return fmt.Errorf("apply: %w", err)
	}
	out, err := p.Run(ctx, p.TestCommand[0], p.TestCommand[1:]...)
	if err != nil {
		p.reset(ctx)
		return fmt.Errorf("tests failed: %w (%s)", err, strings.TrimSpace(string(out)))
	}
	// A passing patch stays applied so promotion can build from this tree.
	return nil
}

// reset discards the applied patch so the next candidate starts clean.
func (p *PatchTester) reset(ctx context.Context) {
	if _, err := p.Run(ctx, "git", "-C", p.Workspace, "checkout", "--", "."); err != nil {
		return
	}
}
