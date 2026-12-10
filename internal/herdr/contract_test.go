package herdr_test

import (
	"testing"
	"time"

	"github.com/Buttars/kybern/internal/herdr"
	"github.com/Buttars/kybern/internal/testrepo"
)

// world is a herdr the contract suite can drive: the fake in testrepo, or a
// throwaway real herdr server behind -tags contract.
type world interface {
	Herdr() herdr.Herdr
	Dir() string
	// Agent is the command that starts an agent herdr reports as claude.
	Agent() string
}

// waitAgent waits for the agent in the tab labelled label to be idle: a real
// herdr detects it only once the command has started.
func waitAgent(t *testing.T, h herdr.Herdr, label string) herdr.Agent {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for {
		tab, err := h.TabID(label)
		if err != nil {
			t.Fatal(err)
		}
		if tab != "" {
			a, err := h.AgentInTab(tab)
			if err != nil {
				t.Fatal(err)
			}
			if a != nil && a.Idle() {
				return *a
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("no idle agent in tab %q", label)
		}
		time.Sleep(100 * time.Millisecond)
	}
}

func runContract(t *testing.T, w world) {
	h := w.Herdr()
	where := herdr.Where{Label: "remit-contract"}

	if err := h.OpenAgentTab(where, w.Dir(), "first", w.Agent(), []string{"REMIT_CONTRACT=1"}, false); err != nil {
		t.Fatalf("open in a new workspace: %v", err)
	}
	first := waitAgent(t, h, "first")
	if first.Agent != "claude" || first.PaneID == "" || first.TabID == "" {
		t.Fatalf("first = %+v", first)
	}

	if err := h.OpenAgentTab(where, w.Dir(), "second", w.Agent(), nil, false); err != nil {
		t.Fatalf("open in an existing workspace: %v", err)
	}
	second := waitAgent(t, h, "second")
	tabs, err := h.Tabs()
	if err != nil || tabs["first"] != first.TabID || tabs["second"] != second.TabID {
		t.Fatalf("Tabs = %v, %v", tabs, err)
	}

	if err := h.Prompt(second.PaneID, "hello"); err != nil {
		t.Fatalf("Prompt: %v", err)
	}
	if a, err := h.AgentInTab(second.TabID); err != nil || a == nil || a.Status != "working" || a.Idle() {
		t.Fatalf("after prompt = %+v, %v", a, err)
	}

	if err := h.FocusTab(first.TabID); err != nil {
		t.Fatalf("FocusTab: %v", err)
	}
	if err := h.FocusAgent(first.PaneID); err != nil {
		t.Fatalf("FocusAgent: %v", err)
	}
	h.Notify("remit contract", "body", "none")

	if err := h.CloseTab(second.TabID); err != nil {
		t.Fatalf("CloseTab: %v", err)
	}
	if tab, err := h.TabID("second"); err != nil || tab != "" {
		t.Fatalf("closed tab still listed: %q, %v", tab, err)
	}
	if a, err := h.AgentInTab(second.TabID); err != nil || a != nil {
		t.Fatalf("agent of a closed tab = %+v, %v", a, err)
	}
}

type fakeWorld struct{ e *testrepo.Env }

func (f fakeWorld) Herdr() herdr.Herdr { return herdr.Herdr{R: f.e.Runner()} }
func (f fakeWorld) Dir() string        { return f.e.Root }
func (f fakeWorld) Agent() string      { return "claude" }

func TestContractFake(t *testing.T) {
	runContract(t, fakeWorld{e: testrepo.New(t)})
}
