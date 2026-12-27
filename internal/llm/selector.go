package llm

import (
	"context"
	"fmt"
	"time"

	"github.com/RustyRaptor/autorepair-agent/internal/ports"
	"github.com/RustyRaptor/autorepair-agent/internal/upstream"
)

// RecentSource lists recent issues and PRs for one repository.
type RecentSource interface {
	Recent(ctx context.Context, repo ports.Upstream, since time.Time) ([]upstream.Candidate, error)
}

// Selector is phase 3: it asks the model which upstream PR fits the failure.
// It reads only the candidate list the controller fetched; the model has no
// tools here, so it cannot wander.
type Selector struct {
	Client *Client
	Source RecentSource
	// Days is how far back to look; zero means 30.
	Days int
}

// Select implements the daemon's ModelSearch contract.
func (s *Selector) Select(ctx context.Context, failure ports.Failure, repos []ports.Upstream) (int, error) {
	if s.Client == nil || s.Source == nil {
		return 0, fmt.Errorf("model search is not configured")
	}
	since := time.Now().AddDate(0, 0, -s.days())
	candidates := make([]upstream.Candidate, 0, 30)
	for _, repo := range repos {
		got, err := s.Source.Recent(ctx, repo, since)
		if err != nil {
			return 0, fmt.Errorf("list candidates: %w", err)
		}
		candidates = append(candidates, got...)
	}
	if len(candidates) == 0 {
		return 0, fmt.Errorf("no upstream candidates to choose from")
	}
	prompt := SearchPrompt(upstream.Candidate{Title: failure.Signature, Body: failure.Text}, candidates)
	answer, err := s.Client.Complete(ctx, prompt)
	if err != nil {
		return 0, fmt.Errorf("model call: %w", err)
	}
	return ParseSelection(answer)
}

func (s *Selector) days() int {
	if s.Days > 0 {
		return s.Days
	}
	return 30
}
