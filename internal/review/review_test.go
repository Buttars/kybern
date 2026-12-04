package review

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"ai-ws/internal/td"
	"ai-ws/internal/testrepo"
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
		if err := rv.Closed(e.Root, id); err != nil {
			t.Fatal(err)
		}
	}
	if len(e.PRs) != 0 {
		t.Fatal("landed while td-b was still open")
	}
	// td-c belongs to the same bookmark name in another repo, so it does not count.
	e.Tasks[1].Status = "closed"
	if err := rv.Closed(e.Root, "td-b"); err != nil {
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
