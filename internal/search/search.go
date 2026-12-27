// Package search exposes a brokered web search to a sandbox that has no network
// of its own. The query is validated and answered on the host by a configured
// search command (searxng-cli), and only the compact result crosses back.
package search

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"strings"

	"github.com/RustyRaptor/autorepair-agent/internal/broker"
)

// Runner executes the search command; injectable for tests.
type Runner func(ctx context.Context, args ...string) ([]byte, error)

// OSexec runs the binary on the host with a bounded deadline.
func OSexec(binary string) Runner {
	return func(ctx context.Context, args ...string) ([]byte, error) {
		out, err := exec.CommandContext(ctx, binary, args...).Output() //nolint:gosec // approved: ziad 2026-12-22 the search binary and args are controller-configured, not model-supplied
		if err != nil {
			return out, fmt.Errorf("%s: %w", binary, err)
		}
		return out, nil
	}
}

const (
	maxQuery   = 200
	maxResults = 4000
)

// Tool is the "web-search" tool: one query in, a truncated result list out.
func Tool(run Runner) broker.Tool {
	return broker.Tool{Name: "web-search", Handler: func(ctx context.Context, args json.RawMessage) (any, error) {
		var in struct {
			Query string `json:"query"`
			Limit int    `json:"limit"`
		}
		if err := json.Unmarshal(args, &in); err != nil {
			return nil, fmt.Errorf("web-search args: %w", err)
		}
		query := strings.TrimSpace(in.Query)
		if query == "" {
			return nil, errors.New("query is required")
		}
		if len(query) > maxQuery {
			return nil, errors.New("query too long")
		}
		if in.Limit <= 0 || in.Limit > 10 {
			in.Limit = 5
		}
		out, err := run(ctx, query, "--limit", fmt.Sprint(in.Limit))
		if err != nil {
			return nil, fmt.Errorf("search failed: %w", err)
		}
		return map[string]string{"query": query, "results": clip(string(out), maxResults)}, nil
	}}
}

func clip(s string, limit int) string {
	if len(s) <= limit {
		return s
	}
	return s[:limit] + "\n[truncated]"
}
