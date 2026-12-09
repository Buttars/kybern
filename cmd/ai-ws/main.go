// ai-ws gives each parallel agent session its own jj workspace. Commands and
// configuration: help.go (ai-ws --help).
package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"github.com/Buttars/kybern/internal/config"
	"github.com/Buttars/kybern/internal/doctor"
	"github.com/Buttars/kybern/internal/land"
	"github.com/Buttars/kybern/internal/logx"
	"github.com/Buttars/kybern/internal/monitor"
	"github.com/Buttars/kybern/internal/run"
	"github.com/Buttars/kybern/internal/state"
	"github.com/Buttars/kybern/internal/status"
	"github.com/Buttars/kybern/internal/td"
	"github.com/Buttars/kybern/internal/watchd"
	"github.com/Buttars/kybern/internal/ws"
)

var commands = map[string]bool{
	"log": true, "watchd": true, "doctor": true, "agent-exec": true, "session-exec": true,
	"done": true, "land": true, "task": true, "validate": true, "tell": true, "pickup": true,
	"reply": true, "prune": true, "status": true, "whoami": true,
}

func usage() {
	logx.Printf("error: usage: %q", os.Args[1:])
	fmt.Fprintln(os.Stderr, "usage: ai-ws task ID [--on BOOKMARK] [--no-focus] [--force] | done NAME | land NAME | validate pass|fail|gap ID TEXT | validate steered EPIC | tell NAME MESSAGE | reply PR MESSAGE | pickup on|off | prune | status | doctor [--json] | whoami | log [-f] | watchd\nrun ai-ws --help for setup and configuration")
	monitor.Hold("ai-ws")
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
	if !commands[args[0]] {
		usage()
	}
	if args[0] == "log" {
		showLog(args[1:])
		return
	}
	logx.Open(state.Default().Root, "ai-ws")
	if args[0] == "watchd" {
		logx.Printf("watchd starting")
		watch()
		return
	}
	logRun(args)
	// Before config.Load fails the command: a config that does not parse is
	// one of doctor's findings.
	if args[0] == "doctor" {
		doctorCmd(args[1:])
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
	if args[0] == "session-exec" {
		sessionExec(args[1:])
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
		l := ws.Launch{HerdrWorkspace: os.Getenv("HERDR_ACTIVE_WORKSPACE_ID"), Harness: ws.DefaultAgent(), Config: cfg, Focus: true, NoWait: repo.Store.Held("watchd")}
		// Flags may come before the ID: td runs TD_SEND_COMMAND with the ID
		// appended, after any flags the command carries.
		for rest := args[1:]; len(rest) > 0; rest = rest[1:] {
			switch {
			case rest[0] == "--no-focus":
				l.Focus = false
			case rest[0] == "--force":
				l.Force = true
			case rest[0] == "--on" && len(rest) > 1:
				l.On = rest[1]
				rest = rest[1:]
			case l.Task == "" && !strings.HasPrefix(rest[0], "-"):
				l.Task = rest[0]
			default:
				usage()
			}
		}
		if l.Task == "" {
			usage()
		}
		var name string
		if name, err = repo.Launch(td.TD{R: r, Dir: repo.Root}, l); name != "" {
			fmt.Println("ai-ws: launched", name)
		}
	case "validate":
		tasks := td.TD{R: r, Dir: repo.Root}
		switch {
		case len(args) == 4 && (args[1] == "pass" || args[1] == "fail"):
			err = repo.Verdict(tasks, args[2], args[1] == "pass", args[3])
		case len(args) == 4 && args[1] == "gap":
			err = repo.Gap(tasks, args[2], args[3])
		case len(args) == 3 && args[1] == "steered":
			err = repo.Steered(tasks, cfg.Known(ws.HarnessName(ws.DefaultAgent())), args[2])
		default:
			usage()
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
	case "status":
		need(1)
		var rows []status.Row
		if rows, err = status.Collect(repo, td.TD{R: r, Dir: repo.Root}); err == nil {
			err = status.Print(os.Stdout, rows)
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
	}
	if errors.Is(err, land.ErrNotLanded) {
		logx.Printf("exit: not landed")
		os.Exit(1)
	}
	if err != nil {
		fail(err)
	}
	logx.Printf("ok")
}

// doctorCmd prints doctor's findings and exits 1 when there are any.
func doctorCmd(args []string) {
	asJSON := len(args) == 1 && args[0] == "--json"
	if len(args) > 1 || len(args) == 1 && !asJSON {
		usage()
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
	cfg, cfgErr := config.Load()
	findings, err := doctor.Check(doctor.Env{R: r, Repo: repo, Tasks: td.TD{R: r, Dir: repo.Root},
		Cfg: cfg, CfgErr: cfgErr, Harness: ws.DefaultAgent()})
	if err != nil {
		fail(err)
	}
	if asJSON {
		enc := json.NewEncoder(os.Stdout)
		enc.SetIndent("", "  ")
		err = enc.Encode(append([]doctor.Finding{}, findings...))
	} else {
		err = doctor.Print(os.Stdout, findings)
	}
	if err != nil {
		fail(err)
	}
	logx.Printf("doctor: %d findings", len(findings))
	if len(findings) > 0 {
		os.Exit(1)
	}
}

func fail(err error) {
	logx.Printf("error: %v", err)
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

// logRun records an invocation, with what decides how hooks and agents
// behave, so a failure that td monitor redrew over can still be read.
func logRun(args []string) {
	cwd, _ := os.Getwd()
	logx.Printf("run %q in %s (TD_TASK=%q TD_MONITOR=%q)", args, cwd, os.Getenv("TD_TASK"), os.Getenv("TD_MONITOR"))
}

// showLog prints the debug log, then with -f keeps printing what is appended.
func showLog(args []string) {
	follow := len(args) == 1 && args[0] == "-f"
	if len(args) > 1 || len(args) == 1 && !follow {
		usage()
	}
	path := logx.Path(state.Default().Root)
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) && !follow {
		fmt.Fprintln(os.Stderr, "ai-ws: nothing logged yet at", path)
		return
	}
	for errors.Is(err, os.ErrNotExist) {
		time.Sleep(time.Second)
		f, err = os.Open(path)
	}
	if err != nil {
		fail(err)
	}
	defer f.Close()
	for {
		if _, err := io.Copy(os.Stdout, f); err != nil {
			fail(err)
		}
		if !follow {
			return
		}
		time.Sleep(time.Second)
	}
}

// sessionExec runs `AGENT -- COMMAND...`: opencode COMMAND opening a new
// session created in AGENT, since opencode has no flag that picks the agent
// a session starts in.
func sessionExec(args []string) {
	if len(args) < 3 || args[1] != "--" {
		fmt.Fprintln(os.Stderr, "usage: ai-ws session-exec AGENT -- COMMAND...")
		os.Exit(2)
	}
	cwd, err := os.Getwd()
	if err != nil {
		fail(err)
	}
	id, err := ws.NewOpencodeSession(run.Exec{}, args[2], args[0], cwd)
	if err != nil {
		fail(err)
	}
	path, err := exec.LookPath(args[2])
	if err != nil {
		fail(err)
	}
	fail(syscall.Exec(path, append(args[2:], "--session", id), os.Environ()))
}
