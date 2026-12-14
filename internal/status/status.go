// Package status gathers, for every ai-ws workspace in a repo, its td tasks,
// its agent and its PR, and flags the gaps between them. It only reads.
package status

import (
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/Buttars/kybern/internal/gh"
	"github.com/Buttars/kybern/internal/identity"
	"github.com/Buttars/kybern/internal/jj"
	"github.com/Buttars/kybern/internal/td"
	"github.com/Buttars/kybern/internal/ws"
)

const unknown = "?"

const (
	FlagPRNoAgent   = "PR without agent"
	FlagNotLanded   = "closed, not landed"
	FlagStale       = "stale"
	FlagNoWorkspace = "no workspace"
	FlagUnmanaged   = "outside remit"
)

type Row struct {
	Bookmark string
	Tasks    []td.Task
	Agent    string // agent status, "no agent", "no tab" or "?"
	PR       string // "#N STATE", "-" or "?"
	CI       string
	Flags    []string
}

// Collect builds one row per ai-ws workspace, then one per task whose
// bookmark: label names no workspace, then one, bookmark "-", for the
// unmanaged tasks. A source that can't be read (herdr not running, GitHub
// unreachable) shows as "?" rather than failing the command.
func Collect(repo *ws.Repo, tasks td.TD) ([]Row, error) {
	names, err := repo.JJ.WorkspaceNames()
	if err != nil {
		return nil, err
	}
	all, err := tasks.All()
	if err != nil {
		return nil, err
	}
	byBookmark := map[string][]td.Task{}
	var bookmarks []string
	var unmanaged []td.Task
	for _, t := range all {
		if ws.Unmanaged(t) {
			unmanaged = append(unmanaged, t)
			continue
		}
		b := t.Label("bookmark")
		if r := t.Label("repo"); b == "" || r != "" && r != repo.Name {
			continue
		}
		if byBookmark[b] == nil {
			bookmarks = append(bookmarks, b)
		}
		byBookmark[b] = append(byBookmark[b], t)
	}
	agents := readAgents(repo)
	github := newGitHub(repo)

	validations, err := repo.Store.Validations(repo.Root)
	if err != nil {
		return nil, err
	}
	// A validate workspace belongs to its task's row, which shows validating.
	validating := map[string]bool{}
	for _, v := range validations {
		if !v.Cleared {
			validating[v.Name] = true
		}
	}

	var rows []Row
	seen := map[string]bool{}
	for _, name := range names {
		if name == "default" || validating[name] {
			continue
		}
		if info, err := os.Stat(repo.Dir(name)); err != nil || !info.IsDir() {
			continue // not made by ai-ws
		}
		seen[name] = true
		rows = append(rows, workspaceRow(repo, name, byBookmark[name], agents, github))
	}
	for _, b := range bookmarks {
		if seen[b] || !slices.ContainsFunc(byBookmark[b], func(t td.Task) bool { return t.Status != "closed" }) {
			continue
		}
		rows = append(rows, Row{Bookmark: b, Tasks: byBookmark[b], Agent: "-", PR: "-", CI: "-", Flags: []string{FlagNoWorkspace}})
	}
	if len(unmanaged) > 0 {
		rows = append(rows, Row{Bookmark: "-", Tasks: unmanaged, Agent: "-", PR: "-", CI: "-", Flags: []string{FlagUnmanaged}})
	}
	return rows, nil
}

func workspaceRow(repo *ws.Repo, name string, tasks []td.Task, agents func(string) string, github *gh.GH) Row {
	row := Row{Bookmark: name, Tasks: tasks, Agent: agents(repo.TabLabel(name)), PR: "-", CI: "-"}
	b := jj.Bookmark(name)
	head, _ := repo.JJ.Revs(b)
	inTrunk := false
	if len(head) > 0 {
		inTrunk, _ = repo.JJ.Has(b + " & ::trunk()")
	}

	var pr *gh.PR
	prKnown := true
	if github == nil {
		prKnown = false
	} else if rec, err := repo.Store.LoadPR(repo.Root, name); err != nil {
		prKnown = false
	} else if rec != nil {
		pr, err = github.View(rec.Number)
		prKnown = err == nil
	} else if len(head) > 0 && !inTrunk {
		pr, err = github.PRForHead(name, head[0])
		if err == nil && pr != nil {
			pr, err = github.View(pr.Number)
		}
		prKnown = err == nil
	}
	switch {
	case !prKnown:
		row.PR, row.CI = unknown, unknown
	case pr != nil:
		row.PR = fmt.Sprintf("#%d %s", pr.Number, strings.ToLower(pr.State))
		row.CI = pr.CI()
	}

	hasAgent := row.Agent != "no tab" && row.Agent != "no agent" && row.Agent != unknown
	merged := pr != nil && pr.State == "MERGED"
	if pr != nil && pr.State == "OPEN" && !hasAgent && row.Agent != unknown {
		row.Flags = append(row.Flags, FlagPRNoAgent)
	}
	closed := len(tasks) > 0 && !slices.ContainsFunc(tasks, func(t td.Task) bool { return t.Status != "closed" })
	if closed && len(head) > 0 && !inTrunk && !merged && !repo.Store.Landed(repo.Root, name) {
		row.Flags = append(row.Flags, FlagNotLanded)
	}
	if len(head) == 0 || inTrunk || merged || len(tasks) == 0 && row.Agent == "no tab" {
		row.Flags = append(row.Flags, FlagStale)
	}
	return row
}

// readAgents lists herdr's tabs and agents once and returns a lookup of the
// agent state in the tab with a given label.
func readAgents(repo *ws.Repo) func(label string) string {
	tabs, err := repo.Herdr.Tabs()
	if err != nil {
		return func(string) string { return unknown }
	}
	agents, err := repo.Herdr.Agents()
	if err != nil {
		return func(string) string { return unknown }
	}
	return func(label string) string {
		tab, ok := tabs[label]
		if !ok {
			return "no tab"
		}
		for _, a := range agents {
			if a.TabID == tab {
				return a.Status
			}
		}
		return "no agent"
	}
}

// newGitHub returns gh acting as the repo's account, or nil when that
// account or its token can't be found.
func newGitHub(repo *ws.Repo) *gh.GH {
	x := identity.Resolver{R: repo.JJ.R, Store: repo.Store}
	login, err := x.Login(repo.JJ)
	if err != nil {
		return nil
	}
	token, err := x.Token(login)
	if err != nil {
		return nil
	}
	return &gh.GH{R: repo.JJ.R, Dir: repo.Root, Token: token}
}

func Print(w io.Writer, rows []Row) error {
	tw := tabwriter.NewWriter(w, 0, 0, 2, ' ', 0)
	fmt.Fprintln(tw, "BOOKMARK\tTASKS\tAGENT\tPR\tCI\tFLAGS")
	for _, r := range rows {
		tasks := make([]string, len(r.Tasks))
		for i, t := range r.Tasks {
			tasks[i] = t.ID + " " + t.Status
			if ws.IsValidating(t) {
				tasks[i] = t.ID + " " + ws.Validating
			}
		}
		fmt.Fprintf(tw, "%s\t%s\t%s\t%s\t%s\t%s\n", r.Bookmark, orDash(strings.Join(tasks, ", ")), r.Agent, r.PR, r.CI, orDash(strings.Join(r.Flags, "; ")))
	}
	return tw.Flush()
}

func orDash(s string) string {
	if s == "" {
		return "-"
	}
	return s
}
