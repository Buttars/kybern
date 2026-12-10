//go:build contract

package td_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Buttars/kybern/internal/run"
	"github.com/Buttars/kybern/internal/td"
)

type realWorld struct{ dir string }

func (w realWorld) td(t *testing.T, args ...string) string {
	t.Helper()
	out, err := run.Exec{}.Run(run.Cmd{Dir: w.dir, Name: "td", Args: args})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func (w realWorld) TD() td.TD { return td.TD{R: run.Exec{}, Dir: w.dir} }

func (w realWorld) Create(t *testing.T, title string, labels ...string) string {
	args := []string{"create", title, "--json"}
	if len(labels) > 0 {
		args = append(args, "--labels", strings.Join(labels, ","))
	}
	var res struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal([]byte(w.td(t, args...)), &res); err != nil || res.ID == "" {
		t.Fatalf("td create: %v", err)
	}
	return res.ID
}

func (w realWorld) DependOn(t *testing.T, id, dep string) { w.td(t, "dep", "add", id, dep) }

func (w realWorld) Start(t *testing.T, id string) { w.td(t, "start", id) }

func (w realWorld) Submit(t *testing.T, id string) {
	w.td(t, "start", id)
	w.td(t, "handoff", id, "--done", "contract", "--unverified", "none (contract test)")
	w.td(t, "review", id)
}

func TestContractReal(t *testing.T) {
	tmp := t.TempDir()
	t.Setenv("HOME", filepath.Join(tmp, "home"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "home", ".config"))
	t.Setenv("XDG_DATA_HOME", filepath.Join(tmp, "home", ".local", "share"))
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	// A td session of the caller (TD_TASK, close hooks) must not reach the
	// throwaway database.
	for _, kv := range os.Environ() {
		if k, _, _ := strings.Cut(kv, "="); strings.HasPrefix(k, "TD_") {
			t.Setenv(k, "")
			os.Unsetenv(k)
		}
	}
	w := realWorld{dir: filepath.Join(tmp, "repo")}
	if err := os.MkdirAll(w.dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if _, err := (run.Exec{}).Run(run.Cmd{Dir: w.dir, Name: "git", Args: []string{"init", "-q"}}); err != nil {
		t.Fatal(err)
	}
	w.td(t, "init")
	runContract(t, w)
}
