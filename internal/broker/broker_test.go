package broker

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func echoTool() Tool {
	return Tool{Name: "echo", Handler: func(_ context.Context, args json.RawMessage) (any, error) {
		var in struct {
			Word string `json:"word"`
		}
		if err := json.Unmarshal(args, &in); err != nil {
			return nil, err
		}
		return map[string]string{"echo": in.Word}, nil
	}}
}

func TestToolAnswersAndCounts(t *testing.T) {
	s, err := New(2, echoTool())
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	resp := postJSON(t, ts.URL+"/tool/echo", `{"word":"hi"}`)
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status %d", resp.StatusCode)
	}
	var out map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	if out["echo"] != "hi" || s.Calls() != 1 {
		t.Fatalf("got %v calls %d", out, s.Calls())
	}
}

func TestCallBudgetIsEnforced(t *testing.T) {
	s, _ := New(1, echoTool())
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	for i, want := range []int{http.StatusOK, http.StatusTooManyRequests} {
		resp := postJSON(t, ts.URL+"/tool/echo", `{}`)
		_ = resp.Body.Close()
		if resp.StatusCode != want {
			t.Fatalf("call %d: status %d want %d", i, resp.StatusCode, want)
		}
	}
}

func TestUnknownToolAndWrongMethod(t *testing.T) {
	s, _ := New(0, echoTool())
	ts := httptest.NewServer(s.Handler())
	defer ts.Close()
	resp := getJSON(t, ts.URL+"/tool/echo")
	_ = resp.Body.Close()
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET status %d", resp.StatusCode)
	}
	resp2 := postJSON(t, ts.URL+"/tool/nope", `{}`)
	_ = resp2.Body.Close()
	if resp2.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown tool status %d", resp2.StatusCode)
	}
}

func TestNewRejectsBadTools(t *testing.T) {
	if _, err := New(0, Tool{Name: ""}); err == nil {
		t.Fatal("nameless tool accepted")
	}
	if _, err := New(0, echoTool(), echoTool()); err == nil {
		t.Fatal("duplicate tool accepted")
	}
}

func TestServeStopsOnContextCancel(t *testing.T) {
	s, _ := New(0, echoTool())
	dir := t.TempDir()
	var lc net.ListenConfig
	l, err := lc.Listen(context.Background(), "unix", dir+"/tools.sock")
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	if err := s.Serve(ctx, l); err != nil {
		t.Fatal(err)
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

func getJSON(t *testing.T, url string) *http.Response {
	t.Helper()
	req, err := http.NewRequestWithContext(context.Background(), http.MethodGet, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	return resp
}
