package dogebot

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeCompleter struct{ answer string }

func (f *fakeCompleter) Complete(context.Context, string) (string, error) { return f.answer, nil }

func TestExtractDiffPullsTheFencedBlock(t *testing.T) {
	answer := "Here is the fix:\n```diff\ndiff --git a/x b/x\n+new\n```\n"
	diff, ok := ExtractDiff(answer)
	if !ok || !strings.HasPrefix(diff, "diff --git") {
		t.Fatalf("diff %q ok %v", diff, ok)
	}
	for _, bad := range []string{"no fence", "```diff\nnot a diff\n```", ""} {
		if _, ok := ExtractDiff(bad); ok {
			t.Fatalf("accepted %q", bad)
		}
	}
}

func TestPatchSessionProposesAndApplies(t *testing.T) {
	var calls []string
	run := func(_ context.Context, name string, args ...string) ([]byte, error) {
		calls = append(calls, name+" "+strings.Join(args, " "))
		return []byte("PASS"), nil
	}
	s := &PatchSession{
		Client: &fakeCompleter{answer: "```diff\ndiff --git a/x b/x\n+new\n```"},
		Run:    run, Workspace: "/tmp/ws", TestCommand: []string{"bun", "test"}, Prompt: "fix it",
	}
	diff, err := s.Propose(context.Background(), "")
	if err != nil || !strings.Contains(diff, "diff --git") {
		t.Fatalf("propose %q err %v", diff, err)
	}
	if err := s.Apply(context.Background(), diff); err != nil {
		t.Fatal(err)
	}
	if out, err := s.Test(context.Background()); err != nil || !strings.Contains(out, "PASS") {
		t.Fatalf("test %q err %v", out, err)
	}
	joined := strings.Join(calls, " | ")
	if !strings.Contains(joined, "git -C /tmp/ws apply") || !strings.Contains(joined, "bun test") {
		t.Fatalf("calls %q", joined)
	}
}

func TestPatchSessionFailsWithoutAModelOrTests(t *testing.T) {
	if _, err := (&PatchSession{}).Propose(context.Background(), ""); err == nil {
		t.Fatal("session without a model proposed a patch")
	}
	s := &PatchSession{Run: func(context.Context, string, ...string) ([]byte, error) { return nil, errors.New("x") }}
	if _, err := s.Test(context.Background()); err == nil {
		t.Fatal("missing test command accepted")
	}
}
