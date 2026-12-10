//go:build contract

package gh_test

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Buttars/kybern/internal/gh"
	"github.com/Buttars/kybern/internal/run"
)

// realWorld is a fresh clone of the sandbox repo REMIT_CONTRACT_GH_REPO. It
// runs as gh's active account: unlike the other contract suites, this one
// needs the user's real gh login.
type realWorld struct {
	dir, base string
}

func (w realWorld) sh(t *testing.T, name string, args ...string) string {
	t.Helper()
	out, err := run.Exec{}.Run(run.Cmd{Dir: w.dir, Name: name, Args: args})
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(out)
}

func (w realWorld) GH() gh.GH    { return gh.GH{R: run.Exec{}, Dir: w.dir} }
func (w realWorld) Base() string { return w.base }

func (w realWorld) Push(t *testing.T, branch string) string {
	w.sh(t, "git", "-c", "user.name=remit contract", "-c", "user.email=contract@example.com",
		"commit", "-q", "--allow-empty", "-m", "remit contract "+branch)
	w.sh(t, "git", "push", "-q", "origin", "HEAD:refs/heads/"+branch)
	return w.sh(t, "git", "rev-parse", "HEAD")
}

func (w realWorld) Close(t *testing.T, number int) {
	w.sh(t, "gh", "pr", "close", strconv.Itoa(number), "--delete-branch")
}

func TestContractReal(t *testing.T) {
	repo := os.Getenv("REMIT_CONTRACT_GH_REPO")
	if repo == "" {
		t.Fatal("set REMIT_CONTRACT_GH_REPO=OWNER/REPO: a sandbox repo gh's active account can push to and open PRs on")
	}
	t.Setenv("GIT_CONFIG_GLOBAL", "/dev/null")
	w := realWorld{dir: filepath.Join(t.TempDir(), "repo")}
	if _, err := (run.Exec{}).Run(run.Cmd{Name: "gh", Args: []string{"repo", "clone", repo, w.dir, "--", "-q", "--depth", "1"}}); err != nil {
		t.Fatal(err)
	}
	w.base = strings.TrimPrefix(w.sh(t, "git", "rev-parse", "--abbrev-ref", "origin/HEAD"), "origin/")
	runContract(t, w)
}
