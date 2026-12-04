package watchd_test

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"ai-ws/internal/gh"
	"ai-ws/internal/land"
	"ai-ws/internal/testrepo"
	"ai-ws/internal/watchd"
)

// opened lands w1 as a PR and returns the daemon following it.
func opened(t *testing.T) (*testrepo.Env, *watchd.Daemon) {
	t.Helper()
	e := testrepo.New(t)
	e.Workspace("w1", "master", "w1.txt", "one\n")
	e.Tab("w1", "idle")
	repo := e.Repo()
	if err := (&land.Lander{Repo: repo, GH: gh.GH{R: e.Runner(), Dir: repo.Root}}).Land("w1"); err != nil {
		t.Fatal(err)
	}
	return e, &watchd.Daemon{R: e.Runner(), Store: e.Store}
}

func poll(t *testing.T, e *testrepo.Env, d *watchd.Daemon) []string {
	t.Helper()
	before := len(e.Called("herdr", "agent prompt"))
	e.Tab("w1", "idle")
	rec, err := e.Store.LoadPR(e.Root, "w1")
	if err != nil || rec == nil {
		t.Fatalf("PR record: %v, %v", rec, err)
	}
	if err := d.PollPR(*rec); err != nil {
		t.Fatal(err)
	}
	return e.Called("herdr", "agent prompt")[before:]
}

func comment(who, at, body string) map[string]any {
	return map[string]any{"author": map[string]any{"login": who}, "createdAt": at, "body": body}
}

func TestRelaysReviewActivityOnce(t *testing.T) {
	e, d := opened(t)
	pr := e.PRs[1]

	if got := poll(t, e, d); len(got) != 0 {
		t.Fatalf("quiet PR prompted: %v", got)
	}
	pr.Comments = append(pr.Comments,
		comment("me", "2026-12-04T10:00:00Z", "Please rename this."),
		comment("me", "2026-12-04T10:01:00Z", "Done, renamed. "+land.Marker))
	pr.Inline = append(pr.Inline, map[string]any{"user": map[string]any{"login": "alice"}, "created_at": "2026-12-04T10:02:00Z", "body": "nit"})
	got := poll(t, e, d)
	if len(got) != 1 || !strings.Contains(got[0], "2 new review comment(s) from alice, me") {
		t.Fatalf("prompts = %v, want one for the two reviewer comments", got)
	}
	if got := poll(t, e, d); len(got) != 0 {
		t.Fatalf("seen activity relayed again: %v", got)
	}
}

func TestRelaysFailingChecksOncePerHead(t *testing.T) {
	e, d := opened(t)
	pr := e.PRs[1]
	pr.Checks = []map[string]any{{"name": "build", "conclusion": "FAILURE"}, {"name": "lint", "conclusion": "SUCCESS"}}

	if got := poll(t, e, d); len(got) != 1 || !strings.Contains(got[0], "failing on PR") || !strings.Contains(got[0], "build") {
		t.Fatalf("prompts = %v", got)
	}
	if got := poll(t, e, d); len(got) != 0 {
		t.Fatalf("same head reported twice: %v", got)
	}
	pr.Head = "new-head"
	if got := poll(t, e, d); len(got) != 1 {
		t.Fatalf("new failing head not reported: %v", got)
	}
}

func TestMergedRemovesWorkspace(t *testing.T) {
	e, d := opened(t)
	e.PRs[1].State = "MERGED"
	poll(t, e, d)
	if _, err := os.Stat(e.WS("w1")); err == nil {
		t.Fatal("workspace kept after merge")
	}
	if rec, _ := e.Store.LoadPR(e.Root, "w1"); rec != nil {
		t.Fatal("merged PR still followed")
	}
	if len(e.Called("herdr", "tab close")) != 1 {
		t.Fatal("tab not closed after merge")
	}
}

func TestClosedKeepsWorkspace(t *testing.T) {
	e, d := opened(t)
	e.PRs[1].State = "CLOSED"
	poll(t, e, d)
	if _, err := os.Stat(e.WS("w1")); err != nil {
		t.Fatal("workspace removed for an unmerged PR")
	}
	if rec, _ := e.Store.LoadPR(e.Root, "w1"); rec != nil {
		t.Fatal("closed PR still followed")
	}
}

func TestSingleInstance(t *testing.T) {
	e := testrepo.New(t)
	unlock, ok, err := e.Store.TryLock("watchd")
	if err != nil || !ok {
		t.Fatalf("lock: %v %v", ok, err)
	}
	defer unlock()
	err = (&watchd.Daemon{R: e.Runner(), Store: e.Store}).Run(context.Background())
	if !errors.Is(err, watchd.ErrRunning) {
		t.Fatalf("second daemon: %v, want ErrRunning", err)
	}
}

func TestAgentAccountCommentsIgnored(t *testing.T) {
	pr := &gh.PR{Comments: []gh.Comment{
		{Author: gh.Author{Login: "agentbot"}, CreatedAt: "2026-12-04T10:00:00Z", Body: "Fixed."},
		{Author: gh.Author{Login: "me"}, CreatedAt: "2026-12-04T10:01:00Z", Body: "Thanks, one more thing."},
	}}
	count, authors, latest := watchd.Activity(pr, nil, "", "agentbot")
	if count != 1 || len(authors) != 1 || authors[0] != "me" || latest != "2026-12-04T10:01:00Z" {
		t.Fatalf("Activity = %d %v %s, want only the user's comment", count, authors, latest)
	}
}
