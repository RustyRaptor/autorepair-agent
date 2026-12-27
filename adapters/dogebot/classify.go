// Package dogebot is the first adapter: Discord music playback through
// Lavalink and the EJS cipher. It is the only package that knows the target.
package dogebot

import (
	"strings"

	"github.com/RustyRaptor/autorepair-agent/internal/ports"
)

// signatures maps observed error text to the class that decides the phase. The
// lists come from the running stack (Lavalink 1.18.2) and upstream reports
// (yt-dlp/ejs#79).
var (
	clientSignatures = []string{
		"allclientsfailedexception",
		"the page needs to be reloaded",
		"no supported audio streams available",
		"sign in to confirm",
		"requested format is not available",
		"only images are available",
	}
	challengeSignatures = []string{
		"error solving n challenge",
		"n challenge solving failed",
		"signature solving failed",
		"addondisposecallback is not a function",
		"some formats may be missing",
		"nsig extraction failed",
	}
)

// Classify turns raw error text into the routing class. A client failure is a
// player/plugin problem and must not trigger an upstream solver search; a
// challenge failure is a solver bug and goes to phase 2.
func Classify(text string) ports.FailureClass {
	lower := strings.ToLower(text)
	for _, s := range challengeSignatures {
		if strings.Contains(lower, s) {
			return ports.ClassChallenge
		}
	}
	for _, s := range clientSignatures {
		if strings.Contains(lower, s) {
			return ports.ClassClient
		}
	}
	return ports.ClassUnknown
}

// Signature returns the first matching phrase, for logs and the audit trail.
func Signature(text string) string {
	lower := strings.ToLower(text)
	for _, s := range append(append([]string{}, challengeSignatures...), clientSignatures...) {
		if strings.Contains(lower, s) {
			return s
		}
	}
	return ""
}
