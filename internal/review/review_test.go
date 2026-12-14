package review

import (
	"io"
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

func TestNoBookmarkSaysWhyAndWhatToRun(t *testing.T) {
	for status, want := range map[string]string{
		"open":        "td-1 hasn't started, so it has no workspace; start it with remit run td-1",
		"in_progress": "td-1 is being worked outside remit, so it has no workspace or agent tab; remit run td-1 moves it into one",
		"blocked":     "td-1 is being worked outside remit",
		"in_review":   "td-1 was finished outside remit, so it has no bookmark to show",
		"closed":      "td-1 was finished outside remit",
	} {
		if err := noBookmark(td.Task{ID: "td-1", Status: status}); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("%s: err = %v, want %q", status, err, want)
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

func TestClosedQueuesWhenLastTaskCloses(t *testing.T) {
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
	holdWatchd(t, e)

	for _, id := range []string{"td-x", "td-a"} {
		if _, err := rv.Closed(e.Root, id); err != nil {
			t.Fatal(err)
		}
	}
	if reqs, _ := e.Store.QueuedLands(); len(reqs) != 0 {
		t.Fatalf("queued %+v while td-b was still open", reqs)
	}
	// td-c belongs to the same bookmark name in another repo, so it does not count.
	e.Tasks[1].Status = "closed"
	stopped, err := rv.Closed(e.Root, "td-b")
	if err != nil || stopped {
		t.Fatalf("stopped = %v, err = %v; want it left to the running watchd", stopped, err)
	}
	if len(e.PRs) != 0 {
		t.Fatal("landed in the hook")
	}
	if reqs, _ := e.Store.QueuedLands(); len(reqs) != 1 || reqs[0].Name != "w1" {
		t.Fatalf("queued = %+v, want w1", reqs)
	}
}

func TestClosedWithoutWatchdQueuesAndSaysHowToStartIt(t *testing.T) {
	e := testrepo.New(t)
	e.Workspace("w1", "master", "w1.txt", "one\n")
	e.Tasks = []td.Task{{ID: "td-a", Status: "closed", Labels: []string{"bookmark:w1"}}}
	rv := Reviewer{R: e.Runner(), Store: e.Store, Projects: t.TempDir(), TD: td.TD{R: e.Runner(), Dir: e.Root}}

	var stopped bool
	stderr := captureStderr(t, func() {
		var err error
		if stopped, err = rv.Closed(e.Root, "td-a"); err != nil {
			t.Fatal(err)
		}
	})
	if !stopped {
		t.Fatal("stopped = false with watchd not running")
	}
	if len(e.PRs) != 0 {
		t.Fatal("landed in the hook without watchd")
	}
	if reqs, _ := e.Store.QueuedLands(); len(reqs) != 1 || reqs[0].Name != "w1" {
		t.Fatalf("queued = %+v, want w1 for watchd to land once it starts", reqs)
	}
	if !strings.Contains(stderr, "watchd is not running") || !strings.Contains(stderr, StartWatchd) {
		t.Fatalf("stderr = %q, want it to say watchd is not running and how to start it", stderr)
	}
}

func holdWatchd(t *testing.T, e *testrepo.Env) {
	t.Helper()
	unlock, ok, err := e.Store.TryLock("watchd")
	if err != nil || !ok {
		t.Fatal("taking watchd's lock:", err)
	}
	t.Cleanup(unlock)
}

func captureStderr(t *testing.T, f func()) string {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	old := os.Stderr
	os.Stderr = w
	defer func() { os.Stderr = old }()
	f()
	w.Close()
	out, _ := io.ReadAll(r)
	return string(out)
}

// planWorkspace adds workspace name on master with bookmark name on its empty
// working copy, as remit run leaves it.
func planWorkspace(e *testrepo.Env, name string) {
	e.JJ("workspace", "add", "--name", name, "-r", "master", e.WS(name))
	e.Sh(e.WS(name), "jj", "bookmark", "create", name, "-r", "@")
}

func TestClosedDropsApprovedPlan(t *testing.T) {
	e := testrepo.New(t)
	planWorkspace(e, "p")
	e.Tab("p", "idle")
	e.Tasks = []td.Task{{ID: "td-p", Status: "closed", Labels: []string{"bookmark:p", "agent:plan"}}}
	rv := Reviewer{R: e.Runner(), Store: e.Store, Projects: t.TempDir(), TD: td.TD{R: e.Runner(), Dir: e.Root}}
	// Dropping needs no network, so it happens in the hook even with watchd up.
	unlock, ok, err := e.Store.TryLock("watchd")
	if err != nil || !ok {
		t.Fatal("taking watchd's lock:", err)
	}
	defer unlock()

	if _, err := rv.Closed(e.Root, "td-p"); err != nil {
		t.Fatal(err)
	}
	if taken, _ := e.Repo().JJ.BookmarkTaken("p"); taken {
		t.Fatal("bookmark kept")
	}
	if _, err := os.Stat(e.WS("p")); err == nil {
		t.Fatal("workspace kept")
	}
	if len(e.PRs) != 0 {
		t.Fatal("a plan was landed")
	}
	if reqs, _ := e.Store.QueuedLands(); len(reqs) != 0 {
		t.Fatalf("queued = %+v, want nothing for watchd", reqs)
	}
}

func TestClosedKeepsPlanWithCommits(t *testing.T) {
	e := testrepo.New(t)
	planWorkspace(e, "p")
	// Past the bookmark, where an agent's `jj describe; jj new` leaves them.
	e.Write("p", "stray.txt", "x\n")
	e.Sh(e.WS("p"), "jj", "describe", "-m", "stray")
	e.Sh(e.WS("p"), "jj", "new")
	e.Tasks = []td.Task{{ID: "td-p", Status: "closed", Labels: []string{"bookmark:p", "agent:plan"}}}
	rv := Reviewer{R: e.Runner(), Store: e.Store, Projects: t.TempDir(), TD: td.TD{R: e.Runner(), Dir: e.Root}}

	if _, err := rv.Closed(e.Root, "td-p"); err != nil {
		t.Fatal(err)
	}
	if taken, _ := e.Repo().JJ.BookmarkTaken("p"); !taken {
		t.Fatal("bookmark dropped with commits on it")
	}
	if _, err := os.Stat(e.WS("p")); err != nil {
		t.Fatal("workspace removed with commits in it")
	}
	if len(e.PRs) != 0 {
		t.Fatal("a plan was landed")
	}
	if got := e.Called("herdr", "notification"); len(got) != 1 || !strings.Contains(got[0], "1 commit(s)") {
		t.Fatalf("notifications = %v, want one asking about the commit", got)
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
