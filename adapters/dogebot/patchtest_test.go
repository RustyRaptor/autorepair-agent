package dogebot

import (
	"context"
	"errors"
	"strings"
	"testing"
)

func tester(run Runner) *PatchTester {
	return &PatchTester{Run: run, Workspace: "/tmp/ws", TestCommand: []string{"bun", "test"}}
}

func TestApplyAndTestAppliesRunsAndResets(t *testing.T) {
	var calls []string
	run := func(_ context.Context, name string, args ...string) ([]byte, error) {
		calls = append(calls, name+" "+strings.Join(args, " "))
		return []byte("PASS: 12 players"), nil
	}
	if err := tester(run).ApplyAndTest(context.Background(), "diff --git a/x b/x\n"); err != nil {
		t.Fatal(err)
	}
	joined := strings.Join(calls, " | ")
	for _, want := range []string{"git -C /tmp/ws apply --check -", "git -C /tmp/ws apply -", "bun test", "git -C /tmp/ws checkout -- ."} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in %q", want, joined)
		}
	}
}

func TestApplyAndTestRejectsAPatchThatDoesNotApply(t *testing.T) {
	run := func(_ context.Context, name string, args ...string) ([]byte, error) {
		if strings.Contains(strings.Join(args, " "), "--check") {
			return nil, errors.New("context does not apply")
		}
		return nil, nil
	}
	if err := tester(run).ApplyAndTest(context.Background(), "diff"); err == nil {
		t.Fatal("a patch that does not apply was accepted")
	}
}

func TestApplyAndTestReportsFailingTests(t *testing.T) {
	run := func(_ context.Context, name string, args ...string) ([]byte, error) {
		if name == "bun" {
			return []byte("Regression: 05a4ffc0-main-n"), errors.New("exit status 1")
		}
		return nil, nil
	}
	err := tester(run).ApplyAndTest(context.Background(), "diff")
	if err == nil || !strings.Contains(err.Error(), "Regression") {
		t.Fatalf("test output not reported: %v", err)
	}
}

func TestApplyAndTestNeedsConfiguration(t *testing.T) {
	if err := (&PatchTester{}).ApplyAndTest(context.Background(), "d"); err == nil {
		t.Fatal("unconfigured tester accepted a patch")
	}
}
