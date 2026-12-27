package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeConfig(t *testing.T, stateDir string) string {
	t.Helper()
	dir := t.TempDir()
	path := filepath.Join(dir, "config.json")
	body := `{"state_dir":"` + stateDir + `","dogebot":{"bot":"dogebot-red","lavalink":"dogebot-lavalink","cipher":"dogebot-yt-cipher","health_dir":"/data/health"}}`
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestStatusPrintsTheSession(t *testing.T) {
	state := t.TempDir()
	cfgPath := writeConfig(t, state)
	var out strings.Builder
	if err := printStatus([]string{cfgPath}, &out); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "phase=detect") {
		t.Fatalf("status output: %q", out.String())
	}
}

func TestConfigValidation(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "c.json")
	if err := os.WriteFile(path, []byte(`{"state_dir":"","dogebot":{"bot":"b","lavalink":"l"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadConfig(path); err == nil {
		t.Fatal("missing state_dir accepted")
	}
	if err := os.WriteFile(path, []byte(`{"state_dir":"/tmp/x","dogebot":{"bot":"","lavalink":""}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := loadConfig(path); err == nil {
		t.Fatal("missing containers accepted")
	}
	if _, err := loadConfig(filepath.Join(dir, "absent.json")); err == nil {
		t.Fatal("absent config accepted")
	}
}
