package dogebot

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/RustyRaptor/autorepair-agent/internal/ports"
)

const lavalinkLog = `2026-12-27 02:24:15.010 WARN c.s.d.l.t.p.LocalAudioTrackExecutor: Suspicious exception for playback of 7iTsbnr8e_8
dev.lavalink.youtube.AllClientsFailedException: (yts.version: 1.18.2) All clients failed to load the item.
Client [TVHTML5] failed: The page needs to be reloaded.
Client [WEB] failed: No supported audio streams available
`

func adapter(run Runner) *Adapter {
	return New(Config{
		Bot: "dogebot-red", Cipher: "dogebot-yt-cipher", Lavalink: "dogebot-lavalink",
		HealthDir: "/data/health", WorkspaceDir: "/tmp/ws", TestCommand: []string{"bun", "test"},
		WebhookURL: "https://example.test/webhook",
	}, WithRunner(run))
}

func TestFailureReadsBotEventAndLavalinkText(t *testing.T) {
	run := func(_ context.Context, name string, args ...string) ([]byte, error) {
		if strings.Contains(strings.Join(args, " "), "music-failure.json") {
			return []byte(`{"id":"1","kind":"playback-error","video":"7iTsbnr8e_8"}`), nil
		}
		return []byte(lavalinkLog), nil
	}
	f, err := adapter(run).Failure(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if f.Class != ports.ClassClient {
		t.Fatalf("class %q", f.Class)
	}
	if f.Meta["video"] != "7iTsbnr8e_8" || !strings.Contains(f.Text, "AllClientsFailedException") {
		t.Fatalf("failure %+v", f)
	}
	if f.Signature != "allclientsfailedexception" {
		t.Fatalf("signature %q", f.Signature)
	}
}

func TestFailureFallsBackToChallengeWhenTextIsUnreadable(t *testing.T) {
	run := func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if strings.Contains(strings.Join(args, " "), "music-failure.json") {
			return []byte(`{"id":"1","kind":"playback-error"}`), nil
		}
		return []byte("no exception here"), nil
	}
	f, err := adapter(run).Failure(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if f.Class != ports.ClassChallenge {
		t.Fatalf("unclassified playback error should still search: %q", f.Class)
	}
}

func TestRemediesAreOrderedAndApplied(t *testing.T) {
	var calls []string
	run := func(_ context.Context, name string, args ...string) ([]byte, error) {
		calls = append(calls, name+" "+strings.Join(args, " "))
		return nil, nil
	}
	a := adapter(run)
	remedies := a.Remedies()
	if len(remedies) != 3 || remedies[0].Name != "restart-bot" || remedies[2].Kind != ports.RemedyCache {
		t.Fatalf("remedies %+v", remedies)
	}
	for _, r := range remedies {
		if err := a.Apply(context.Background(), r); err != nil {
			t.Fatalf("%s: %v", r.Name, err)
		}
	}
	joined := strings.Join(calls, " | ")
	for _, want := range []string{"podman restart dogebot-red", "podman restart dogebot-yt-cipher", "rm -rf /cache/*"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("missing %q in %q", want, joined)
		}
	}
	if err := a.Apply(context.Background(), ports.Remedy{Name: "nope"}); err == nil {
		t.Fatal("unknown remedy accepted")
	}
}

func TestNotifyPostsToTheSingleChannel(t *testing.T) {
	var posted string
	a := New(Config{WebhookURL: "https://example.test/hook"}, WithPoster(func(_ context.Context, url string, body []byte) error {
		posted = url + " " + string(body)
		return nil
	}))
	if err := a.Notify(context.Background(), ports.Event{Incident: "inc", Phase: "recover", Outcome: "started", Detail: "restart-bot"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(posted, "https://example.test/hook") || !strings.Contains(posted, "restart-bot") {
		t.Fatalf("posted %q", posted)
	}
	if err := New(Config{}).Notify(context.Background(), ports.Event{}); err == nil {
		t.Fatal("missing channel must fail")
	}
}

func TestWorkspaceAndUpstreams(t *testing.T) {
	a := adapter(nil)
	ws, err := a.Workspace(context.Background(), ports.Failure{})
	if err != nil {
		t.Fatal(err)
	}
	if ws.Dir != "/tmp/ws" || len(ws.ChangeSurface) != 1 || ws.ChangeSurface[0] != "src/yt/solver/solvers.ts" {
		t.Fatalf("workspace %+v", ws)
	}
	if up := a.Upstreams(); len(up) != 1 || up[0].Owner != "yt-dlp" || up[0].Name != "ejs" {
		t.Fatalf("upstreams %+v", up)
	}
	if _, err := New(Config{}).Workspace(context.Background(), ports.Failure{}); err == nil {
		t.Fatal("missing workspace dir must fail")
	}
}

func TestProbeReadsTheVerdictForItsOwnID(t *testing.T) {
	run := func(_ context.Context, _ string, args ...string) ([]byte, error) {
		switch {
		case strings.Contains(strings.Join(args, " "), "music-request.json"):
			return nil, nil
		case strings.Contains(strings.Join(args, " "), "music-result.json"):
			return []byte(`{"id":"nope","status":"fail"}`), nil
		default:
			return []byte(lavalinkLog), nil
		}
	}
	a := adapter(run)
	a.now = func() time.Time { return time.Unix(1, 0) }
	ctx, cancel := context.WithTimeout(context.Background(), 1200*time.Millisecond)
	defer cancel()
	if _, err := a.Probe(ctx); err == nil {
		t.Fatal("a stale verdict id must never be accepted as the probe's answer")
	}
}

func TestFailuresReturnsNothingWithoutAEvent(t *testing.T) {
	run := func(_ context.Context, _ string, _ ...string) ([]byte, error) {
		return []byte(`{}`), nil
	}
	list, err := adapter(run).Failures(context.Background(), time.Now().Add(-time.Hour))
	if err != nil || len(list) != 0 {
		t.Fatalf("expected no failures, got %v err %v", list, err)
	}
}

func TestWaitReadyAcceptsARunningContainer(t *testing.T) {
	out := func(_ context.Context, name string, args ...string) ([]byte, error) {
		if name == "podman" && strings.Contains(strings.Join(args, " "), "inspect") {
			return []byte("true\n"), nil
		}
		return nil, errors.New("unexpected command")
	}
	if err := adapter(out).WaitReady(context.Background()); err != nil {
		t.Fatal(err)
	}
}

func TestWaitReadyGivesUpWhenTheContainerStaysDown(t *testing.T) {
	run := func(_ context.Context, _ string, _ ...string) ([]byte, error) {
		return []byte("false\n"), nil
	}
	ctx, cancel := context.WithTimeout(context.Background(), 1500*time.Millisecond)
	defer cancel()
	if err := adapter(run).WaitReady(ctx); err == nil {
		t.Fatal("a down container passed the readiness check")
	}
}
