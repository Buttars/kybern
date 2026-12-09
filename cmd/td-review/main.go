// td-review shows and lands the work behind td tasks.
//
//	td-review ID              open that task's bookmark in diffnav
//	td-review                 pick from the bookmarks of in-review tasks
//	td-review approve [--all] approve in-review tasks of the current workspace's bookmark,
//	                          or of any bookmark outside one (fzf pick, or all); other
//	                          flags go to `td approve`
//	td-review go [ID]         focus the herdr tab of the agent working on that task
//	                          (or pick among open tasks)
//	td-review --closed ID     TD_CLOSE_HOOK: land the bookmark once all its tasks are closed
package main

import (
	"fmt"
	"os"
	"path/filepath"

	"github.com/Buttars/kybern/internal/config"
	"github.com/Buttars/kybern/internal/logx"
	"github.com/Buttars/kybern/internal/monitor"
	"github.com/Buttars/kybern/internal/review"
	"github.com/Buttars/kybern/internal/run"
	"github.com/Buttars/kybern/internal/state"
	"github.com/Buttars/kybern/internal/td"
)

const help = `td-review: read and land the work behind td tasks.

  td-review ID              open the task's bookmark in diffnav (only its own commits:
                            the diff starts at the nearest bookmark below)
  td-review                 pick among the bookmarks of in-review tasks
  td-review approve [--all] approve in-review tasks of the current workspace's bookmark
                            (pick with fzf, or all); outside a workspace, pick among
                            every bookmark's. Other flags go to td approve
  td-review go [ID]         jump to the herdr tab of the agent working on the task
                            (without ID, pick among open tasks with a bookmark); o in
                            td monitor runs it (TD_GO_COMMAND)
  td-review --closed ID     td's TD_CLOSE_HOOK: once every task labelled with the
                            task's bookmark is closed, land it (ai-ws land), through
                            watchd when it runs; drop it instead when they are all
                            plan tasks

Tasks link to work through labels: bookmark:NAME, plus repo:<dir> when the bookmark
lives in another repo under ~/Projects. In td monitor, d runs td-review on the
selected task. Setup and configuration: ai-ws --help.
`

func usage() {
	fmt.Fprintln(os.Stderr, "usage: td-review [ID] | approve [--all] [td approve flags] | go [ID] | --closed ID\nrun td-review --help for details")
	os.Exit(2)
}

func main() {
	cwd, err := os.Getwd()
	if err != nil {
		fail(err)
	}
	logx.Open(state.Default().Root, "td-review")
	logx.Printf("run %q in %s (TD_MONITOR=%q)", os.Args[1:], cwd, os.Getenv("TD_MONITOR"))
	defer logx.Printf("ok")
	home, _ := os.UserHomeDir()
	rv := review.Reviewer{
		R:        run.Exec{},
		Store:    state.Default(),
		Projects: filepath.Join(home, "Projects"),
		TD:       td.TD{R: run.Exec{}, Dir: cwd},
	}
	if rv.Config, err = config.Load(); err != nil {
		fail(err)
	}
	args := os.Args[1:]
	var target review.Target
	switch {
	case len(args) > 0 && (args[0] == "-h" || args[0] == "--help"):
		fmt.Print(help)
		return
	case len(args) > 0 && args[0] == "--closed":
		if len(args) != 2 {
			usage()
		}
		landed, err := rv.Closed(cwd, args[1])
		if err != nil {
			fail(err)
		}
		// Landing here printed its outcome, which td monitor would redraw over.
		if landed {
			holdForMonitor()
		}
		return
	case len(args) > 0 && args[0] == "approve":
		all := len(args) > 1 && args[1] == "--all"
		flags := args[1:]
		if all {
			flags = args[2:]
		}
		if err := rv.Approve(cwd, all, flags); err != nil {
			fail(err)
		}
		return
	case len(args) > 0 && args[0] == "go":
		switch len(args) {
		case 1:
			target, err = rv.PickOpen()
		case 2:
			target, err = rv.TaskTarget(args[1])
		default:
			usage()
		}
		if err != nil {
			fail(err)
		}
		if target.Bookmark == "" {
			return
		}
		dir, err := target.Dir(rv.Projects, cwd)
		if err != nil {
			fail(err)
		}
		if err := rv.Go(dir, target); err != nil {
			fail(err)
		}
		return
	case len(args) == 0:
		if target, err = rv.Pick(); err != nil {
			fail(err)
		}
		if target.Bookmark == "" {
			return
		}
	case len(args) == 1:
		if target, err = rv.TaskTarget(args[0]); err != nil {
			fail(err)
		}
	default:
		usage()
	}
	dir, err := target.Dir(rv.Projects, cwd)
	if err != nil {
		fail(err)
	}
	if err := rv.ShowDiff(dir, target); err != nil {
		fail(err)
	}
}

func fail(err error) {
	logx.Printf("error: %v", err)
	fmt.Fprintln(os.Stderr, "td-review:", err)
	holdForMonitor()
	os.Exit(1)
}

func holdForMonitor() { monitor.Hold("td-review") }
