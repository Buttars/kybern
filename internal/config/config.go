// Package config reads ~/.config/ai-ws/config.json, written by home-manager.
package config

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Buttars/kybern/internal/run"
)

type Config struct {
	// AgentTokenFiles maps one of the user's GitHub logins to a token file for
	// the separate account agents act as in that login's repos.
	AgentTokenFiles map[string]string `json:"agent_token_files"`
	// Agents maps an agent name (plan, build) to how each harness starts a
	// session in it, keyed by harness command name (claude, opencode).
	Agents map[string]map[string]Session `json:"agents"`
}

// Session is how one harness starts a session in one agent.
type Session struct {
	// Args are appended to the harness command.
	Args []string `json:"args"`
	// Agent is the agent an opencode session is created with before the
	// TUI opens it, since opencode has no flag that picks one.
	Agent string `json:"agent"`
}

// Known lists the agents that have settings for harness, sorted.
func (c Config) Known(harness string) []string {
	var out []string
	for name, by := range c.Agents {
		if _, ok := by[harness]; ok {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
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
