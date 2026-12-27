package promote

import (
	"context"
	"errors"
	"testing"
)

type fakeTarget struct {
	current   string
	applied   []string
	canaryErr error
	applyErr  error
}

func (f *fakeTarget) Current(context.Context) (string, error) { return f.current, nil }
func (f *fakeTarget) Apply(_ context.Context, rev string) error {
	if f.applyErr != nil && rev != f.current {
		return f.applyErr
	}
	f.applied = append(f.applied, rev)
	f.current = rev
	return nil
}
func (f *fakeTarget) Canary(context.Context) error { return f.canaryErr }

type memJournal struct {
	record Record
	has    bool
}

func (j *memJournal) Save(_ context.Context, r Record) error { j.record, j.has = r, true; return nil }

func (j *memJournal) Load(context.Context) (Record, bool, error) {
	return j.record, j.has, nil
}
func (j *memJournal) Clear(context.Context) error { j.has = false; return nil }

func TestSuccessfulPromotionKeepsTheCandidate(t *testing.T) {
	tgt := &fakeTarget{current: "old"}
	j := &memJournal{}
	out, err := Promote(context.Background(), tgt, j, "inc", "new")
	if err != nil || !out.Promoted {
		t.Fatalf("outcome %+v err %v", out, err)
	}
	if tgt.current != "new" || j.has {
		t.Fatalf("target %q journal open %v", tgt.current, j.has)
	}
}

func TestCanaryFailureRollsBackAndReturnsProductionError(t *testing.T) {
	tgt := &fakeTarget{current: "old", canaryErr: errors.New("playback still failing: trace x")}
	j := &memJournal{}
	out, err := Promote(context.Background(), tgt, j, "inc", "new")
	if err != nil {
		t.Fatalf("rollback should not be an error: %v", err)
	}
	if out.Promoted || out.ProductionError == "" {
		t.Fatalf("expected a rolled back outcome: %+v", out)
	}
	if tgt.current != "old" || j.has {
		t.Fatalf("target %q journal open %v", tgt.current, j.has)
	}
	if len(tgt.applied) != 2 || tgt.applied[0] != "new" || tgt.applied[1] != "old" {
		t.Fatalf("applied order %v", tgt.applied)
	}
}

func TestApplyFailureRollsBack(t *testing.T) {
	tgt := &fakeTarget{current: "old", applyErr: errors.New("restart failed")}
	j := &memJournal{}
	out, err := Promote(context.Background(), tgt, j, "inc", "new")
	if err == nil {
		t.Fatal("apply failure not reported")
	}
	if out.ProductionError == "" || tgt.current != "old" {
		t.Fatalf("not rolled back: %+v target %q", out, tgt.current)
	}
}

func TestRecoverRollsBackAnInterruptedPromotion(t *testing.T) {
	tgt := &fakeTarget{current: "new"}
	j := &memJournal{record: Record{Previous: "old", Candidate: "new"}, has: true}
	if err := Recover(context.Background(), tgt, j); err != nil {
		t.Fatal(err)
	}
	if tgt.current != "old" || j.has {
		t.Fatalf("recovery failed: %q journal %v", tgt.current, j.has)
	}
}

func TestRecoverWithoutAJournalDoesNothing(t *testing.T) {
	tgt := &fakeTarget{current: "old"}
	if err := Recover(context.Background(), tgt, &memJournal{}); err != nil {
		t.Fatal(err)
	}
	if len(tgt.applied) != 0 {
		t.Fatalf("touched the target with no journal: %v", tgt.applied)
	}
}
