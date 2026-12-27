// Package store persists the loop's durable session and an append-only audit
// log. Every write is atomic: a crash leaves either the old file or the new one.
package store

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/RustyRaptor/autorepair-agent/internal/core"
)

// Store owns one directory.
type Store struct{ Dir string }

// New returns a store rooted at dir.
func New(dir string) Store { return Store{Dir: dir} }

// Entry is one audit line: what was attempted and what happened.
type Entry struct {
	Phase    string `json:"phase"`
	Action   string `json:"action"`
	Outcome  string `json:"outcome"`
	Incident string `json:"incident,omitempty"`
	Detail   string `json:"detail,omitempty"`
}

// Load reads the session. A missing file is a fresh session, not an error.
func (s Store) Load() (core.Session, error) {
	path := filepath.Join(s.Dir, "session.json")
	b, err := os.ReadFile(path) //nolint:gosec // approved: ziad 2026-12-22 the state path is built from the store's own dir
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return core.Session{Version: core.SessionVersion}, nil
		}
		return core.Session{}, fmt.Errorf("read session: %w", err)
	}
	var session core.Session
	if err := json.Unmarshal(b, &session); err != nil {
		return core.Session{}, fmt.Errorf("decode session: %w", err)
	}
	if session.Version > core.SessionVersion {
		return core.Session{}, fmt.Errorf("unknown session version %d", session.Version)
	}
	return session, nil
}

// Save writes the session atomically.
func (s Store) Save(session core.Session) error {
	session.Version = core.SessionVersion
	b, err := json.MarshalIndent(session, "", "  ")
	if err != nil {
		return fmt.Errorf("encode session: %w", err)
	}
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return fmt.Errorf("state dir: %w", err)
	}
	path := filepath.Join(s.Dir, "session.json")
	if err := os.WriteFile(path+".tmp", b, 0o600); err != nil {
		return fmt.Errorf("write session: %w", err)
	}
	if err := os.Rename(path+".tmp", path); err != nil {
		return fmt.Errorf("replace session: %w", err)
	}
	return nil
}

// Audit appends one line to the audit log.
func (s Store) Audit(entry Entry) error {
	if err := os.MkdirAll(s.Dir, 0o700); err != nil {
		return fmt.Errorf("state dir: %w", err)
	}
	line, err := json.Marshal(entry)
	if err != nil {
		return fmt.Errorf("encode audit: %w", err)
	}
	f, err := os.OpenFile(filepath.Join(s.Dir, "audit.log"), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return fmt.Errorf("open audit log: %w", err)
	}
	defer func() { _ = f.Close() }()
	if _, err := f.Write(append(line, '\n')); err != nil {
		return fmt.Errorf("append audit: %w", err)
	}
	return nil
}

// Prune keeps the newest keep audit lines so disk use stays bounded.
func (s Store) Prune(keep int) error {
	if keep <= 0 {
		return errors.New("keep must be positive")
	}
	path := filepath.Join(s.Dir, "audit.log")
	f, err := os.Open(path) //nolint:gosec // approved: ziad 2026-12-22 the audit path is built from the store's own dir
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return fmt.Errorf("open audit log: %w", err)
	}
	lines := make([]string, 0, 256)
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for scanner.Scan() {
		lines = append(lines, scanner.Text())
	}
	scanErr := scanner.Err()
	_ = f.Close()
	if scanErr != nil {
		return fmt.Errorf("scan audit log: %w", scanErr)
	}
	if len(lines) <= keep {
		return nil
	}
	return writeLines(path, lines[len(lines)-keep:])
}

func writeLines(path string, lines []string) error {
	out, err := os.CreateTemp(filepath.Dir(path), "audit-*.tmp")
	if err != nil {
		return fmt.Errorf("temp audit file: %w", err)
	}
	w := bufio.NewWriter(out)
	for _, line := range lines {
		if _, err := w.WriteString(line + "\n"); err != nil {
			_ = out.Close()
			return fmt.Errorf("write audit line: %w", err)
		}
	}
	if err := w.Flush(); err != nil {
		_ = out.Close()
		return fmt.Errorf("flush audit: %w", err)
	}
	if err := out.Close(); err != nil {
		return fmt.Errorf("close audit: %w", err)
	}
	if err := os.Rename(out.Name(), path); err != nil {
		return fmt.Errorf("replace audit log: %w", err)
	}
	return nil
}
