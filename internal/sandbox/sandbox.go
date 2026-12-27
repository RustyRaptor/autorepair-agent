// Package sandbox builds and runs the isolated containers a model works in:
// no network, no credentials, a read-only root and only a workspace and one
// Unix socket for tools.
package sandbox

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// Spec is everything a sandbox run needs. There is no field for a credential or
// a network route on purpose.
type Spec struct {
	Name      string
	Image     string
	Workspace string
	SocketDir string
	// ReadOnlyDir is mounted read-only, e.g. a target's own assets.
	ReadOnlyDir string
	Command     []string
	MemoryMB    int
	CPUs        int
	PIDs        int
}

// Exec runs one command in a directory; injectable for tests.
type Exec func(ctx context.Context, dir string, cmd string, args ...string) ([]byte, error)

// Args is the whole sandbox contract as argument list. Tests assert that no
// argument grants network or mounts a secret.
func Args(s Spec) ([]string, error) {
	if s.Name == "" || s.Image == "" || s.Workspace == "" || len(s.Command) == 0 {
		return nil, errors.New("sandbox needs a name, image, workspace and command")
	}
	if s.MemoryMB <= 0 {
		s.MemoryMB = 1024
	}
	if s.CPUs <= 0 {
		s.CPUs = 1
	}
	if s.PIDs <= 0 {
		s.PIDs = 128
	}
	args := []string{
		"run", "--rm", "--name", s.Name, "--network=none",
		"--read-only", "--cap-drop=all", "--security-opt=no-new-privileges",
		"--userns=keep-id", "--pids-limit", fmt.Sprint(s.PIDs),
		"--memory", fmt.Sprintf("%dm", s.MemoryMB), "--cpus", fmt.Sprint(s.CPUs),
		"--tmpfs=/tmp:rw,size=256m",
		"-v", s.Workspace + ":/work:rw,Z", "-w", "/work",
		"-e", "HOME=/tmp/home", "-e", "PI_TELEMETRY=0",
	}
	if s.SocketDir != "" {
		args = append(args, "-v", s.SocketDir+":/broker:rw,Z")
	}
	if s.ReadOnlyDir != "" {
		args = append(args, "-v", s.ReadOnlyDir+":/agent:ro,z")
	}
	args = append(args, s.Image)
	return append(args, s.Command...), nil
}

// Run starts the sandbox once and returns its output.
func Run(ctx context.Context, exec Exec, spec Spec) ([]byte, error) {
	args, err := Args(spec)
	if err != nil {
		return nil, err
	}
	out, err := exec(ctx, "", "podman", args...)
	if err != nil {
		return out, fmt.Errorf("sandbox %s: %w", spec.Name, err)
	}
	return out, nil
}

// SafeEnv reports whether any entry looks like a credential, so a spec that
// somehow carries one is refused instead of launched.
func SafeEnv(env []string) bool {
	for _, e := range env {
		key := strings.ToUpper(e)
		for _, bad := range []string{"TOKEN", "SECRET", "KEY", "PASSWORD"} {
			if strings.HasPrefix(key, bad) || strings.Contains(key, "_"+bad) {
				return false
			}
		}
	}
	return true
}
