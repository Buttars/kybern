package review

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Buttars/kybern/internal/td"
	"github.com/Buttars/kybern/internal/testrepo"
	"github.com/Buttars/kybern/internal/ws"
)

func TestTargetDir(t *testing.T) {
	projects := t.TempDir()
	if err := os.Mkdir(filepath.Join(projects, "brand"), 0o755); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		repo    string
		want    string
		wantErr bool
	}{
		{"", "/cwd", false},
		{"brand", filepath.Join(projects, "brand"), false},
		{"..", "", true},
		{"../etc", "", true},
		{"a/b", "", true},
		{"missing", "", true},
	}
	for _, tt := range tests {
		got, err := Target{Bookmark: "b", Repo: tt.repo}.Dir(projects, "/cwd")
		if (err != nil) != tt.wantErr || got != tt.want {
			t.Errorf("repo:%q → %q, %v", tt.repo, got, err)
		}
	}
}

func TestShowDiffEmptyBookmark(t *testing.T) {
	e := testrepo.New(t)
	e.JJ("new", "master")
	e.JJ("bookmark", "create", "empty", "-r", "@")
	bin := t.TempDir()
	marker := filepath.Join(bin, "ran")
	if err := os.WriteFile(filepath.Join(bin, "diffnav"), []byte("#!/bin/sh\ntouch "+marker+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	rv := Reviewer{R: e.Runner(), Store: e.Store, TD: td.TD{R: e.Runner(), Dir: e.Root}}

	err := rv.ShowDiff(e.Root, Target{Bookmark: "empty"})
	if err == nil || !strings.Contains(err.Error(), "empty") {
		t.Fatalf("err = %v, want one naming the bookmark", err)
	}
	if _, err := os.Stat(marker); err == nil {
		t.Fatal("diffnav started on an empty diff")
	}
}

func TestShowDiffNonEmptyBookmark(t *testing.T) {
	e := testrepo.New(t)
	e.Workspace("w1", "master", "w1.txt", "one\n")
	bin := t.TempDir()
	got := filepath.Join(bin, "stdin")
	if err := os.WriteFile(filepath.Join(bin, "diffnav"), []byte("#!/bin/sh\ncat > "+got+"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	rv := Reviewer{R: e.Runner(), Store: e.Store, TD: td.TD{R: e.Runner(), Dir: e.Root}}

	if err := rv.ShowDiff(e.Root, Target{Bookmark: "w1"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(got)
	if err != nil || !strings.Contains(string(data), "w1.txt") {
		t.Fatalf("diffnav stdin = %q, %v; want the bookmark's diff", data, err)
	}
}

func TestClosedLandsWhenLastTaskCloses(t *testing.T) {
	e := testrepo.New(t)
	e.Workspace("w1", "master", "w1.txt", "one\n")
	e.Tab("w1", "idle")
	e.Tasks = []td.Task{
		{ID: "td-a", Status: "closed", Labels: []string{"bookmark:w1"}},
		{ID: "td-b", Status: "in_review", Labels: []string{"bookmark:w1"}},
		{ID: "td-c", Status: "in_review", Labels: []string{"bookmark:w1", "repo:elsewhere"}},
		{ID: "td-x", Status: "closed"},
	}
	rv := Reviewer{R: e.Runner(), Store: e.Store, Projects: t.TempDir(), TD: td.TD{R: e.Runner(), Dir: e.Root}}

	for _, id := range []string{"td-x", "td-a"} {
		if _, err := rv.Closed(e.Root, id); err != nil {
			t.Fatal(err)
		}
	}
	if len(e.PRs) != 0 {
		t.Fatal("landed while td-b was still open")
	}
	// td-c belongs to the same bookmark name in another repo, so it does not count.
	e.Tasks[1].Status = "closed"
	if _, err := rv.Closed(e.Root, "td-b"); err != nil {
		t.Fatal(err)
	}
	if len(e.PRs) != 1 {
		t.Fatalf("PRs = %d, want the bookmark landed", len(e.PRs))
	}
	if rec, _ := e.Store.LoadPR(e.Root, "w1"); rec == nil || rec.Login != "me" {
		t.Fatalf("PR record = %+v, want it handled as the repo's account", rec)
	}
	for _, c := range e.Calls {
		if c.Name == "gh" && c.Args[0] == "pr" && !slices.Contains(c.Env, "GH_TOKEN=tok-me") {
			t.Fatalf("%s ran without the repo account's token (env %v)", c, c.Env)
		}
	}
}

func TestClosedLeavesLandingToWatchd(t *testing.T) {
	e := testrepo.New(t)
	e.Workspace("w1", "master", "w1.txt", "one\n")
	e.Tasks = []td.Task{{ID: "td-a", Status: "closed", Labels: []string{"bookmark:w1"}}}
	rv := Reviewer{R: e.Runner(), Store: e.Store, Projects: t.TempDir(), TD: td.TD{R: e.Runner(), Dir: e.Root}}
	unlock, ok, err := e.Store.TryLock("watchd")
	if err != nil || !ok {
		t.Fatal("taking watchd's lock:", err)
	}
	defer unlock()

	landed, err := rv.Closed(e.Root, "td-a")
	if err != nil || landed {
		t.Fatalf("landed = %v, err = %v; want it left to watchd", landed, err)
	}
	if len(e.PRs) != 0 {
		t.Fatal("landed in the hook while watchd runs")
	}
	if reqs, _ := e.Store.QueuedLands(); len(reqs) != 1 || reqs[0].Name != "w1" {
		t.Fatalf("queued = %+v", reqs)
	}
}

func TestApprovable(t *testing.T) {
	tasks := []td.Task{
		{ID: "td-a", Title: "A", Labels: []string{"bookmark:w1"}},
		{ID: "td-b", Title: "B", Labels: []string{"bookmark:w2"}},
		{ID: "td-c", Title: "C", Labels: []string{"bookmark:w1", "repo:other"}},
		{ID: "td-d", Title: "D"},
	}
	if got := approvable(tasks, "w1", "proj"); !slices.Equal(got, []string{"td-a\tA"}) {
		t.Errorf("in workspace w1: %q", got)
	}
	want := []string{"td-a\tA\tw1", "td-b\tB\tw2", "td-c\tC\tw1"}
	if got := approvable(tasks, "", "proj"); !slices.Equal(got, want) {
		t.Errorf("outside a workspace: %q, want %q", got, want)
	}
}

func TestValidatingWarnings(t *testing.T) {
	tasks := []td.Task{
		{ID: "td-1", Status: "in_review", Labels: []string{"bookmark:a", ws.ValidateLabel, ws.Validating}},
		{ID: "td-2", Status: "in_review", Labels: []string{"bookmark:a", ws.ValidateLabel}},
		{ID: "td-3", Status: "in_review", Labels: []string{"bookmark:b", ws.Validating}},
	}
	got := validatingWarnings(tasks, []string{"td-1", "td-2"})
	if len(got) != 1 || !strings.Contains(got[0], "td-1 is still validating") {
		t.Fatalf("warnings = %q", got)
	}
}
