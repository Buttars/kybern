package ws_test

import (
	"strings"
	"testing"
	"time"

	"github.com/Buttars/kybern/internal/td"
	"github.com/Buttars/kybern/internal/testrepo"
	"github.com/Buttars/kybern/internal/ws"
)

// landed has bookmark w1's work landed, its agent idle in its tab and its
// task td-1 closed.
func landed(t *testing.T) *testrepo.Env {
	t.Helper()
	e := testrepo.New(t)
	e.Workspace("w1", "master", "w1.txt", "one\n")
	e.Tab("w1", "idle")
	e.Tasks = []td.Task{{ID: "td-1", Status: "closed", Labels: []string{"bookmark:w1"}}}
	return e
}

func finishing(t *testing.T, e *testrepo.Env) {
	t.Helper()
	fins, err := e.Store.Finishings()
	if err != nil || len(fins) != 1 {
		t.Fatalf("finishing = %v, %v; want w1 waiting", fins, err)
	}
	if err := e.Repo().FinishPending(fins[0]); err != nil {
		t.Fatal(err)
	}
}

func TestFinishAsksForSummaryThenRemoves(t *testing.T) {
	e := landed(t)
	if err := e.Repo().Finish("w1", "The PR for w1 merged"); err != nil {
		t.Fatal(err)
	}
	prompts := e.Called("herdr", "agent prompt")
	if len(prompts) != 1 || !strings.Contains(prompts[0], "td comment td-1") || !strings.Contains(prompts[0], ws.SummaryPrefix) {
		t.Fatalf("prompts = %v, want the summary request", prompts)
	}
	if !exists(e.WS("w1")) {
		t.Fatal("workspace removed before the summary")
	}

	finishing(t, e) // no summary yet
	if !exists(e.WS("w1")) {
		t.Fatal("removed with no summary written")
	}

	e.Comments = map[string][]td.Comment{"td-1": {{Text: "Session summary: did the thing", CreatedAt: time.Now().Format(time.RFC3339Nano)}}}
	e.Tab("w1", "working")
	finishing(t, e)
	if !exists(e.WS("w1")) {
		t.Fatal("removed while the agent was still working")
	}

	e.Tab("w1", "idle")
	finishing(t, e)
	if exists(e.WS("w1")) {
		t.Fatal("workspace kept after the summary")
	}
	if fins, _ := e.Store.Finishings(); len(fins) != 0 {
		t.Fatalf("still waiting: %v", fins)
	}
}

func TestFinishGivesUpAfterTheWait(t *testing.T) {
	e := landed(t)
	defer func(d time.Duration) { ws.SummaryWait = d }(ws.SummaryWait)
	ws.SummaryWait = 0
	if err := e.Repo().Finish("w1", "merged"); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Millisecond)
	finishing(t, e)
	if exists(e.WS("w1")) {
		t.Fatal("kept past the wait")
	}
}

func TestFinishWithoutAgentRemovesAtOnce(t *testing.T) {
	e := landed(t)
	e.Tab("w1", "") // tab left, agent gone
	if err := e.Repo().Finish("w1", "merged"); err != nil {
		t.Fatal(err)
	}
	if exists(e.WS("w1")) {
		t.Fatal("waited on an agent that is gone")
	}
	if len(e.Called("herdr", "agent prompt")) != 0 {
		t.Fatal("prompted a missing agent")
	}
}
