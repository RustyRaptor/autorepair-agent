package upstream

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/RustyRaptor/autorepair-agent/internal/ports"
)

// GitHub reads issues and PRs from the REST API. A token is optional but raises
// the rate limit; it is injected by the caller, never stored here.
type GitHub struct {
	BaseURL string
	Token   string
	Client  *http.Client
}

// DefaultGitHub returns a client against api.github.com.
func DefaultGitHub(token string) *GitHub {
	return &GitHub{BaseURL: "https://api.github.com", Token: token, Client: &http.Client{Timeout: 30 * time.Second}}
}

type githubItem struct {
	Number int    `json:"number"`
	Title  string `json:"title"`
	Body   string `json:"body"`
	Pull   any    `json:"pull_request"`
}

// Recent returns issues and PRs updated since the given time.
func (g *GitHub) Recent(ctx context.Context, repo ports.Upstream, since time.Time) ([]Candidate, error) {
	url := fmt.Sprintf("%s/repos/%s/%s/issues?state=all&sort=updated&direction=desc&per_page=50",
		g.BaseURL, repo.Owner, repo.Name)
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, fmt.Errorf("github request: %w", err)
	}
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "autorepair-agent")
	if g.Token != "" {
		req.Header.Set("Authorization", "Bearer "+g.Token)
	}
	resp, err := g.Client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("github call: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("github status %d", resp.StatusCode)
	}
	var items []githubItem
	if err := json.NewDecoder(io.LimitReader(resp.Body, 4<<20)).Decode(&items); err != nil {
		return nil, fmt.Errorf("github decode: %w", err)
	}
	out := make([]Candidate, 0, len(items))
	for _, item := range items {
		out = append(out, Candidate{Number: item.Number, Title: item.Title, Body: clip(item.Body, 2000), IsPR: item.Pull != nil})
	}
	return out, nil
}

// Find matches a failure against every candidate in the given repositories.
func (g *GitHub) Find(ctx context.Context, failure ports.Failure, repos []ports.Upstream, threshold float64) ([]Matched, error) {
	hits := make([]Matched, 0)
	for _, repo := range repos {
		candidates, err := g.Recent(ctx, repo, time.Now().AddDate(0, 0, -30))
		if err != nil {
			return nil, err
		}
		hits = append(hits, Match(failure.Text, candidates, threshold)...)
	}
	return hits, nil
}

func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n]
}
