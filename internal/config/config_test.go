package config

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestAgentEnv(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "token")
	if err := os.WriteFile(file, []byte("agent-tok\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	c := Config{AgentTokenFiles: map[string]string{"me": file, "broken": filepath.Join(dir, "missing")}}
	base := []string{"PATH=/bin", "GH_TOKEN=mine", "GITHUB_TOKEN=x"}

	env, err := c.AgentEnv("me", base)
	if err != nil || !slices.Equal(env, []string{"PATH=/bin", "GH_TOKEN=agent-tok"}) {
		t.Fatalf("AgentEnv(me) = %v, %v", env, err)
	}
	if env, err := c.AgentEnv("other", base); err != nil || !slices.Equal(env, base) {
		t.Fatalf("no agent account should leave the env alone: %v, %v", env, err)
	}
	if _, err := c.AgentEnv("broken", base); err == nil {
		t.Fatal("unreadable token file accepted")
	}
}

func TestLoadMissingIsEmpty(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	c, err := Load()
	if err != nil || len(c.AgentTokenFiles) != 0 {
		t.Fatalf("Load = %+v, %v", c, err)
	}
}

func TestKnown(t *testing.T) {
	c := Config{Agents: map[string]map[string]Session{
		"plan":  {"claude": {}, "opencode": {Agent: "plan"}},
		"build": {"claude": {}},
	}}
	if got := c.Known("claude"); !slices.Equal(got, []string{"build", "plan"}) {
		t.Fatalf("Known(claude) = %v", got)
	}
	if got := c.Known("opencode"); !slices.Equal(got, []string{"plan"}) {
		t.Fatalf("Known(opencode) = %v", got)
	}
}
