package ws_test

import (
	"slices"
	"strings"
	"testing"

	"github.com/Buttars/kybern/internal/config"
	"github.com/Buttars/kybern/internal/run"
	"github.com/Buttars/kybern/internal/td"
	"github.com/Buttars/kybern/internal/ws"
)

var agents = config.Config{Agents: map[string]map[string]config.Session{
	"plan": {
		"claude":   {Args: []string{"--permission-mode", "plan"}},
		"opencode": {Agent: "plan"},
	},
	"build": {
		"claude":   {Args: []string{"--permission-mode", "default"}},
		"opencode": {Agent: "build"},
	},
	"odd": {"claude": {Args: []string{"--agent", "it's odd"}}},
}}

func TestSessionCommand(t *testing.T) {
	task := func(typ string, labels ...string) td.Task {
		return td.Task{ID: "td-1", Type: typ, Labels: labels}
	}
	for _, c := range []struct {
		cfg     config.Config
		harness string
		t       td.Task
		want    string
	}{
		{agents, "claude", task("task"), "claude --permission-mode default"},
		{agents, "claude", task("epic"), "claude --permission-mode plan"},
		{agents, "/bin/claude --verbose", task("task", "agent:plan"), "/bin/claude --verbose --permission-mode plan"},
		{agents, "opencode", task("epic"), "ai-ws session-exec plan -- opencode"},
		{agents, "opencode", task("task"), "ai-ws session-exec build -- opencode"},
		{agents, "claude", task("task", "agent:odd"), `claude --agent 'it'\''s odd'`},
		// Without settings for the default agent the harness starts as it is.
		{config.Config{}, "claude", task("task"), "claude"},
		{agents, "kiro", task("epic"), "kiro"},
	} {
		got, err := ws.SessionCommand(c.cfg, c.harness, c.t)
		if err != nil || got != c.want {
			t.Errorf("SessionCommand(%s, %s %v) = %q, %v; want %q", c.harness, c.t.Type, c.t.Labels, got, err, c.want)
		}
	}
	for _, c := range []struct {
		harness string
		t       td.Task
		want    string
	}{
		{"claude", task("task", "agent:review"), "agent:review"},
		{"opencode", task("task", "agent:odd"), "agent:odd"},
		{"claude", task("task", "agent:plan", "agent:build"), "a single agent: label"},
	} {
		if _, err := ws.SessionCommand(agents, c.harness, c.t); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("SessionCommand(%s, %v) err = %v, want one naming %q", c.harness, c.t.Labels, err, c.want)
		}
	}
}

func TestNewOpencodeSession(t *testing.T) {
	var got run.Cmd
	r := run.Func(func(c run.Cmd) (string, error) {
		got = c
		return `{"data":{"id":"ses_abc","agent":"plan"}}`, nil
	})
	id, err := ws.NewOpencodeSession(r, "opencode", "plan", "/work/x")
	if err != nil || id != "ses_abc" {
		t.Fatalf("NewOpencodeSession = %q, %v", id, err)
	}
	want := []string{"api", "post", "/api/session", "-d", `{"agent":"plan","location":{"directory":"/work/x"}}`}
	if got.Name != "opencode" || got.Dir != "/work/x" || !slices.Equal(got.Args, want) {
		t.Fatalf("ran %+v", got)
	}
	r = run.Func(func(run.Cmd) (string, error) { return `{"error":"nope"}`, nil })
	if _, err := ws.NewOpencodeSession(r, "opencode", "plan", "/work/x"); err == nil {
		t.Fatal("reply without an ID accepted")
	}
}
