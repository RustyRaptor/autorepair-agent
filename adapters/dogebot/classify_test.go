package dogebot

import (
	"testing"

	"github.com/RustyRaptor/autorepair-agent/internal/ports"
)

func TestClassifyRealFailuresFromTheStack(t *testing.T) {
	cases := map[string]ports.FailureClass{
		"dev.lavalink.youtube.AllClientsFailedException: (yts.version: 1.18.2) All clients failed to load the item.\nClient [TVHTML5] failed: The page needs to be reloaded.\nClient [WEB] failed: No supported audio streams available": ports.ClassClient,
		`Error solving n challenge request using "deno" provider: TypeError: a.addOnDisposeCallback is not a function`:                                                                                                                   ports.ClassChallenge,
		"WARNING: n challenge solving failed: Some formats may be missing":                                                                                                                                                               ports.ClassChallenge,
		"something completely different": ports.ClassUnknown,
		"":                               ports.ClassUnknown,
	}
	for text, want := range cases {
		if got := Classify(text); got != want {
			t.Fatalf("Classify(%q) = %q, want %q", text, got, want)
		}
	}
}

func TestChallengeWinsWhenBothFamiliesAppear(t *testing.T) {
	// A solver failure often also carries a client line; the solver must win so
	// the incident is not dismissed as a restart-only problem.
	both := "AllClientsFailedException: No supported audio streams available\nError solving n challenge request using deno"
	if got := Classify(both); got != ports.ClassChallenge {
		t.Fatalf("got %q want challenge", got)
	}
}

func TestSignatureReportsTheMatchedPhrase(t *testing.T) {
	if got := Signature("Client [TVHTML5] failed: The page needs to be reloaded."); got != "the page needs to be reloaded" {
		t.Fatalf("signature %q", got)
	}
	if got := Signature("nothing here"); got != "" {
		t.Fatalf("unexpected signature %q", got)
	}
}
