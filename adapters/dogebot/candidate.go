package dogebot

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// CandidateBuilder turns the tested workspace into a candidate image and
// promotes it through the journaled quadlet promotion.
type CandidateBuilder struct {
	Run       Runner
	Workspace string
	// SolverPath is the one file a candidate may change, relative to Workspace.
	SolverPath string
	// BaseImage is the cipher image the candidate layers on top of.
	BaseImage string
	Quadlet   *Quadlet
	Journal   FileJournal
	Now       func() time.Time
}

// Promote builds the candidate and hands it to the quadlet promotion.
func (b *CandidateBuilder) Promote(ctx context.Context, incident string) error {
	if b.Quadlet == nil || b.BaseImage == "" || b.SolverPath == "" {
		return fmt.Errorf("candidate builder is not configured")
	}
	if b.Run == nil {
		b.Run = defaultRunner
	}
	image, err := b.build(ctx)
	if err != nil {
		return err
	}
	ok, err := b.Quadlet.Promote(ctx, b.Journal, incident, image)
	if err != nil {
		return fmt.Errorf("promote candidate: %w", err)
	}
	if !ok {
		return fmt.Errorf("candidate rolled back after promotion")
	}
	return nil
}

// build lays the patched solver over the base image and returns the new tag.
func (b *CandidateBuilder) build(ctx context.Context) (string, error) {
	build, err := os.MkdirTemp("", "autorepair-candidate-")
	if err != nil {
		return "", fmt.Errorf("build dir: %w", err)
	}
	defer func() { _ = os.RemoveAll(build) }()
	solver, err := os.ReadFile(filepath.Join(b.Workspace, b.SolverPath))
	if err != nil {
		return "", fmt.Errorf("read candidate solver: %w", err)
	}
	if err := os.WriteFile(filepath.Join(build, "solvers.ts"), solver, 0o600); err != nil { //nolint:gosec // approved: ziad 2026-12-22 build dir is a temp dir the controller just created
		return "", fmt.Errorf("stage candidate solver: %w", err)
	}
	containerfile := fmt.Sprintf("FROM %s\nCOPY --chown=1000:1000 solvers.ts /app/%s\n", b.BaseImage, b.SolverPath)
	if err := os.WriteFile(filepath.Join(build, "Containerfile"), []byte(containerfile), 0o600); err != nil {
		return "", fmt.Errorf("stage containerfile: %w", err)
	}
	image := fmt.Sprintf("localhost/dogebot-yt-cipher:autorepair-%s", b.now().UTC().Format("20060102t150405"))
	if _, err := b.Run(ctx, "podman", "build", "--pull=never", "-t", image, build); err != nil {
		return "", fmt.Errorf("build candidate: %w", err)
	}
	return image, nil
}

func (b *CandidateBuilder) now() time.Time {
	if b.Now != nil {
		return b.Now()
	}
	return time.Now()
}
