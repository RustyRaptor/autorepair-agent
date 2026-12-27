package dogebot

import (
	"context"
	"fmt"
	"strings"
)

// Completer is the model call phase 4 needs.
type Completer interface {
	Complete(ctx context.Context, prompt string) (string, error)
}

// PatchSession is one phase-4 sandbox attempt: ask the model for a diff, apply
// it to the workspace, run the target's tests.
type PatchSession struct {
	Client      Completer
	Run         Runner
	Workspace   string
	TestCommand []string
	Prompt      string
}

// Propose asks the model for a diff and pulls it out of the reply.
func (s *PatchSession) Propose(ctx context.Context, feedback string) (string, error) {
	if s.Client == nil {
		return "", fmt.Errorf("patch session has no model")
	}
	answer, err := s.Client.Complete(ctx, s.Prompt+feedback)
	if err != nil {
		return "", fmt.Errorf("model proposal: %w", err)
	}
	diff, ok := ExtractDiff(answer)
	if !ok {
		return "", fmt.Errorf("model returned no diff block")
	}
	return diff, nil
}

// Apply resets the workspace and applies the diff.
func (s *PatchSession) Apply(ctx context.Context, patch string) error {
	if s.Run == nil {
		s.Run = defaultRunner
	}
	s.reset(ctx)
	return writeAndApply(ctx, s.Run, s.Workspace, patch)
}

// Test runs the workspace test command and returns its combined output.
func (s *PatchSession) Test(ctx context.Context) (string, error) {
	if len(s.TestCommand) == 0 {
		return "", fmt.Errorf("no test command configured")
	}
	out, err := s.Run(ctx, s.TestCommand[0], s.TestCommand[1:]...)
	if err != nil {
		return string(out), fmt.Errorf("tests failed: %w", err)
	}
	return string(out), nil
}

func (s *PatchSession) reset(ctx context.Context) {
	if _, err := s.Run(ctx, "git", "-C", s.Workspace, "checkout", "--", "."); err != nil {
		return
	}
}

// ExtractDiff returns the first ```diff fenced block in a model answer.
func ExtractDiff(answer string) (string, bool) {
	start := strings.Index(answer, "```diff")
	if start < 0 {
		return "", false
	}
	body := answer[start+len("```diff"):]
	if nl := strings.IndexByte(body, '\n'); nl >= 0 {
		body = body[nl+1:]
	}
	end := strings.Index(body, "```")
	if end < 0 {
		return "", false
	}
	diff := strings.TrimSpace(body[:end])
	if !strings.HasPrefix(diff, "diff --git ") {
		return "", false
	}
	return diff, true
}
