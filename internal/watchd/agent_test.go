package watchd_test

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Buttars/kybern/internal/td"
	"github.com/Buttars/kybern/internal/testrepo"
)

// withAgents writes an ai-ws config with plan and build agents for claude.
func withAgents(t *testing.T) {
	t.Helper()
	dir := filepath.Join(os.Getenv("XDG_CONFIG_HOME"), "ai-ws")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	cfg := `{"agents":{"plan":{"claude":{"args":["--permission-mode","plan"]}},"build":{"claude":{"args":["--permission-mode","default"]}}}}`
	if err := os.WriteFile(filepath.Join(dir, "config.json"), []byte(cfg), 0o644); err != nil {
		t.Fatal(err)
	}
}

func paneRuns(e *testrepo.Env) []string {
	return e.Called("herdr", "pane run")
}

func TestPickupStartsEachTasksAgent(t *testing.T) {
	e, d := pickupEnv(t)
	withAgents(t)
	e.Tasks = []td.Task{
		spec("td-1", "Plan it", "open", "P1", "agent:plan"),
		spec("td-2", "Build it", "open", "P2"),
	}
	d.CheckAgents()
	runs := paneRuns(e)
	if len(runs) != 2 || !strings.HasSuffix(runs[0], " claude --permission-mode plan") || !strings.HasSuffix(runs[1], " claude --permission-mode default") {
		t.Fatalf("pane run = %v", runs)
	}
}

func TestPickupRefusesUnknownAgent(t *testing.T) {
	e, d := pickupEnv(t)
	withAgents(t)
	e.Tasks = []td.Task{spec("td-1", "Review it", "open", "P2", "agent:review")}
	d.CheckAgents()
	comments := e.Called("td", "comment td-1")
	if !slices.Contains(e.Tasks[0].Labels, "needs-info") || len(comments) != 1 || !strings.Contains(comments[0], "agent:review") {
		t.Fatalf("labels %v, comments %v", e.Tasks[0].Labels, comments)
	}
	if got := launched(e); len(got) != 0 {
		t.Fatalf("launched = %v", got)
	}
	d.CheckAgents()
	if got := e.Called("td", "comment td-1"); len(got) != 1 {
		t.Fatalf("commented again: %v", got)
	}
	e.Tasks[0].Labels = slices.DeleteFunc(e.Tasks[0].Labels, func(l string) bool { return l == "agent:review" })
	e.Tasks[0].Labels = append(e.Tasks[0].Labels, "agent:plan")
	d.CheckAgents()
	if slices.Contains(e.Tasks[0].Labels, "needs-info") || len(launched(e)) != 1 {
		t.Fatalf("labels %v, launched %v", e.Tasks[0].Labels, launched(e))
	}
}

func TestRejectedRelaunchStartsTheTasksAgent(t *testing.T) {
	e, d := rejectedEnv(t)
	withAgents(t)
	e.Tasks[0].Labels = append(e.Tasks[0].Labels, "agent:plan")
	e.Workspace("fix", "master", "f.txt", "f\n")
	d.CheckAgents()
	if runs := paneRuns(e); len(runs) != 1 || !strings.HasSuffix(runs[0], " claude --permission-mode plan") {
		t.Fatalf("pane run = %v", runs)
	}
}
