package store

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/RustyRaptor/autorepair-agent/internal/core"
)

func TestFreshStoreHasAFreshSession(t *testing.T) {
	s := New(t.TempDir())
	session, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if session.Version != core.SessionVersion || session.Phase != core.PhaseDetect {
		t.Fatalf("session %+v", session)
	}
}

func TestSaveThenLoadRoundTrips(t *testing.T) {
	s := New(t.TempDir())
	want := core.Session{
		Version: core.SessionVersion, Phase: core.PhaseRecover, Attempts: 2, Incident: "inc-9",
		NextDue: time.Date(2026, 12, 27, 1, 0, 0, 0, time.UTC), ConsecutiveFailures: 3,
	}
	if err := s.Save(want); err != nil {
		t.Fatal(err)
	}
	got, err := s.Load()
	if err != nil {
		t.Fatal(err)
	}
	if got.Phase != want.Phase || got.Attempts != want.Attempts || got.Incident != want.Incident || !got.NextDue.Equal(want.NextDue) {
		t.Fatalf("got %+v want %+v", got, want)
	}
	if _, err := os.Stat(filepath.Join(s.Dir, "session.json.tmp")); !os.IsNotExist(err) {
		t.Fatal("temp file left behind: the write is not atomic")
	}
}

func TestUnknownVersionIsRefused(t *testing.T) {
	s := New(t.TempDir())
	if err := os.WriteFile(filepath.Join(s.Dir, "session.json"), []byte(`{"version":99,"phase":1}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(); err == nil {
		t.Fatal("unknown session version accepted")
	}
	if err := os.WriteFile(filepath.Join(s.Dir, "session.json"), []byte(`{not json`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Load(); err == nil {
		t.Fatal("corrupt session accepted")
	}
}

func TestAuditAppendsAndPrunes(t *testing.T) {
	s := New(t.TempDir())
	for i := 0; i < 5; i++ {
		if err := s.Audit(Entry{Phase: "detect", Action: "probe", Outcome: "ok", Detail: string(rune('a' + i))}); err != nil {
			t.Fatal(err)
		}
	}
	b, err := os.ReadFile(filepath.Join(s.Dir, "audit.log"))
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Count(string(b), "\n"); got != 5 {
		t.Fatalf("audit lines %d", got)
	}
	if err := s.Prune(2); err != nil {
		t.Fatal(err)
	}
	b, _ = os.ReadFile(filepath.Join(s.Dir, "audit.log"))
	lines := strings.Split(strings.TrimSpace(string(b)), "\n")
	if len(lines) != 2 || !strings.Contains(lines[1], `"detail":"e"`) {
		t.Fatalf("pruned log: %v", lines)
	}
	if err := s.Prune(0); err == nil {
		t.Fatal("zero keep accepted")
	}
	if err := New(t.TempDir()).Prune(3); err != nil {
		t.Fatalf("prune on an empty dir: %v", err)
	}
}
