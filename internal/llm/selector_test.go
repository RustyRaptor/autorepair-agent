package llm

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/RustyRaptor/autorepair-agent/internal/ports"
	"github.com/RustyRaptor/autorepair-agent/internal/upstream"
)

func chatServer(t *testing.T, answer string, status int) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer k" {
			t.Errorf("key not sent: %q", r.Header.Get("Authorization"))
		}
		if status != http.StatusOK {
			http.Error(w, "no", status)
			return
		}
		body := `{"choices":[{"message":{"content":` + quote(answer) + `}}]}`
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv
}

func quote(s string) string {
	return `"` + strings.ReplaceAll(strings.ReplaceAll(s, `\`, `\\`), `"`, `\"`) + `"`
}

func TestCompleteSendsThePromptAndReturnsTheAnswer(t *testing.T) {
	srv := chatServer(t, `{"pr":0}`, http.StatusOK)
	c := &Client{Endpoint: srv.URL, Model: "m", Key: "k", HTTP: srv.Client()}
	got, err := c.Complete(context.Background(), "hello")
	if err != nil || got != `{"pr":0}` {
		t.Fatalf("got %q err %v", got, err)
	}
}

func TestCompleteFailsClosed(t *testing.T) {
	if _, err := (&Client{}).Complete(context.Background(), "x"); err == nil {
		t.Fatal("unconfigured client returned an answer")
	}
	srv := chatServer(t, "", http.StatusBadGateway)
	c := &Client{Endpoint: srv.URL, Model: "m", Key: "k", HTTP: srv.Client()}
	if _, err := c.Complete(context.Background(), "x"); err == nil {
		t.Fatal("upstream error hidden")
	}
}

type fakeRecent struct {
	items []upstream.Candidate
	err   error
}

func (f *fakeRecent) Recent(context.Context, ports.Upstream, time.Time) ([]upstream.Candidate, error) {
	return f.items, f.err
}

func TestSelectorReturnsTheChosenPR(t *testing.T) {
	srv := chatServer(t, "I think {\"pr\":79} fits", http.StatusOK)
	s := &Selector{
		Client: &Client{Endpoint: srv.URL, Model: "m", Key: "k", HTTP: srv.Client()},
		Source: &fakeRecent{items: []upstream.Candidate{{Number: 79, Title: "addOnDisposeCallback"}}},
	}
	got, err := s.Select(context.Background(), ports.Failure{Class: ports.ClassChallenge, Text: "TypeError", Signature: "addon"}, []ports.Upstream{{Owner: "yt-dlp", Name: "ejs"}})
	if err != nil || got != 79 {
		t.Fatalf("got %d err %v", got, err)
	}
}

func TestSelectorFailsWithoutCandidates(t *testing.T) {
	s := &Selector{Client: &Client{Endpoint: "http://x", Model: "m"}, Source: &fakeRecent{}}
	if _, err := s.Select(context.Background(), ports.Failure{}, nil); err == nil {
		t.Fatal("empty candidate set accepted")
	}
	s2 := &Selector{Client: &Client{Endpoint: "http://x", Model: "m"}, Source: &fakeRecent{err: errors.New("gh down")}}
	if _, err := s2.Select(context.Background(), ports.Failure{}, nil); err == nil {
		t.Fatal("source error hidden")
	}
}
