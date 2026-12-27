package llm

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeSession struct {
	patches  []string
	applied  []string
	feeds    []string
	failures int // how many Test calls fail before passing
	tests    int
}

func (f *fakeSession) Propose(_ context.Context, feedback string) (string, error) {
	f.feeds = append(f.feeds, feedback)
	if len(f.patches) == 0 {
		return "", errors.New("out of patches")
	}
	p := f.patches[0]
	f.patches = f.patches[1:]
	return p, nil
}

func (f *fakeSession) Apply(_ context.Context, patch string) error {
	if strings.Contains(patch, "BROKEN") {
		return errors.New("context does not apply")
	}
	f.applied = append(f.applied, patch)
	return nil
}

func (f *fakeSession) Test(context.Context) (string, error) {
	f.tests++
	if f.tests <= f.failures {
		return "Regression: 05a4ffc0-main-n", errors.New("tests failed")
	}
	return "PASS: 12 players", nil
}

func TestIterateStopsAtTheFirstPassingPatch(t *testing.T) {
	sess := &fakeSession{patches: []string{"diff --git good"}}
	res, err := Iterate(context.Background(), sess, 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Patch != "diff --git good" || res.Iterations != 1 || res.TestOutput != "PASS: 12 players" {
		t.Fatalf("result %+v", res)
	}
}

func TestIterateFeedsTestFailureIntoTheNextProposal(t *testing.T) {
	sess := &fakeSession{patches: []string{"diff one", "diff two"}, failures: 1}
	res, err := Iterate(context.Background(), sess, 3, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.Iterations != 2 || res.Patch != "diff two" {
		t.Fatalf("result %+v", res)
	}
	if len(sess.feeds) != 2 || sess.feeds[0] != "" || !strings.Contains(sess.feeds[1], "tests failed") {
		t.Fatalf("feedback %v", sess.feeds)
	}
}

func TestIterateFeedsRejectionAndApplyFailure(t *testing.T) {
	sess := &fakeSession{patches: []string{"BROKEN", "also broken"}}
	_, err := Iterate(context.Background(), sess, 2, func(p string) error {
		if strings.Contains(p, "also") {
			return errors.New("touches package.json")
		}
		return nil
	})
	if err == nil {
		t.Fatal("expected failure after the budget")
	}
	if !strings.Contains(sess.feeds[1], "did not apply") {
		t.Fatalf("apply failure not fed back: %q", sess.feeds[1])
	}
	sess2 := &fakeSession{patches: []string{"diff x", "diff y"}}
	if _, err := Iterate(context.Background(), sess2, 2, func(string) error {
		err := errors.New("touches package.json")
		for _, f := range sess2.feeds {
			_ = f
		}
		return err
	}); err == nil {
		t.Fatal("rejection should exhaust the budget")
	}
	if !strings.Contains(sess2.feeds[1], "rejected") || !strings.Contains(sess2.feeds[1], "package.json") {
		t.Fatalf("rejection reason not fed back: %q", sess2.feeds[1])
	}
}

func TestIterateRejectsZeroBudgetAndCancellation(t *testing.T) {
	if _, err := Iterate(context.Background(), &fakeSession{}, 0, nil); err == nil {
		t.Fatal("zero budget accepted")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := Iterate(ctx, &fakeSession{patches: []string{"x"}}, 2, nil); err == nil {
		t.Fatal("canceled context ignored")
	}
}
