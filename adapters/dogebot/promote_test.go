package dogebot

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/RustyRaptor/autorepair-agent/internal/promote"
)

func quadlet(t *testing.T) (*Quadlet, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "dogebot-yt-cipher.container")
	if err := os.WriteFile(path, []byte("[Container]\nImage=old\nExec=x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	run := func(_ context.Context, name string, args ...string) ([]byte, error) {
		return []byte(strings.Join(append([]string{name}, args...), " ")), nil
	}
	return &Quadlet{Path: path, Unit: "dogebot-yt-cipher.service", Run: run}, path
}

func TestQuadletReadsAndRewritesTheImage(t *testing.T) {
	q, path := quadlet(t)
	ctx := context.Background()
	current, err := q.Current(ctx)
	if err != nil || current != "old" {
		t.Fatalf("current %q err %v", current, err)
	}
	if err := q.Apply(ctx, "localhost/candidate:1"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(b), "Image=localhost/candidate:1") || !strings.Contains(string(b), "Exec=x") {
		t.Fatalf("unit after apply: %s", b)
	}
	if _, err := q.Current(ctx); err != nil {
		t.Fatal(err)
	}
}

func TestQuadletRefusesAUnitWithoutAnImage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "unit.container")
	if err := os.WriteFile(path, []byte("[Container]\nExec=x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	q := &Quadlet{Path: path, Unit: "u.service", Run: func(context.Context, string, ...string) ([]byte, error) { return nil, nil }}
	if err := q.Apply(context.Background(), "x"); err == nil {
		t.Fatal("unit without Image accepted a promotion")
	}
}

func TestQuadletCanaryNeedsAConfiguredCheck(t *testing.T) {
	q, _ := quadlet(t)
	if err := q.Canary(context.Background()); err == nil {
		t.Fatal("bare quadlet passed its canary")
	}
	q.CanaryFunc = func(context.Context) error { return nil }
	if err := q.Canary(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestFileJournalRoundTrip(t *testing.T) {
	j := FileJournal{Path: filepath.Join(t.TempDir(), "promote.json")}
	ctx := context.Background()
	if _, ok, err := j.Load(ctx); err != nil || ok {
		t.Fatalf("empty journal: ok=%v err=%v", ok, err)
	}
	if err := j.Save(ctx, promote.Record{Previous: "old", Candidate: "new", Incident: "inc"}); err != nil {
		t.Fatal(err)
	}
	got, ok, err := j.Load(ctx)
	if err != nil || !ok || got.Previous != "old" {
		t.Fatalf("loaded %+v ok=%v err=%v", got, ok, err)
	}
	if err := j.Clear(ctx); err != nil {
		t.Fatal(err)
	}
	if _, ok, _ := j.Load(ctx); ok {
		t.Fatal("journal not cleared")
	}
}

func TestPromoteKeepsAPassingCandidateAndRollsBackAFailingOne(t *testing.T) {
	ctx := context.Background()
	q, path := quadlet(t)
	q.CanaryFunc = func(context.Context) error { return nil }
	j := FileJournal{Path: filepath.Join(t.TempDir(), "promote.json")}
	ok, err := q.Promote(ctx, j, "inc", "localhost/candidate:1")
	if err != nil || !ok {
		t.Fatalf("promote ok=%v err=%v", ok, err)
	}
	b, _ := os.ReadFile(path)
	if !strings.Contains(string(b), "Image=localhost/candidate:1") {
		t.Fatalf("candidate not live: %s", b)
	}

	q2, path2 := quadlet(t)
	q2.CanaryFunc = func(context.Context) error { return os.ErrDeadlineExceeded }
	if ok, err := q2.Promote(ctx, j, "inc", "localhost/candidate:2"); err != nil || ok {
		t.Fatalf("failing canary: ok=%v err=%v", ok, err)
	}
	b2, _ := os.ReadFile(path2)
	if !strings.Contains(string(b2), "Image=old") {
		t.Fatalf("failed canary must roll back: %s", b2)
	}
}
