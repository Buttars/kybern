package ws

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/Buttars/kybern/internal/config"
	"github.com/Buttars/kybern/internal/identity"
	"github.com/Buttars/kybern/internal/pickup"
	"github.com/Buttars/kybern/internal/run"
	"github.com/Buttars/kybern/internal/td"
)

// Harnesses are the harness names ai-ws knows how to start sessions in.
var Harnesses = []string{"claude", "opencode"}

func DefaultAgent() string {
	if a := os.Getenv("HERDR_AGENT"); a != "" {
		return a
	}
	return "claude"
}

// HarnessName is the config key for a harness command: the base name of its
// first word.
func HarnessName(command string) string {
	f := strings.Fields(command)
	if len(f) == 0 {
		return ""
	}
	return filepath.Base(f[0])
}

// SessionCommand is the harness command started in the agent task t asks
// for (pickup.Agent), before AgentCommand wraps it. A default agent without
// settings for the harness leaves the command as it is; a named one is
// refused, as pickup.Missing refuses it.
func SessionCommand(cfg config.Config, harness string, t td.Task) (string, error) {
	h := HarnessName(harness)
	if missing := pickup.AgentMissing(t, cfg.Known(h)); missing != "" {
		return "", fmt.Errorf("%s needs %s for %s", t.ID, missing, h)
	}
	name, _ := pickup.Agent(t)
	return agentSession(cfg, harness, name), nil
}

// agentSession is harness started in agent name, or harness as it is when
// name has no settings for it.
func agentSession(cfg config.Config, harness, name string) string {
	s, ok := cfg.Agents[name][HarnessName(harness)]
	if !ok {
		return harness
	}
	cmd := harness
	for _, a := range s.Args {
		cmd += " " + quote(a)
	}
	if s.Agent != "" {
		cmd = "ai-ws session-exec " + quote(s.Agent) + " -- " + cmd
	}
	return cmd
}

// quote makes s one word for the pane's shell, whatever shell that is: plain
// words pass through, anything else is single-quoted.
func quote(s string) string {
	if s != "" && strings.Trim(s, "abcdefghijklmnopqrstuvwxyzABCDEFGHIJKLMNOPQRSTUVWXYZ0123456789-_=./:,@") == "" {
		return s
	}
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

// NewOpencodeSession creates an opencode session in dir that runs in agent
// and returns its ID, for `opencode --session` to open. bin is the opencode
// command, so the session lands on the same service the TUI will use.
func NewOpencodeSession(r run.Runner, bin, agent, dir string) (string, error) {
	body, err := json.Marshal(map[string]any{"agent": agent, "location": map[string]string{"directory": dir}})
	if err != nil {
		return "", err
	}
	out, err := r.Run(run.Cmd{Dir: dir, Name: bin, Args: []string{"api", "post", "/api/session", "-d", string(body)}})
	if err != nil {
		return "", fmt.Errorf("creating an opencode session in agent %s: %w", agent, err)
	}
	var res struct {
		Data struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(out), &res); err != nil || res.Data.ID == "" {
		return "", fmt.Errorf("creating an opencode session in agent %s: unexpected reply %q", agent, strings.TrimSpace(out))
	}
	return res.Data.ID, nil
}

// AgentCommand is what the new tab runs: the agent itself, or, when the
// repo's account has an agent account, the agent under `ai-ws agent-exec` so
// its gh calls go out as that account.
func (r *Repo) AgentCommand(cfg config.Config, agent string) string {
	if len(cfg.AgentTokenFiles) == 0 {
		return agent
	}
	login, err := identity.Resolver{R: r.JJ.R, Store: r.Store}.Login(r.JJ)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ai-ws: starting the agent as you:", err)
		return agent
	}
	if cfg.AgentTokenFiles[login] == "" {
		return agent
	}
	return "ai-ws agent-exec " + login + " -- " + agent
}

// TaskCommand is what a new tab for task t runs: SessionCommand under
// AgentCommand.
func (r *Repo) TaskCommand(cfg config.Config, harness string, t td.Task) (string, error) {
	cmd, err := SessionCommand(cfg, harness, t)
	if err != nil {
		return "", err
	}
	return r.AgentCommand(cfg, cmd), nil
}
