package status_test

import (
	"bytes"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/Buttars/kybern/internal/state"
	"github.com/Buttars/kybern/internal/status"
	"github.com/Buttars/kybern/internal/td"
	"github.com/Buttars/kybern/internal/testrepo"
	"github.com/Buttars/kybern/internal/ws"
)

func task(id, st, bookmark string, extra ...string) td.Task {
	return td.Task{ID: id, Title: id, Status: st, Labels: append([]string{"bookmark:" + bookmark}, extra...)}
}

func collect(t *testing.T, e *testrepo.Env) map[string]status.Row {
	t.Helper()
	repo := e.Repo()
	rows, err := status.Collect(repo, td.TD{R: e.Runner(), Dir: repo.Root})
	if err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := status.Print(&out, rows); err != nil {
		t.Fatal(err)
	}
	t.Log("\n" + out.String())
	byName := map[string]status.Row{}
	for _, r := range rows {
		if _, dup := byName[r.Bookmark]; dup {
			t.Fatalf("two rows for %s", r.Bookmark)
		}
		byName[r.Bookmark] = r
	}
	return byName
}

func head(e *testrepo.Env, name string) string {
	return strings.TrimSpace(e.JJ("log", "--no-graph", "--ignore-working-copy", "-r", name, "-T", "commit_id"))
}

func TestStatus(t *testing.T) {
	e := testrepo.New(t)
	e.Workspace("healthy", "master", "h.txt", "h\n")
	e.Tab("healthy", "working")
	e.PRs[1] = &testrepo.FakePR{Number: 1, Branch: "healthy", State: "OPEN", Head: head(e, "healthy"),
		Checks: []map[string]any{{"name": "build", "conclusion": "SUCCESS"}}}

	e.Workspace("orphan-pr", "master", "o.txt", "o\n")
	e.PRs[2] = &testrepo.FakePR{Number: 2, Branch: "orphan-pr", State: "OPEN", Head: head(e, "orphan-pr"),
		Checks: []map[string]any{{"name": "build", "conclusion": "FAILURE"}}}

	e.Workspace("unlanded", "master", "u.txt", "u\n")
	e.Tab("unlanded", "idle")

	e.Workspace("gone", "master", "g.txt", "g\n")
	e.Tab("gone", "idle")
	e.JJ("bookmark", "delete", "gone")

	e.Workspace("idle", "master", "i.txt", "i\n")

	e.Tasks = []td.Task{
		task("td-1", "in_progress", "healthy"),
		task("td-2", "in_review", "orphan-pr"),
		task("td-3", "closed", "unlanded"),
		task("td-4", "in_review", "gone"),
		task("td-5", "open", "ghost"),
		task("td-6", "closed", "finished"),
		task("td-7", "open", "elsewhere", "repo:other"),
	}

	rows := collect(t, e)
	want := map[string]struct {
		agent, pr, ci string
		flags         []string
	}{
		"healthy":   {"working", "#1 open", "pass", nil},
		"orphan-pr": {"no tab", "#2 open", "fail: build", []string{status.FlagPRNoAgent}},
		"unlanded":  {"idle", "-", "-", []string{status.FlagNotLanded}},
		"gone":      {"idle", "-", "-", []string{status.FlagStale}},
		"idle":      {"no tab", "-", "-", []string{status.FlagStale}},
		"ghost":     {"-", "-", "-", []string{status.FlagNoWorkspace}},
	}
	if len(rows) != len(want) {
		t.Errorf("got rows for %v, want %d", slices.Sorted(maps.Keys(rows)), len(want))
	}
	for name, w := range want {
		r, ok := rows[name]
		if !ok {
			t.Errorf("no row for %s", name)
			continue
		}
		if r.Agent != w.agent || r.PR != w.pr || r.CI != w.ci || !slices.Equal(r.Flags, w.flags) {
			t.Errorf("%s = agent %q, pr %q, ci %q, flags %q; want %q, %q, %q, %q", name, r.Agent, r.PR, r.CI, r.Flags, w.agent, w.pr, w.ci, w.flags)
		}
	}
	if r := rows["healthy"]; len(r.Tasks) != 1 || r.Tasks[0].ID != "td-1" {
		t.Errorf("healthy tasks = %v, want td-1", r.Tasks)
	}
}

func TestStatusListsWorkOutsideRemit(t *testing.T) {
	e := testrepo.New(t)
	e.Tasks = []td.Task{
		{ID: "td-1", Status: "in_progress"},
		{ID: "td-2", Status: "blocked"},
		{ID: "td-3", Status: "open"},
		{ID: "td-4", Status: "in_review"},
	}
	rows := collect(t, e)
	r, ok := rows["-"]
	if len(rows) != 1 || !ok {
		t.Fatalf("rows = %v, want one for the unmanaged tasks", slices.Sorted(maps.Keys(rows)))
	}
	var ids []string
	for _, t := range r.Tasks {
		ids = append(ids, t.ID)
	}
	if !slices.Equal(ids, []string{"td-1", "td-2"}) || !slices.Equal(r.Flags, []string{status.FlagUnmanaged}) {
		t.Fatalf("row = tasks %v, flags %q; want td-1 and td-2 flagged %q", ids, r.Flags, status.FlagUnmanaged)
	}
}

func TestStatusLandedIsNotFlagged(t *testing.T) {
	e := testrepo.New(t)
	e.Workspace("done", "master", "d.txt", "d\n")
	e.Tab("done", "idle")
	e.Tasks = []td.Task{task("td-1", "closed", "done")}
	if err := e.Store.MarkLanded(e.Root, "done"); err != nil {
		t.Fatal(err)
	}
	if r := collect(t, e)["done"]; len(r.Flags) != 0 {
		t.Fatalf("flags = %q, want none for a landed bookmark", r.Flags)
	}
}

func TestStatusOffline(t *testing.T) {
	e := testrepo.New(t)
	e.Workspace("w1", "master", "w.txt", "w\n")
	e.Tasks = []td.Task{task("td-1", "in_progress", "w1")}
	e.PRs[1] = &testrepo.FakePR{Number: 1, Branch: "w1", State: "OPEN", Head: head(e, "w1")}
	e.Fail["gh pr"] = true
	e.Fail["herdr"] = true

	r := collect(t, e)["w1"]
	if r.PR != "?" || r.CI != "?" || r.Agent != "?" {
		t.Fatalf("row = %+v, want PR, CI and agent unknown", r)
	}
	if len(r.Flags) != 0 {
		t.Fatalf("flags = %q, want none guessed from unknown columns", r.Flags)
	}
}

func TestStatusShowsValidating(t *testing.T) {
	e := testrepo.New(t)
	e.Workspace("fix", "master", "f.txt", "f\n")
	e.Workspace("fix-validate", "fix", "v.txt", "v\n")
	if err := e.Store.SaveValidation(state.Validation{Repo: e.Root, Task: "td-1", Name: "fix-validate"}); err != nil {
		t.Fatal(err)
	}
	e.Tasks = []td.Task{task("td-1", "in_review", "fix", ws.ValidateLabel, ws.Validating)}
	rows := collect(t, e)
	if _, ok := rows["fix-validate"]; ok {
		t.Error("validate workspace has a row of its own")
	}
	var out bytes.Buffer
	if err := status.Print(&out, []status.Row{rows["fix"]}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out.String(), "td-1 validating") {
		t.Errorf("status = %q", out.String())
	}
}
