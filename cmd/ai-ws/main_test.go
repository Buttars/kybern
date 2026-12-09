package main

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// The test binary reruns itself as ai-ws, since main exits the process.
func TestMain(m *testing.M) {
	if args := os.Getenv("AI_WS_TEST_ARGS"); args != "" {
		os.Args = append([]string{"ai-ws"}, strings.Fields(args)...)
		main()
		os.Exit(0)
	}
	os.Exit(m.Run())
}

func TestUnknownCommandPrintsUsage(t *testing.T) {
	dir := t.TempDir()
	cmd := exec.Command(os.Args[0])
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "AI_WS_TEST_ARGS=some-name", "XDG_STATE_HOME="+dir, "TD_MONITOR=")
	out, err := cmd.CombinedOutput()
	var exit *exec.ExitError
	if !errors.As(err, &exit) || exit.ExitCode() != 2 {
		t.Fatalf("exit = %v, want status 2; output:\n%s", err, out)
	}
	if !strings.HasPrefix(string(out), "usage: ai-ws task ID") {
		t.Fatalf("output = %q, want usage", out)
	}
	if entries, _ := os.ReadDir(dir); len(entries) != 0 {
		t.Fatalf("left %d entries in %s, want none", len(entries), dir)
	}
}
