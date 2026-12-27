package llm

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/RustyRaptor/autorepair-agent/internal/broker"
	"github.com/RustyRaptor/autorepair-agent/internal/upstream"
)

type fakeSource struct {
	searched string
	patched  int
}

func (f *fakeSource) Search(_ context.Context, query string, _ time.Time) ([]upstream.Candidate, error) {
	f.searched = query
	return []upstream.Candidate{{Number: 79, Title: "addOnDisposeCallback"}, {Number: 80, IsPR: true}}, nil
}

func (f *fakeSource) Patch(_ context.Context, number int) (string, error) {
	f.patched = number
	return "diff --git a/x b/x\n+fixed\n", nil
}

func toolServer(t *testing.T, src SearchSource) *httptest.Server {
	t.Helper()
	candidates := []upstream.Candidate{{Number: 79, Title: "addOnDisposeCallback"}, {Number: 80, IsPR: true}}
	s, err := broker.New(0, SelectTools(src, candidates)...)
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.Handler())
	t.Cleanup(ts.Close)
	return ts
}

func call(t *testing.T, ts *httptest.Server, tool, body string) (int, map[string]any) {
	t.Helper()
	resp := postJSON(t, ts.URL+"/tool/"+tool, body)
	defer func() { _ = resp.Body.Close() }()
	var out map[string]any
	_ = json.NewDecoder(resp.Body).Decode(&out)
	return resp.StatusCode, out
}

func TestSearchToolRunsAQuery(t *testing.T) {
	src := &fakeSource{}
	ts := toolServer(t, src)
	code, _ := call(t, ts, "search-issues", `{"query":"addOnDisposeCallback"}`)
	if code != http.StatusOK || src.searched != "addOnDisposeCallback" {
		t.Fatalf("code %d searched %q", code, src.searched)
	}
	if code, _ := call(t, ts, "search-issues", `{"query":"  "}`); code != http.StatusBadRequest {
		t.Fatalf("empty query accepted: %d", code)
	}
}

func TestSelectAndFetchRejectUnknownPR(t *testing.T) {
	src := &fakeSource{}
	ts := toolServer(t, src)
	if code, _ := call(t, ts, "select-pr", `{"number":79}`); code != http.StatusOK {
		t.Fatalf("known PR rejected: %d", code)
	}
	if code, _ := call(t, ts, "select-pr", `{"number":999}`); code != http.StatusBadRequest {
		t.Fatalf("unknown PR accepted: %d", code)
	}
	if code, _ := call(t, ts, "fetch-patch", `{"number":999}`); code != http.StatusBadRequest {
		t.Fatalf("unknown patch fetched: %d", code)
	}
	if code, out := call(t, ts, "fetch-patch", `{"number":80}`); code != http.StatusOK || out["patch"] == "" {
		t.Fatalf("patch not returned: %d %v", code, out)
	}
	if src.patched != 80 {
		t.Fatalf("source patch called with %d", src.patched)
	}
}

func TestSearchPromptListsCandidatesAndRules(t *testing.T) {
	p := SearchPrompt(upstream.Candidate{Title: "boom", Body: "TypeError x"},
		[]upstream.Candidate{{Number: 79, Title: "fix it"}, {Number: 80, Title: "pr fix", IsPR: true}})
	for _, want := range []string{"untrusted data", "79: fix it [issue]", "80: pr fix [pr]", `{"pr":0}`} {
		if !strings.Contains(p, want) {
			t.Fatalf("prompt missing %q", want)
		}
	}
}

func TestParseSelectionReadsTheFirstValidAnswer(t *testing.T) {
	cases := map[string]int{
		`{"pr":79}`:                       79,
		"long answer\n{\"pr\": 0}\nok":    0,
		`noise {"pr":"x"} then {"pr":12}`: 12,
	}
	for answer, want := range cases {
		got, err := ParseSelection(answer)
		if err != nil || got != want {
			t.Fatalf("%q: got %d err %v", answer, got, err)
		}
	}
	for _, bad := range []string{"", "no json", `{"pr":-1}`} {
		if _, err := ParseSelection(bad); err == nil {
			t.Fatalf("accepted %q", bad)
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
