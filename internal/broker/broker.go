// Package broker exposes a small set of tools to a sandbox that has no network
// of its own. Every call is validated, counted against a budget and answered by
// the controller; the sandbox never holds a credential or reaches a host itself.
package broker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"sync"
)

// Tool is one capability the sandbox may call by name.
type Tool struct {
	Name string
	// Handler receives the raw JSON arguments and returns a JSON-serialisable value.
	Handler func(ctx context.Context, args json.RawMessage) (any, error)
}

// Server serves tools over a Unix socket, with a call budget.
type Server struct {
	tools  map[string]Tool
	budget int
	mu     sync.Mutex
	calls  int
}

// New builds a server with the given tools and a total call budget. A budget
// of zero means unlimited (only for tests).
func New(budget int, tools ...Tool) (*Server, error) {
	s := &Server{tools: map[string]Tool{}, budget: budget}
	for _, t := range tools {
		if t.Name == "" || t.Handler == nil {
			return nil, errors.New("tool needs a name and a handler")
		}
		if _, dup := s.tools[t.Name]; dup {
			return nil, fmt.Errorf("duplicate tool %q", t.Name)
		}
		s.tools[t.Name] = t
	}
	return s, nil
}

// Handler is the HTTP surface: POST /tool/<name> with a JSON object body.
func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	for name, tool := range s.tools {
		mux.HandleFunc("/tool/"+name, s.wrap(tool))
	}
	return mux
}

func (s *Server) wrap(tool Tool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if !s.spend() {
			http.Error(w, "call budget exhausted", http.StatusTooManyRequests)
			return
		}
		var args json.RawMessage
		if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20)).Decode(&args); err != nil && err.Error() != "EOF" {
			http.Error(w, "invalid arguments", http.StatusBadRequest)
			return
		}
		value, err := tool.Handler(r.Context(), args)
		if err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		if err := json.NewEncoder(w).Encode(value); err != nil {
			http.Error(w, "encode failed", http.StatusInternalServerError)
		}
	}
}

// spend charges one call against the budget; false when it is spent.
func (s *Server) spend() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.budget > 0 && s.calls >= s.budget {
		return false
	}
	s.calls++
	return true
}

// Calls reports how many tool calls were served.
func (s *Server) Calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.calls
}

// Serve runs the HTTP server on an existing Unix listener until the context is
// done, then closes it.
func (s *Server) Serve(ctx context.Context, listener net.Listener) error {
	srv := &http.Server{Handler: s.Handler(), ReadHeaderTimeout: 10 * 1e9}
	done := make(chan error, 1)
	go func() { done <- srv.Serve(listener) }()
	select {
	case err := <-done:
		if errors.Is(err, http.ErrServerClosed) {
			return nil
		}
		return err
	case <-ctx.Done():
		_ = srv.Close()
		return nil
	}
}
