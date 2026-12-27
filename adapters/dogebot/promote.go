package dogebot

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/RustyRaptor/autorepair-agent/internal/promote"
)

// Quadlet is the cipher container unit the framework rewrites to promote.
type Quadlet struct {
	Path string
	Unit string
	Run  Runner
	// CanaryFunc proves playback after a restart. Injectable for tests.
	CanaryFunc func(ctx context.Context) error
}

// Current returns the image the cipher unit currently runs.
func (q *Quadlet) Current(_ context.Context) (string, error) {
	b, err := os.ReadFile(q.Path)
	if err != nil {
		return "", fmt.Errorf("read cipher unit: %w", err)
	}
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, "Image=") {
			return strings.TrimSpace(strings.TrimPrefix(line, "Image=")), nil
		}
	}
	return "", fmt.Errorf("%s has no Image line", q.Path)
}

// Apply rewrites the Image line, reloads systemd and restarts the cipher.
func (q *Quadlet) Apply(ctx context.Context, image string) error {
	b, err := os.ReadFile(q.Path)
	if err != nil {
		return fmt.Errorf("read cipher unit: %w", err)
	}
	lines := strings.Split(string(b), "\n")
	found := false
	for i, line := range lines {
		if strings.HasPrefix(line, "Image=") {
			lines[i] = "Image=" + image
			found = true
		}
	}
	if !found {
		return fmt.Errorf("%s has no Image line", q.Path)
	}
	if err := os.WriteFile(q.Path+".tmp", []byte(strings.Join(lines, "\n")), 0o600); err != nil { //nolint:gosec // approved: ziad 2026-12-22 the quadlet path is operator-configured
		return fmt.Errorf("write cipher unit: %w", err)
	}
	if err := os.Rename(q.Path+".tmp", q.Path); err != nil {
		return fmt.Errorf("replace cipher unit: %w", err)
	}
	if _, err := q.Run(ctx, "systemctl", "--user", "daemon-reload"); err != nil {
		return fmt.Errorf("daemon-reload: %w", err)
	}
	if _, err := q.Run(ctx, "systemctl", "--user", "restart", q.Unit); err != nil {
		return fmt.Errorf("restart %s: %w", q.Unit, err)
	}
	return nil
}

// Canary runs the injected playback check, or fails when none is configured.
func (q *Quadlet) Canary(ctx context.Context) error {
	if q.CanaryFunc == nil {
		return fmt.Errorf("no canary configured")
	}
	return q.CanaryFunc(ctx)
}

// FileJournal stores the promotion record next to the state directory.
type FileJournal struct{ Path string }

// Save writes the record before anything is applied.
func (j FileJournal) Save(_ context.Context, record promote.Record) error {
	b, err := json.MarshalIndent(record, "", "  ")
	if err != nil {
		return fmt.Errorf("encode journal: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(j.Path), 0o700); err != nil {
		return fmt.Errorf("journal dir: %w", err)
	}
	if err := os.WriteFile(j.Path+".tmp", b, 0o600); err != nil {
		return fmt.Errorf("write journal: %w", err)
	}
	if err := os.Rename(j.Path+".tmp", j.Path); err != nil {
		return fmt.Errorf("replace journal: %w", err)
	}
	return nil
}

// Load reads the record; ok is false when there is nothing pending.
func (j FileJournal) Load(_ context.Context) (promote.Record, bool, error) {
	var record promote.Record
	b, err := os.ReadFile(j.Path)
	if err != nil {
		if os.IsNotExist(err) {
			return record, false, nil
		}
		return record, false, fmt.Errorf("read journal: %w", err)
	}
	if err := json.Unmarshal(b, &record); err != nil {
		return record, false, fmt.Errorf("decode journal: %w", err)
	}
	return record, true, nil
}

// Clear removes a finished record.
func (j FileJournal) Clear(_ context.Context) error {
	if err := os.Remove(j.Path); err != nil && !os.IsNotExist(err) {
		return fmt.Errorf("clear journal: %w", err)
	}
	return nil
}

// Promote applies the quadlet promotion through the framework's journaled
// rollback, so a crash mid-promotion is undone on the next start.
func (q *Quadlet) Promote(ctx context.Context, journal FileJournal, incident, candidate string) (bool, error) {
	outcome, err := promote.Promote(ctx, q, journal, incident, candidate)
	if err != nil {
		return false, fmt.Errorf("promote %s: %w", candidate, err)
	}
	return outcome.Promoted, nil
}
