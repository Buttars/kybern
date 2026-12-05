package ws_test

import (
	"os"
	"slices"
	"strings"
	"testing"

	"ai-ws/internal/td"
	"ai-ws/internal/testrepo"
	"ai-ws/internal/ws"
)

func TestSlug(t *testing.T) {
	for title, want := range map[string]string{
		"ai-ws: launch an agent for a task":        "ai-ws-launch-an-agent-for-a",
		"  Fix   the BUG!! ":                       "fix-the-bug",
		"Ünïcode → arrows":                         "n-code-arrows",
		"watchd: block tasks whose agent died":     "watchd-block-tasks-whose-agent",
		"exactly-thirty-characters-long":           "exactly-thirty-characters-long",
		"exactly thirty characters long and more":  "exactly-thirty-characters-long",
		"supercalifragilisticexpialidocious-words": "supercalifragilisticexpialidoc",
		"!!!": "",
	} {
		got := ws.Slug(title)
		if got != want {
			t.Errorf("Slug(%q) = %q, want %q", title, got, want)
		}
		if len(got) > ws.MaxName {
			t.Errorf("Slug(%q) = %q, longer than %d", title, got, ws.MaxName)
		}
	}
}

func TestUniqueSuffixesWithinCap(t *testing.T) {
	base := "exactly-thirty-characters-long"
	taken := map[string]bool{base: true, "exactly-thirty-characters-2": true}
	got, err := ws.Unique(base, func(n string) (bool, error) { return taken[n], nil })
	if err != nil {
		t.Fatal(err)
	}
	if got != "exactly-thirty-characters-3" {
		t.Fatalf("Unique = %q", got)
	}
}

func TestNewNameAvoidsTakenNames(t *testing.T) {
	e := testrepo.New(t)
	e.Workspace("local", "master", "l.txt", "l\n")
	e.Sh(e.Remote, "git", "branch", "remote", "master")
	e.JJ("git", "fetch")
	if err := os.MkdirAll(e.WS("dir"), 0o755); err != nil {
		t.Fatal(err)
	}
	repo := e.Repo()
	for title, want := range map[string]string{
		"Local":  "local-2",
		"Remote": "remote-2",
		"Dir":    "dir-2",
		"Free":   "free",
		"?":      "td-1",
	} {
		got, err := repo.NewName("td-1", title)
		if err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("NewName(%q) = %q, want %q", title, got, want)
		}
	}
}

func launch(t *testing.T, e *testrepo.Env, l ws.Launch) string {
	t.Helper()
	name, err := e.Repo().Launch(td.TD{R: e.Runner(), Dir: e.Root}, l)
	if err != nil {
		t.Fatal(err)
	}
	return name
}

func TestLaunchLabelsBeforeAgentAndScopesTab(t *testing.T) {
	e := testrepo.New(t)
	e.Tasks = []td.Task{{ID: "td-1", Title: "Add a thing", Status: "open"}}

	name := launch(t, e, ws.Launch{Task: "td-1", Agent: "claude"})

	if name != "add-a-thing" || !slices.Contains(e.Tasks[0].Labels, "bookmark:add-a-thing") {
		t.Fatalf("name %q, labels %v", name, e.Tasks[0].Labels)
	}
	var order []string
	for _, c := range e.Calls {
		switch s := c.String(); {
		case strings.HasPrefix(s, "td update"):
			order = append(order, "label")
		case strings.HasPrefix(s, "herdr tab create"):
			order = append(order, "tab")
			if !strings.Contains(s, "--env TD_TASK=td-1") || !strings.Contains(s, "--no-focus") {
				t.Errorf("tab create = %q", s)
			}
		case strings.HasPrefix(s, "herdr agent prompt"):
			order = append(order, "prompt")
			if !strings.HasSuffix(s, "Work td-1.") {
				t.Errorf("prompt = %q", s)
			}
		}
	}
	if strings.Join(order, ",") != "label,tab,prompt" {
		t.Fatalf("order = %v", order)
	}
	if got := e.Log("add-a-thing-"); len(got) != 1 || got[0] != "base" {
		t.Fatalf("parent of new bookmark = %v, want trunk", got)
	}
	if roots, err := e.Store.Repos(); err != nil || len(roots) != 1 {
		t.Fatalf("Repos = %v, %v; want the repo registered for watchd", roots, err)
	}
}

func TestLaunchStacksOnParent(t *testing.T) {
	e := testrepo.New(t)
	e.Workspace("parent", "master", "p.txt", "p\n")
	e.Tasks = []td.Task{{ID: "td-2", Title: "Child", Status: "open"}}

	launch(t, e, ws.Launch{Task: "td-2", On: "parent", Agent: "claude"})

	if got := e.Log("child-"); len(got) != 1 || got[0] != "parent work" {
		t.Fatalf("parent of child = %v, want parent's head", got)
	}
}

func TestLaunchUndoesWorkspaceWhenLabelFails(t *testing.T) {
	e := testrepo.New(t)
	e.Tasks = []td.Task{{ID: "td-1", Title: "Thing", Status: "open"}}
	e.Fail["td update"] = true

	if _, err := e.Repo().Launch(td.TD{R: e.Runner(), Dir: e.Root}, ws.Launch{Task: "td-1", Agent: "claude"}); err == nil {
		t.Fatal("Launch succeeded although labelling failed")
	}
	if exists(e.WS("thing")) {
		t.Fatal("workspace kept")
	}
	if taken, _ := e.Repo().JJ.BookmarkTaken("thing"); taken {
		t.Fatal("bookmark kept")
	}
	if len(e.Called("herdr", "tab create")) != 0 {
		t.Fatal("agent started without a label")
	}
}

func TestLaunchNoWaitKeepsPromptForLateAgent(t *testing.T) {
	e := testrepo.New(t)
	e.LateAgents = true
	e.Tasks = []td.Task{{ID: "td-1", Title: "Slow start", Status: "open"}}

	name := launch(t, e, ws.Launch{Task: "td-1", Agent: "claude", NoWait: true})

	repo := e.Repo()
	if err := ws.Deliver(e.Store, repo.Herdr); err != nil {
		t.Fatal(err)
	}
	if got := e.Called("herdr", "notification"); len(got) != 0 {
		t.Fatalf("notifications = %v, want the prompt kept for the agent", got)
	}
	e.Tab(name, "idle")
	if err := ws.Deliver(e.Store, repo.Herdr); err != nil {
		t.Fatal(err)
	}
	if got := e.Called("herdr", "agent prompt"); len(got) != 1 || !strings.HasSuffix(got[0], "Work td-1.") {
		t.Fatalf("prompts = %v", got)
	}
}
