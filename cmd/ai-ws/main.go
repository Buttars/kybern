// ai-ws gives each parallel agent session its own jj workspace.
//
//	ai-ws NAME               add workspace ../<repo>-NAME with bookmark NAME and open a herdr tab
//	                         running the agent there
//	ai-ws task ID [--on BOOKMARK] [--no-focus]
//	                         open a workspace named after td task ID, label the task bookmark:NAME and
//	                         start an agent on it (TD_TASK set), built on BOOKMARK or trunk(); refused
//	                         for a task with an agent, not open, or missing description or acceptance
//	ai-ws done NAME          remove the workspace (refused while it has uncommitted changes) and close its tab
//	ai-ws land NAME          rebase NAME onto trunk; open a PR and hand it to the agent, or push to trunk
//	                         when ai-ws.land = push
//	ai-ws tell NAME MESSAGE  prompt the agent in NAME's tab once it is idle
//	ai-ws prune              remove workspaces whose bookmark reached trunk, was deleted, or whose PR
//	                         merged; start following open PRs
//	ai-ws watchd             deliver queued agent messages and follow open PRs until they merge
//	                         (one instance; AI_WS_WATCH_INTERVAL sets the PR poll in seconds, default 300)
//	ai-ws whoami             print the GitHub account this repo is handled as (from jj's
//	                         ai-ws.github-login, a noreply user.email, or the push remote's SSH key)
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"syscall"
	"time"

	"ai-ws/internal/config"
	"ai-ws/internal/land"
	"ai-ws/internal/monitor"
	"ai-ws/internal/run"
	"ai-ws/internal/state"
	"ai-ws/internal/td"
	"ai-ws/internal/watchd"
	"ai-ws/internal/ws"
)

func usage() {
	fmt.Fprintln(os.Stderr, "usage: ai-ws NAME | task ID [--on BOOKMARK] [--no-focus] | done NAME | land NAME | tell NAME MESSAGE | reply PR MESSAGE | pickup on|off | prune | whoami | watchd\nrun ai-ws --help for setup and configuration")
	os.Exit(2)
}

func main() {
	args := os.Args[1:]
	if len(args) == 0 {
		usage()
	}
	if args[0] == "-h" || args[0] == "--help" || args[0] == "help" {
		fmt.Print(help)
		return
	}
	if args[0] == "watchd" {
		watch()
		return
	}
	cfg, err := config.Load()
	if err != nil {
		fail(err)
	}
	if args[0] == "agent-exec" {
		agentExec(cfg, args[1:])
		return
	}
	cwd, err := os.Getwd()
	if err != nil {
		fail(err)
	}
	r := run.Exec{}
	repo, err := ws.Open(r, state.Default(), cwd)
	if err != nil {
		fail(err)
	}
	need := func(n int) {
		if len(args) != n {
			usage()
		}
	}
	// Only the commands that talk to GitHub resolve its account.
	lander := func() *land.Lander {
		l, err := land.New(r, repo, "", cfg)
		if err != nil {
			fail(err)
		}
		return l
	}
	switch args[0] {
	case "done":
		need(2)
		err = repo.Remove(args[1])
	case "land":
		need(2)
		err = lander().Land(args[1])
	case "task":
		if len(args) < 2 {
			usage()
		}
		// With watchd running, it delivers the opening prompt once the agent
		// is up, so the caller (td monitor's W) isn't held for it.
		l := ws.Launch{Task: args[1], HerdrWorkspace: os.Getenv("HERDR_ACTIVE_WORKSPACE_ID"), Agent: repo.AgentCommand(cfg, ws.DefaultAgent()), Focus: true, NoWait: repo.Store.Held("watchd")}
		for rest := args[2:]; len(rest) > 0; rest = rest[1:] {
			switch {
			case rest[0] == "--no-focus":
				l.Focus = false
			case rest[0] == "--on" && len(rest) > 1:
				l.On = rest[1]
				rest = rest[1:]
			default:
				usage()
			}
		}
		var name string
		if name, err = repo.Launch(td.TD{R: r, Dir: repo.Root}, l); name != "" {
			fmt.Println("ai-ws: launched", name)
		}
	case "tell":
		need(3)
		err = repo.Tell(args[1], args[2])
	case "pickup":
		need(2)
		if args[1] != "on" && args[1] != "off" {
			usage()
		}
		err = repo.SetPickup(args[1] == "on")
	case "reply":
		need(3)
		err = reply(r, repo, args[1], args[2])
	case "prune":
		need(1)
		var here string
		if here, err = repo.JJ.In(cwd).WorkspaceRoot(""); err == nil {
			err = lander().Prune(here, true)
		}
	case "whoami":
		need(1)
		l := lander()
		fmt.Println(l.Login)
		switch {
		case l.AgentLogin != "":
			fmt.Println("agents act as", l.AgentLogin)
		case cfg.AgentTokenFiles[l.Login] != "":
			fmt.Println("agents use a separate token of this same account")
		}
	default:
		need(1)
		err = repo.Create(args[0], os.Getenv("HERDR_ACTIVE_WORKSPACE_ID"), repo.AgentCommand(cfg, ws.DefaultAgent()))
	}
	if errors.Is(err, land.ErrNotLanded) {
		os.Exit(1)
	}
	if err != nil {
		fail(err)
	}
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "ai-ws:", err)
	monitor.Hold("ai-ws")
	os.Exit(1)
}

// seconds reads env as a positive number of seconds, def when unset.
func seconds(env string, def time.Duration) time.Duration {
	s := os.Getenv(env)
	if s == "" {
		return def
	}
	n, err := strconv.Atoi(s)
	if err != nil || n <= 0 {
		fail(fmt.Errorf("%s=%q is not a positive number of seconds", env, s))
	}
	return time.Duration(n) * time.Second
}

func watch() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	d := &watchd.Daemon{
		R:     run.Exec{},
		Store: state.Default(),
		// GitHub is polled less often than local td and herdr state, which
		// is cheap to read and what pickup and rejections wait on.
		Poll:  seconds("AI_WS_WATCH_INTERVAL", 120*time.Second),
		Check: seconds("AI_WS_CHECK_INTERVAL", 30*time.Second),
		Tick:  10 * time.Second,
	}
	if err := d.Run(ctx); errors.Is(err, watchd.ErrRunning) {
		fmt.Fprintln(os.Stderr, "ai-ws:", err)
	} else if err != nil {
		fail(err)
	}
}

// agentExec runs `LOGIN -- COMMAND...` with GH_TOKEN set to LOGIN's agent
// token. Exec, not a child process: the token stays out of every argv and
// shell, whatever shell the pane runs.
func agentExec(cfg config.Config, args []string) {
	if len(args) < 3 || args[1] != "--" {
		fmt.Fprintln(os.Stderr, "usage: ai-ws agent-exec LOGIN -- COMMAND...")
		os.Exit(2)
	}
	env, err := cfg.AgentEnv(args[0], os.Environ())
	if err != nil {
		fail(err)
	}
	path, err := exec.LookPath(args[2])
	if err != nil {
		fail(err)
	}
	fail(syscall.Exec(path, args[2:], env))
}

// reply posts text on PR number as a comment ending with land.Marker, so
// watchd doesn't relay the agent's own reply back to it. It runs gh with the
// caller's environment, so an agent's comment goes out as the agent account.
func reply(r run.Runner, repo *ws.Repo, number, text string) error {
	if _, err := strconv.Atoi(number); err != nil {
		return fmt.Errorf("%q is not a PR number", number)
	}
	_, err := r.Run(run.Cmd{Dir: repo.Root, Name: "gh", Args: []string{"pr", "comment", number, "--body", text + "\n\n" + land.Marker}, Show: true})
	return err
}
