package upstream

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"regexp"
	"strings"
)

// Diff downloads the unified diff for a PR (the .diff media type).
func (g *GitHub) Diff(ctx context.Context, owner, name string, number int) (string, error) {
	url := fmt.Sprintf("%s/repos/%s/%s/pulls/%d", g.BaseURL, owner, name, number)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return "", fmt.Errorf("patch request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github.v3.diff")
	req.Header.Set("User-Agent", "autorepair-agent")
	if g.Token != "" {
		req.Header.Set("Authorization", "Bearer "+g.Token)
	}
	resp, err := g.Client.Do(req)
	if err != nil {
		return "", fmt.Errorf("patch call: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("patch status %d", resp.StatusCode)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if err != nil {
		return "", fmt.Errorf("patch read: %w", err)
	}
	return string(b), nil
}

// ValidatePatchSurface rejects a diff that touches anything outside the allowed
// paths, changes a file type or mode, or is not a git diff at all.
func ValidatePatchSurface(patch string, allowed []string) error {
	if strings.TrimSpace(patch) == "" {
		return errors.New("empty patch")
	}
	if len(patch) > 256*1024 {
		return errors.New("patch too large")
	}
	allowedSet := map[string]bool{}
	for _, p := range allowed {
		allowedSet[p] = true
	}
	seen := false
	for _, line := range strings.Split(patch, "\n") {
		if err := checkDiffHeader(line, allowedSet, &seen); err != nil {
			return err
		}
	}
	if !seen {
		return errors.New("not a git diff")
	}
	return nil
}

var diffHeader = regexp.MustCompile(`^diff --git a/(\S+) b/(\S+)$`)

func checkDiffHeader(line string, allowed map[string]bool, seen *bool) error {
	if m := diffHeader.FindStringSubmatch(line); m != nil {
		if m[1] != m[2] || !allowed[m[1]] {
			return fmt.Errorf("patch touches %q outside the change surface", m[1])
		}
		*seen = true
		return nil
	}
	for _, bad := range []string{"new file mode", "deleted file mode", "old mode", "new mode", "rename ", "copy ", "GIT binary patch", "Binary files"} {
		if strings.HasPrefix(strings.TrimSpace(line), bad) {
			return fmt.Errorf("patch changes file type or layout (%s)", bad)
		}
	}
	return nil
}
