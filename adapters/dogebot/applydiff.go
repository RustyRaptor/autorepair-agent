package dogebot

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
)

// writeAndApply writes a diff to a temp file and applies it in the workspace.
func writeAndApply(ctx context.Context, run Runner, workspace, patch string) error {
	file, err := os.CreateTemp("", "autorepair-*.patch")
	if err != nil {
		return fmt.Errorf("patch file: %w", err)
	}
	defer func() { _ = os.Remove(file.Name()) }()
	if _, err := file.WriteString(patch); err != nil {
		_ = file.Close()
		return fmt.Errorf("write patch: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("close patch: %w", err)
	}
	if _, err := run(ctx, "git", "-C", filepath.Clean(workspace), "apply", file.Name()); err != nil {
		return fmt.Errorf("git apply: %w", err)
	}
	return nil
}
