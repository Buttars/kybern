package config

import (
	"slices"
	"testing"
)

func TestLoadMissingIsEmpty(t *testing.T) {
	t.Setenv("XDG_CONFIG_HOME", t.TempDir())
	c, err := Load()
	if err != nil || len(c.Agents) != 0 {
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
