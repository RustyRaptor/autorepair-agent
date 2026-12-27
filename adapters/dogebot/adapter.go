package dogebot

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/RustyRaptor/autorepair-agent/internal/ports"
)

// Config is everything the adapter needs to know about this target.
type Config struct {
	// Bot, Cipher and Lavalink are the container names.
	Bot      string
	Cipher   string
	Lavalink string
	// HealthDir is where the bot writes its health mailboxes (inside the bot).
	HealthDir string
	// WorkspaceDir is a checkout of the cipher source the sandbox may read.
	WorkspaceDir string
	// TestCommand runs the target's regression harness.
	TestCommand []string
	// WebhookURL is the single Discord channel for every phase (Q6).
	WebhookURL string
	// SolverPath is the one file a candidate may change, relative to the workspace.
	SolverPath string
	// BaseImage is the cipher image a candidate layers onto.
	BaseImage string
	// QuadletPath is the cipher container unit the promotion rewrites.
	QuadletPath string
	// QuadletUnit is the systemd unit name of that quadlet.
	QuadletUnit string
}

// Runner executes a host command; injectable for tests.
type Runner func(ctx context.Context, name string, args ...string) ([]byte, error)

// Poster sends one notification body; injectable for tests.
type Poster func(ctx context.Context, url string, body []byte) error

// Adapter is the dogebot music implementation of ports.Adapter.
type Adapter struct {
	cfg  Config
	run  Runner
	post Poster
	now  func() time.Time
}

// Option tweaks the adapter for tests.
type Option func(*Adapter)

// WithRunner replaces the host command runner.
func WithRunner(r Runner) Option { return func(a *Adapter) { a.run = r } }

// WithPoster replaces the notification sender.
func WithPoster(p Poster) Option { return func(a *Adapter) { a.post = p } }

// WithClock replaces the clock.
func WithClock(now func() time.Time) Option { return func(a *Adapter) { a.now = now } }

// New builds the adapter with the live defaults.
func New(cfg Config, opts ...Option) *Adapter {
	a := &Adapter{cfg: cfg, run: defaultRunner, post: defaultPoster, now: time.Now}
	for _, opt := range opts {
		opt(a)
	}
	return a
}

// Name identifies the adapter.
func (a *Adapter) Name() string { return "dogebot-music" }

// Remedies are the deterministic actions of phase 1, in the order to try them:
// restart the bot first (cheap, fixes a stuck player), then the cipher cache.
func (a *Adapter) Remedies() []ports.Remedy {
	return []ports.Remedy{
		{Name: "restart-bot", Kind: ports.RemedyRestart, Description: "restart the bot container"},
		{Name: "restart-cipher", Kind: ports.RemedyRestart, Description: "restart the EJS cipher container"},
		{Name: "clear-cipher-cache", Kind: ports.RemedyCache, Description: "drop cached player scripts"},
	}
}

// Apply carries out one remedy.
func (a *Adapter) Apply(ctx context.Context, remedy ports.Remedy) error {
	switch remedy.Name {
	case "restart-bot":
		_, err := a.run(ctx, "podman", "restart", a.cfg.Bot)
		return wrap("restart bot", err)
	case "restart-cipher":
		_, err := a.run(ctx, "podman", "restart", a.cfg.Cipher)
		return wrap("restart cipher", err)
	case "clear-cipher-cache":
		_, err := a.run(ctx, "podman", "exec", a.cfg.Cipher, "sh", "-c", "rm -rf /cache/*")
		return wrap("clear cipher cache", err)
	default:
		return fmt.Errorf("unknown remedy %q", remedy.Name)
	}
}

// Upstreams is where a fix for a challenge failure would come from.
func (a *Adapter) Upstreams() []ports.Upstream {
	return []ports.Upstream{{Owner: "yt-dlp", Name: "ejs"}}
}

// Workspace hands the sandbox a checkout and the regression command.
func (a *Adapter) Workspace(_ context.Context, _ ports.Failure) (ports.Workspace, error) {
	if a.cfg.WorkspaceDir == "" {
		return ports.Workspace{}, errors.New("no workspace directory configured")
	}
	return ports.Workspace{
		Dir:           a.cfg.WorkspaceDir,
		TestCommand:   a.cfg.TestCommand,
		ChangeSurface: []string{"src/yt/solver/solvers.ts"},
	}, nil
}

// Notify reports an event to the single Discord channel.
func (a *Adapter) Notify(ctx context.Context, event ports.Event) error {
	if a.cfg.WebhookURL == "" {
		return errors.New("no notification channel configured")
	}
	body, err := json.Marshal(map[string]string{
		"content": fmt.Sprintf("[autorepair] %s phase=%s outcome=%s %s",
			event.Incident, event.Phase, event.Outcome, event.Detail),
	})
	if err != nil {
		return fmt.Errorf("encode notification: %w", err)
	}
	return a.post(ctx, a.cfg.WebhookURL, body)
}

// Failure reads the bot's failure event and the Lavalink exception text, and
// classifies them. The error text lives in the Lavalink log; the bot's own
// health file carries only a kind and a video id.
func (a *Adapter) Failure(ctx context.Context) (ports.Failure, error) {
	fail := ports.Failure{Meta: map[string]string{}}
	raw, err := a.healthFile(ctx, "music-failure")
	if err != nil {
		return fail, err
	}
	var event struct {
		ID    string `json:"id"`
		Kind  string `json:"kind"`
		Video string `json:"video"`
	}
	if err := json.Unmarshal(raw, &event); err != nil {
		return fail, fmt.Errorf("decode failure event: %w", err)
	}
	fail.Meta["video"] = event.Video
	fail.Meta["kind"] = event.Kind
	log, err := a.run(ctx, "podman", "logs", "--tail", "200", a.cfg.Lavalink)
	if err != nil {
		return fail, fmt.Errorf("read lavalink log: %w", err)
	}
	fail.Text = ExceptionBlock(string(log))
	fail.Class = Classify(fail.Text)
	fail.Signature = Signature(fail.Text)
	if fail.Class == ports.ClassUnknown && event.Kind == "playback-error" {
		// No recognizable text: treat it as a challenge failure so the incident
		// still gets an upstream search rather than being dropped.
		fail.Class = ports.ClassChallenge
	}
	return fail, nil
}

// ExceptionBlock pulls the last exception block out of a Lavalink log.
func ExceptionBlock(log string) string {
	lines := strings.Split(log, "\n")
	start := -1
	for i, line := range lines {
		if strings.Contains(line, "Exception") {
			start = i
		}
	}
	if start < 0 {
		return ""
	}
	end := start + 1
	for end < len(lines) && end-start < 6 {
		end++
	}
	return strings.TrimSpace(strings.Join(lines[start:end], "\n"))
}

// healthFile reads a mailbox the bot wrote inside its own container.
func (a *Adapter) healthFile(ctx context.Context, name string) ([]byte, error) {
	out, err := a.run(ctx, "podman", "exec", a.cfg.Bot, "cat", a.cfg.HealthDir+"/"+name+".json")
	if err != nil {
		return nil, wrap("read "+name, err)
	}
	return out, nil
}

func wrap(what string, err error) error {
	if err == nil {
		return nil
	}
	return fmt.Errorf("%s: %w", what, err)
}

// compile-time proof that this adapter satisfies the framework contract.
var _ ports.Adapter = (*Adapter)(nil)

// Failures returns the classified failure, if the bot recorded one since the
// given time. The bot writes a fresh failure event only on a real failure.
func (a *Adapter) Failures(ctx context.Context, since time.Time) ([]ports.Failure, error) {
	failure, err := a.Failure(ctx)
	if err != nil {
		return nil, err
	}
	if failure.Meta["kind"] == "" {
		return nil, nil
	}
	_ = since
	return []ports.Failure{failure}, nil
}

// Probe asks the bot for a real playback canary and waits for its verdict.
func (a *Adapter) Probe(ctx context.Context) (ports.Health, error) {
	id := fmt.Sprintf("%d", a.now().UnixNano())
	if err := a.requestProbe(ctx, id); err != nil {
		return ports.Health{}, err
	}
	status, err := a.awaitVerdict(ctx, id)
	if err != nil {
		return ports.Health{}, err
	}
	if status == "pass" {
		return ports.Health{OK: true}, nil
	}
	failure, err := a.Failure(ctx)
	if err != nil {
		return ports.Health{}, err
	}
	return ports.Health{OK: false, Failure: &failure}, nil
}

// requestProbe writes the request mailbox with a fresh id. The payload is
// generated here (a numeric id and a fixed mode), so quoting it into the shell
// is safe and avoids needing stdin on the runner.
func (a *Adapter) requestProbe(ctx context.Context, id string) error {
	body, err := json.Marshal(map[string]string{"id": id, "mode": "play"})
	if err != nil {
		return fmt.Errorf("encode probe: %w", err)
	}
	write := fmt.Sprintf("printf '%%s' '%s' > %s/music-request.json", body, a.cfg.HealthDir)
	if _, err := a.run(ctx, "podman", "exec", a.cfg.Bot, "sh", "-c", write); err != nil {
		return wrap("request probe", err)
	}
	return nil
}

// probeWait bounds how long a playback canary may take. The bot answers on its
// own selftest schedule, so this is minutes, not seconds.
const probeWait = 200

// awaitVerdict polls the result mailbox until the bot answers for this id.
func (a *Adapter) awaitVerdict(ctx context.Context, id string) (string, error) {
	for i := 0; i < probeWait; i++ {
		select {
		case <-ctx.Done():
			return "", fmt.Errorf("probe canceled: %w", ctx.Err())
		case <-time.After(2 * time.Second):
		}
		raw, err := a.healthFile(ctx, "music-result")
		if err != nil {
			return "", err
		}
		var result struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		}
		if json.Unmarshal(raw, &result) != nil || result.ID != id {
			continue
		}
		if result.Status == "pass" || result.Status == "fail" || result.Status == "skip" {
			return result.Status, nil
		}
	}
	return "", errors.New("probe verdict timeout")
}

// WaitReady blocks until the bot container is running again, up to a bounded
// number of tries. Probing before this races the restart.
func (a *Adapter) WaitReady(ctx context.Context) error {
	for i := 0; i < readyTries; i++ {
		out, err := a.run(ctx, "podman", "inspect", "--format", "{{.State.Running}}", a.cfg.Bot)
		if err == nil && strings.TrimSpace(string(out)) == "true" {
			return nil
		}
		select {
		case <-ctx.Done():
			return fmt.Errorf("waiting for the bot: %w", ctx.Err())
		case <-time.After(time.Second):
		}
	}
	return fmt.Errorf("bot container not running after %d checks", readyTries)
}

// readyTries bounds the readiness wait: a container restart takes seconds.
const readyTries = 30
