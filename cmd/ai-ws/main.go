// ai-ws gives each parallel agent session its own jj workspace.
//
//	ai-ws NAME               add workspace ../<repo>-NAME with bookmark NAME and open a herdr tab
//	                         running the agent there
//	ai-ws task ID [--on BOOKMARK]
//	                         open a workspace named after td task ID, label the task bookmark:NAME and
//	                         start an agent on it (TD_TASK set), built on BOOKMARK or trunk()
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
	"ai-ws/internal/gh"
	"ai-ws/internal/identity"
	"ai-ws/internal/jj"
	"ai-ws/internal/land"
	"ai-ws/internal/run"
	"ai-ws/internal/state"
	"ai-ws/internal/td"
	"ai-ws/internal/watchd"
	"ai-ws/internal/ws"
)

func usage() {
	fmt.Fprintln(os.Stderr, "usage: ai-ws NAME | task ID [--on BOOKMARK] | done NAME | land NAME | tell NAME MESSAGE | prune | whoami | watchd\nrun ai-ws --help for setup and configuration")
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
		if len(args) != 2 && (len(args) != 4 || args[2] != "--on") {
			usage()
		}
		l := ws.Launch{Task: args[1], HerdrWorkspace: os.Getenv("HERDR_ACTIVE_WORKSPACE_ID"), Agent: agentCommand(r, repo, cfg, defaultAgent()), Focus: true}
		if len(args) == 4 {
			l.On = args[3]
		}
		var name string
		if name, err = repo.Launch(td.TD{R: r, Dir: repo.Root}, l); name != "" {
			fmt.Println("ai-ws: launched", name)
		}
	case "tell":
		need(3)
		err = repo.Tell(args[1], args[2])
	case "prune":
		need(1)
		err = prune(repo, lander(), cwd)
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
		err = repo.Create(args[0], os.Getenv("HERDR_ACTIVE_WORKSPACE_ID"), agentCommand(r, repo, cfg, defaultAgent()))
	}
	if errors.Is(err, land.ErrNotLanded) {
		os.Exit(1)
	}
	if err != nil {
		fail(err)
	}
}

// prune removes every ai-ws workspace whose work is done: its bookmark reached
// trunk or was deleted, or its PR merged (a squash merge never puts the
// bookmark's commits in trunk). Open PRs it finds are followed from then on.
func prune(repo *ws.Repo, lander *land.Lander, cwd string) error {
	if err := repo.JJ.Fetch(); err != nil {
		fmt.Fprintln(os.Stderr, "ai-ws: fetch failed, using local bookmarks:", err)
	}
	here, err := repo.JJ.In(cwd).WorkspaceRoot("")
	if err != nil {
		return err
	}
	names, err := repo.JJ.WorkspaceNames()
	if err != nil {
		return err
	}
	for _, name := range names {
		dir := repo.Dir(name)
		if name == "default" || dir == here {
			continue
		}
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			continue // not made by ai-ws
		}
		b := jj.Bookmark(name)
		exists, _ := repo.JJ.Has(b)
		inTrunk := false
		if exists {
			inTrunk, _ = repo.JJ.Has(b + " & ::trunk()")
		}
		if exists && !inTrunk {
			if err := followPR(repo, lander, name); err != nil {
				fmt.Fprintf(os.Stderr, "ai-ws: %s: %v\n", name, err)
			}
			continue
		}
		if err := repo.Remove(name); err != nil {
			fmt.Fprintf(os.Stderr, "ai-ws: kept %s: %v\n", name, err)
			continue
		}
		fmt.Println("ai-ws: pruned", name)
		lander.LandWaiting(name)
	}
	return nil
}

// followPR cleans up after NAME's merged PR, or starts following an open one.
func followPR(repo *ws.Repo, lander *land.Lander, name string) error {
	rec, err := repo.Store.LoadPR(repo.Root, name)
	if err != nil {
		return err
	}
	var pr *gh.PR
	if rec != nil {
		pr, err = lander.GH.View(rec.Number)
	} else {
		var head []string
		if head, err = repo.JJ.Revs(jj.Bookmark(name)); err == nil && len(head) > 0 {
			pr, err = lander.GH.PRForHead(name, head[0])
		}
	}
	if err != nil || pr == nil {
		return err
	}
	switch pr.State {
	case "MERGED":
		return lander.Merged(name)
	case "OPEN":
		if rec == nil {
			return repo.Store.SavePR(state.PR{Repo: repo.Root, Name: name, Number: pr.Number, URL: pr.URL, Head: pr.HeadRefOid})
		}
	}
	return nil
}

func defaultAgent() string {
	if a := os.Getenv("HERDR_AGENT"); a != "" {
		return a
	}
	return "claude"
}

func fail(err error) {
	fmt.Fprintln(os.Stderr, "ai-ws:", err)
	os.Exit(1)
}

func watch() {
	poll := 300 * time.Second
	if s := os.Getenv("AI_WS_WATCH_INTERVAL"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n <= 0 {
			fail(fmt.Errorf("AI_WS_WATCH_INTERVAL=%q is not a positive number of seconds", s))
		}
		poll = time.Duration(n) * time.Second
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	d := &watchd.Daemon{R: run.Exec{}, Store: state.Default(), Poll: poll, Tick: 10 * time.Second}
	if err := d.Run(ctx); errors.Is(err, watchd.ErrRunning) {
		fmt.Fprintln(os.Stderr, "ai-ws:", err)
	} else if err != nil {
		fail(err)
	}
}

// agentCommand is what the new tab runs: the agent itself, or, when the
// repo's account has an agent account, the agent under `ai-ws agent-exec` so
// its gh calls go out as that account.
func agentCommand(r run.Runner, repo *ws.Repo, cfg config.Config, agent string) string {
	if len(cfg.AgentTokenFiles) == 0 {
		return agent
	}
	login, err := identity.Resolver{R: r, Store: repo.Store}.Login(repo.JJ)
	if err != nil {
		fmt.Fprintln(os.Stderr, "ai-ws: starting the agent as you:", err)
		return agent
	}
	if cfg.AgentTokenFiles[login] == "" {
		return agent
	}
	return "ai-ws agent-exec " + login + " -- " + agent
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
