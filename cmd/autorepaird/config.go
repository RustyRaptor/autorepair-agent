package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/RustyRaptor/autorepair-agent/adapters/dogebot"
)

// config is the on-disk daemon configuration. No credential lives here: the
// model key stays in the unit's EnvironmentFile.
type config struct {
	StateDir string         `json:"state_dir"`
	Dogebot  dogebot.Config `json:"dogebot"`
}

func defaultConfigPath() (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("home directory: %w", err)
	}
	return filepath.Join(home, ".config/autorepair/config.json"), nil
}

func loadConfig(path string) (config, error) {
	var cfg config
	b, err := os.ReadFile(path) //nolint:gosec // approved: ziad 2026-12-22 the operator's own config path
	if err != nil {
		return cfg, fmt.Errorf("read config: %w", err)
	}
	if err := json.Unmarshal(b, &cfg); err != nil {
		return cfg, fmt.Errorf("decode config: %w", err)
	}
	if cfg.StateDir == "" {
		return cfg, errors.New("config: state_dir is required")
	}
	if cfg.Dogebot.Bot == "" || cfg.Dogebot.Lavalink == "" {
		return cfg, errors.New("config: dogebot.bot and dogebot.lavalink are required")
	}
	return cfg, nil
}
