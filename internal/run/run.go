// Package run executes external commands behind an interface, so the jj, gh,
// herdr and td clients can be exercised against fakes in tests.
package run

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"strings"
)

// Cmd describes one command invocation.
type Cmd struct {
	Dir  string
	Name string
	Args []string
	// Show sends the command's output to the user's stderr instead of
	// capturing it.
	Show bool
	// Env overrides inherited environment variables; "KEY=" removes KEY.
	Env []string
	// MergeStderr returns stderr along with stdout.
	MergeStderr bool
}

func (c Cmd) String() string {
	return strings.TrimSpace(c.Name + " " + strings.Join(c.Args, " "))
}

// Runner runs a command and returns its stdout.
type Runner interface {
	Run(Cmd) (string, error)
}

// Func adapts a function to a Runner.
type Func func(Cmd) (string, error)

func (f Func) Run(c Cmd) (string, error) { return f(c) }

// Exec runs commands for real. Stdin is always /dev/null: nothing here is
// interactive, and a detached process must not compete for a terminal.
type Exec struct{}

func (Exec) Run(c Cmd) (string, error) {
	cmd := exec.Command(c.Name, c.Args...)
	cmd.Dir = c.Dir
	if len(c.Env) > 0 {
		cmd.Env = Environ(os.Environ(), c.Env)
	}
	var stdout, stderr bytes.Buffer
	if c.Show {
		cmd.Stdout = os.Stderr
		cmd.Stderr = os.Stderr
	} else {
		cmd.Stdout = &stdout
		cmd.Stderr = &stderr
	}
	if c.MergeStderr {
		cmd.Stderr = &stdout
	}
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			msg = strings.TrimSpace(stdout.String())
		}
		return stdout.String(), fmt.Errorf("%s: %w: %s", c, err, msg)
	}
	return stdout.String(), nil
}

// Environ applies overrides to base: each "KEY=VALUE" replaces KEY, and
// "KEY=" removes it.
func Environ(base, overrides []string) []string {
	drop := map[string]bool{}
	for _, o := range overrides {
		k, _, _ := strings.Cut(o, "=")
		drop[k] = true
	}
	var env []string
	for _, kv := range base {
		if k, _, _ := strings.Cut(kv, "="); !drop[k] {
			env = append(env, kv)
		}
	}
	for _, o := range overrides {
		if k, v, _ := strings.Cut(o, "="); k != "" && v != "" {
			env = append(env, o)
		}
	}
	return env
}
