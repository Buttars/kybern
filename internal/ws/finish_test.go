package ws_test

import (
	"testing"

	"github.com/Buttars/kybern/internal/td"
	"github.com/Buttars/kybern/internal/testrepo"
)

func TestFinishRemovesAtOnceWithoutPrompting(t *testing.T) {
	e := testrepo.New(t)
	e.Workspace("w1", "master", "w1.txt", "one\n")
	e.Tab("w1", "idle")
	e.Tasks = []td.Task{{ID: "td-1", Status: "closed", Labels: []string{"bookmark:w1"}}}
	if err := e.Repo().Finish("w1"); err != nil {
		t.Fatal(err)
	}
	if exists(e.WS("w1")) {
		t.Fatal("landed workspace kept")
	}
	if prompts := e.Called("herdr", "agent prompt"); len(prompts) != 0 {
		t.Fatalf("prompts = %v, want none", prompts)
	}
}

func TestDropPlanDeletesTheBranchFromTheRemote(t *testing.T) {
	e := testrepo.New(t)
	e.JJ("workspace", "add", "--name", "p1", "-r", "master", e.WS("p1"))
	e.JJ("bookmark", "create", "p1", "-r", "master")
	e.JJ("bookmark", "track", "p1", "--remote", "origin")
	e.JJ("git", "push", "--remote", "origin", "-b", "p1")
	if err := e.Repo().DropPlan("p1"); err != nil {
		t.Fatal(err)
	}
	if got := e.RemoteHead("p1"); got != "" {
		t.Fatalf("plan branch still on the remote at %s", got)
	}
}
