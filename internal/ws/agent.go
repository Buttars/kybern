package ws

import (
	"fmt"
	"os"

	"github.com/Buttars/kybern/internal/config"
	"github.com/Buttars/kybern/internal/identity"
)

func DefaultAgent() string {
	if a := os.Getenv("HERDR_AGENT"); a != "" {
		return a
	}
	return "claude"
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
