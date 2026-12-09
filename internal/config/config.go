// Package config reads ~/.config/ai-ws/config.json, written by home-manager.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Buttars/kybern/internal/run"
)

type Config struct {
	// AgentTokenFiles maps one of the user's GitHub logins to a token file for
	// the separate account agents act as in that login's repos.
	AgentTokenFiles map[string]string `json:"agent_token_files"`
}

func Path() string {
	base := os.Getenv("XDG_CONFIG_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".config")
	}
	return filepath.Join(base, "ai-ws", "config.json")
}

// Load reads the config; a missing file is an empty config.
func Load() (Config, error) {
	var c Config
	data, err := os.ReadFile(Path())
	if errors.Is(err, os.ErrNotExist) {
		return c, nil
	}
	if err != nil {
		return c, err
	}
	if err := json.Unmarshal(data, &c); err != nil {
		return c, fmt.Errorf("%s: %w", Path(), err)
	}
	return c, nil
}

// AgentToken returns the agent token for login's repos, or "" when none is
// configured.
func (c Config) AgentToken(login string) (token, file string, err error) {
	file = c.AgentTokenFiles[login]
	if file == "" {
		return "", "", nil
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return "", file, fmt.Errorf("agent token for %s: %w", login, err)
	}
	token = strings.TrimSpace(string(data))
	if token == "" {
		return "", file, fmt.Errorf("agent token for %s: %s is empty", login, file)
	}
	return token, file, nil
}

// AgentEnv is base with gh pointed at login's agent account, when one is
// configured.
func (c Config) AgentEnv(login string, base []string) ([]string, error) {
	token, _, err := c.AgentToken(login)
	if err != nil || token == "" {
		return base, err
	}
	return run.Environ(base, []string{"GH_TOKEN=" + token, "GITHUB_TOKEN="}), nil
}
