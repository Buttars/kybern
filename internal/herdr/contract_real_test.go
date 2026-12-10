//go:build contract

package herdr_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/Buttars/kybern/internal/herdr"
	"github.com/Buttars/kybern/internal/run"
)

// stubAgent reports itself idle, then working on each line it reads, the
// lifecycle herdr's integrations report for a real harness.
const stubAgent = `#!/bin/sh
herdr pane report-agent --source remit-contract --agent claude --state idle "$HERDR_PANE_ID" >/dev/null
while read line; do
  herdr pane report-agent --source remit-contract --agent claude --state working "$HERDR_PANE_ID" >/dev/null
done
`

type realWorld struct{ dir string }

func (w realWorld) Herdr() herdr.Herdr { return herdr.Herdr{R: run.Exec{}} }
func (w realWorld) Dir() string        { return w.dir }
func (w realWorld) Agent() string      { return filepath.Join(w.dir, "bin", "claude") }

func TestContractReal(t *testing.T) {
	// herdr's socket path must fit in sockaddr_un, which t.TempDir under a
	// long TMPDIR can exceed.
	dir, err := os.MkdirTemp("/tmp", "remit-herdr-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	for _, k := range []string{"HERDR_PANE_ID", "HERDR_TAB_ID", "HERDR_WORKSPACE_ID", "HERDR_ENV", "HERDR_AGENT"} {
		t.Setenv(k, "")
		os.Unsetenv(k)
	}
	home := filepath.Join(dir, "home")
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("XDG_STATE_HOME", filepath.Join(home, ".local", "state"))
	t.Setenv("XDG_RUNTIME_DIR", filepath.Join(dir, "run"))
	t.Setenv("HERDR_SOCKET_PATH", filepath.Join(dir, "h.sock"))
	for _, d := range []string{home, filepath.Join(dir, "run"), filepath.Join(dir, "bin")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	w := realWorld{dir: dir}
	if err := os.WriteFile(w.Agent(), []byte(stubAgent), 0o755); err != nil {
		t.Fatal(err)
	}

	server := exec.Command("herdr", "server")
	if err := server.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_, _ = run.Exec{}.Run(run.Cmd{Name: "herdr", Args: []string{"server", "stop"}})
		_ = server.Process.Kill()
		_ = server.Wait()
	})
	deadline := time.Now().Add(10 * time.Second)
	for {
		if _, err := w.Herdr().Tabs(); err == nil {
			break
		} else if time.Now().After(deadline) {
			t.Fatalf("herdr server did not start: %v", err)
		}
		time.Sleep(100 * time.Millisecond)
	}
	runContract(t, w)
}
