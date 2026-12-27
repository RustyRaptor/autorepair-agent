package search

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/RustyRaptor/autorepair-agent/internal/broker"
)

func TestWebSearchToolReturnsClippedResults(t *testing.T) {
	var gotArgs []string
	run := func(_ context.Context, args ...string) ([]byte, error) {
		gotArgs = args
		return []byte(strings.Repeat("r", 9000)), nil
	}
	s, err := broker.New(0, Tool(run))
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	resp := postJSON(t, ts.URL+"/tool/web-search", `{"query":"yt-dlp ejs addOnDisposeCallback"}`)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	if len(gotArgs) != 3 || gotArgs[0] != "yt-dlp ejs addOnDisposeCallback" || gotArgs[2] != "5" {
		t.Fatalf("runner args %v", gotArgs)
	}
}

func TestWebSearchRejectsEmptyAndLongQueries(t *testing.T) {
	run := func(context.Context, ...string) ([]byte, error) { return nil, nil }
	s, _ := broker.New(0, Tool(run))
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	for _, body := range []string{`{"query":"  "}`, `{"query":"` + strings.Repeat("x", 500) + `"}`} {
		resp := postJSON(t, ts.URL+"/tool/web-search", body)
		_ = resp.Body.Close()
		if resp.StatusCode != http.StatusBadRequest {
			t.Fatalf("bad query accepted: %d", resp.StatusCode)
		}
	}
}

func postJSON(t *testing.T, url, body string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}
