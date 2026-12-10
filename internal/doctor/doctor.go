// Package doctor lists the tasks and configuration in a repo that need the
// user's attention. It only reads, and judges each problem with the same
// functions pickup, remit run and watchd act on, so it reports what they
// would trip over.
package doctor

import (
	"fmt"
	"io"
	"maps"
	"os"
	"slices"
	"strings"

	"github.com/Buttars/kybern/internal/config"
	"github.com/Buttars/kybern/internal/jj"
	"github.com/Buttars/kybern/internal/pickup"
	"github.com/Buttars/kybern/internal/run"
	"github.com/Buttars/kybern/internal/td"
	"github.com/Buttars/kybern/internal/watchd"
	"github.com/Buttars/kybern/internal/ws"
)

const (
	KindConfig           = "config"
	KindHarness          = "harness"
	KindHarnessSettings  = "harness-settings"
	KindMaxAgents        = "max-agents"
	KindUnspecified      = "unspecified"
	KindAgent            = "agent"
	KindUnknownRepo      = "unknown-repo"
	KindBookmarkGone     = "bookmark-gone"
	KindNoAgent          = "no-agent"
	KindReviewNoBookmark = "review-no-bookmark"
	KindMissingDep       = "missing-dep"
	KindSplitDeps        = "split-deps"
	KindCorruptRecord    = "corrupt-record"
	KindDevShell         = "dev-shell"
)

// Finding is one problem. Fix is a command to run when the fix is mechanical,
// otherwise the decision to make.
type Finding struct {
	Kind    string `json:"kind"`
	Subject string `json:"subject"`
	Message string `json:"message"`
	Fix     string `json:"fix"`
}

// Env is what a check reads. CfgErr is config.Load's error; Cfg is ignored
// when it is set. Harness is the harness command new sessions run.
type Env struct {
	R       run.Runner
	Repo    *ws.Repo
	Tasks   td.TD
	Cfg     config.Config
	CfgErr  error
	Harness string
}

// Check runs every check: configuration first, then state, then tasks by ID.
func Check(e Env) ([]Finding, error) {
	out := configFindings(e)
	bad, err := e.Repo.Store.Corrupt()
	if err != nil {
		return nil, err
	}
	for _, p := range bad {
		out = append(out, Finding{KindCorruptRecord, p, "does not parse, so ai-ws skips it and whatever it records is not acted on",
			"repair it, or delete it to drop what it records: rm " + p})
	}
	shells, err := devShellFindings(e)
	if err != nil {
		return nil, err
	}
	out = append(out, shells...)
	tasks, err := taskFindings(e)
	return append(out, tasks...), err
}

// devShellFindings reports each Remit workspace whose dev shell files differ
// from trunk(), which Remit doesn't allow. It can't tell whether the user has
// since allowed one.
func devShellFindings(e Env) ([]Finding, error) {
	names, err := e.Repo.JJ.WorkspaceNames()
	if err != nil {
		return nil, err
	}
	slices.Sort(names)
	var out []Finding
	for _, name := range names {
		if info, err := os.Stat(e.Repo.Dir(name)); name == "default" || err != nil || !info.IsDir() {
			continue
		}
		held, err := e.Repo.DevShellHeld(name)
		if err != nil {
			return nil, err
		}
		if held == nil {
			continue
		}
		files := strings.Join(held.Files, ", ")
		out = append(out, Finding{KindDevShell, name,
			files + " differ from trunk(), so Remit didn't allow its dev shell; the session works without it",
			"your decision: read " + files + " in " + e.Repo.Dir(name) + ", then allow it: " + strings.Join(held.Allow, "; ")})
	}
	return out, nil
}

func configFindings(e Env) []Finding {
	var out []Finding
	h := ws.HarnessName(e.Harness)
	known := strings.Join(ws.Harnesses, ", ")
	if !slices.Contains(ws.Harnesses, h) {
		out = append(out, Finding{KindHarness, "$HERDR_AGENT", fmt.Sprintf("harness %q is not one Remit knows (%s)", h, known),
			"set HERDR_AGENT to one of " + known})
	}
	if n, err := watchd.MaxAgents(e.Repo); err != nil {
		out = append(out, Finding{KindMaxAgents, "ai-ws.max-agents", fmt.Sprintf("%v; watchd uses %d", err, n),
			fmt.Sprintf("jj config set --repo ai-ws.max-agents %d", watchd.DefaultMaxAgents)})
	}
	if e.CfgErr != nil {
		return append(out, Finding{KindConfig, config.Path(), e.CfgErr.Error(),
			"correct the Nix options that write it (ai.ws.agents) and switch"})
	}
	for _, name := range slices.Sorted(maps.Keys(e.Cfg.Agents)) {
		by := e.Cfg.Agents[name]
		for _, k := range slices.Sorted(maps.Keys(by)) {
			if !slices.Contains(ws.Harnesses, k) {
				out = append(out, Finding{KindHarness, "agent " + name, fmt.Sprintf("has settings for harness %q, which is not one Remit knows (%s)", k, known),
					"remove or rename ai.ws.agents." + name + "." + k})
			}
		}
		if _, ok := by[h]; !ok && slices.Contains(ws.Harnesses, h) {
			out = append(out, Finding{KindHarnessSettings, "agent " + name, "has no settings for " + h + ", so tasks labelled agent:" + name + " are refused under it",
				"add ai.ws.agents." + name + "." + h + ", or run its tasks under a harness it has settings for"})
		}
	}
	return out
}

func taskFindings(e Env) ([]Finding, error) {
	all, err := e.Tasks.All()
	if err != nil {
		return nil, err
	}
	slices.SortFunc(all, func(a, b td.Task) int { return strings.Compare(a.ID, b.ID) })
	byID := pickup.ByID(all)
	known := e.Cfg.Known(ws.HarnessName(e.Harness))
	var out []Finding
	for _, t := range all {
		if t.Status == "closed" {
			continue
		}
		add := func(kind, msg, fix string) { out = append(out, Finding{kind, t.ID, msg, fix}) }
		agent := pickup.AgentMissing(t, known)
		notAgent := func(s string) bool { return s == agent }
		switch {
		case t.Type == "epic":
			if m := slices.DeleteFunc(pickup.EpicMissing(t, known), notAgent); len(m) > 0 {
				add(KindUnspecified, "is missing its "+strings.Join(m, " and ")+"; the epic will not be validated",
					"write them: td update "+t.ID+" --description … --acceptance …")
			}
		case t.Status == "open":
			if m := slices.DeleteFunc(pickup.Missing(t, known), notAgent); len(m) > 0 {
				add(KindUnspecified, "is missing its "+strings.Join(m, " and ")+"; no agent will start it",
					"write them: td update "+t.ID+" --description … --acceptance …")
			}
		}
		if agent != "" && e.CfgErr == nil {
			name, labels := pickup.Agent(t)
			fix := "label it with the agent it should run in: td update " + t.ID + " --remove-label agent:" + name + " --add-label agent:…"
			if len(labels) > 1 {
				fix = "keep one of agent:" + strings.Join(labels, ", agent:") + ": td update " + t.ID + " --remove-label agent:…"
			}
			add(KindAgent, "needs "+agent, fix)
		}
		b := t.Label("bookmark")
		if b == "" && t.Status == "in_review" {
			add(KindReviewNoBookmark, "is in review without a bookmark: label, so there is nothing to review or land",
				"label it with the bookmark holding its work (td update "+t.ID+" --add-label bookmark:…), or reject it: td reject "+t.ID)
		}
		if b != "" {
			f, err := bookmarkFinding(e, t, b)
			if err != nil {
				return nil, err
			}
			if f != nil {
				out = append(out, *f)
			}
		}
		deps, err := e.Tasks.Deps(t.ID)
		if err != nil {
			return nil, err
		}
		for _, d := range pickup.MissingDeps(deps, byID) {
			add(KindMissingDep, "depends on "+d+", which does not exist; it can't start until that is met",
				"td dep rm "+t.ID+" "+d)
		}
		if t.Status == "open" && t.Type != "epic" && b == "" && len(deps) > 0 {
			_, skip, err := watchd.StackBase(e.Repo, deps, byID)
			if err != nil {
				return nil, err
			}
			if skip == watchd.SplitDeps {
				add(KindSplitDeps, skip+", so watchd will not pick it up",
					"choose the bookmark it builds on (remit run "+t.ID+" --on …), or land one dependency first")
			}
		}
	}
	return out, nil
}

// bookmarkFinding checks t's bookmark b in the repo that holds it.
func bookmarkFinding(e Env, t td.Task, b string) (*Finding, error) {
	target, err := watchd.BookmarkRepo(e.R, e.Repo.Store, e.Repo, t)
	if err != nil {
		return nil, err
	}
	if target == nil {
		r := t.Label("repo")
		return &Finding{KindUnknownRepo, t.ID, "repo:" + r + " names a repo Remit has not registered, so watchd can't reach its bookmark " + b,
			"run remit pickup on in " + r + " to register it, or correct the label: td update " + t.ID + " --remove-label repo:" + r}, nil
	}
	exists, err := target.JJ.Has(jj.Bookmark(b))
	if err != nil {
		return nil, err
	}
	in := ""
	if target != e.Repo {
		in = " in " + target.Name
	}
	if !exists {
		if t.Status == "in_review" {
			return &Finding{KindBookmarkGone, t.ID, "is in review but its bookmark " + b + in + " is gone",
				"recover the bookmark (jj op log), or reject it to redo the work: td reject " + t.ID}, nil
		}
		return &Finding{KindBookmarkGone, t.ID, "its bookmark " + b + in + " is gone, so its agent can't be restarted",
			"td update " + t.ID + " --remove-label bookmark:" + b}, nil
	}
	switch {
	case t.Status == "open" && watchd.Launching(t):
		return nil, nil
	case t.Status != "open" && t.Status != "in_progress" && t.Status != "blocked":
		return nil, nil
	}
	alive, err := target.AgentAlive(b)
	if err != nil || alive {
		return nil, err
	}
	fix := "remit run " + t.ID
	if target != e.Repo {
		fix = "cd " + target.Root + " && " + fix
	}
	return &Finding{KindNoAgent, t.ID, "is " + t.Status + " on bookmark " + b + in + " but no agent is working it", fix}, nil
}

// Print writes one finding per block: subject and message, then the fix.
func Print(w io.Writer, fs []Finding) error {
	for _, f := range fs {
		if _, err := fmt.Fprintf(w, "%s: %s\n  fix: %s\n", f.Subject, f.Message, f.Fix); err != nil {
			return err
		}
	}
	return nil
}
