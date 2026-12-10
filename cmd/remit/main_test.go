package main

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"reflect"
	"strings"
	"testing"

	"github.com/Buttars/kybern/internal/run"
	"github.com/Buttars/kybern/internal/ws"
)

// The test binary reruns itself as remit or ai-ws, since a command may exit
// the process (watchd, session-exec) and reads the process's streams.
func TestMain(m *testing.M) {
	if args := os.Getenv("REMIT_TEST_ARGS"); args != "" {
		var argv []string
		if err := json.Unmarshal([]byte(args), &argv); err != nil {
			panic(err)
		}
		os.Exit(Main(os.Getenv("REMIT_TEST_NAME"), argv))
	}
	os.Exit(m.Run())
}

type result struct {
	code           int
	stdout, stderr string
}

// invoke runs name with args in an empty directory, outside any session.
func invoke(t *testing.T, name string, args ...string) (result, string) {
	t.Helper()
	dir := t.TempDir()
	argv, _ := json.Marshal(args)
	cmd := exec.Command(os.Args[0])
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "REMIT_TEST_ARGS="+string(argv), "REMIT_TEST_NAME="+name,
		"XDG_STATE_HOME="+dir+"/state", "XDG_CONFIG_HOME="+dir+"/config",
		"TD_MONITOR=", "REMIT_TASK=", "TD_TASK=")
	var out, errOut strings.Builder
	cmd.Stdout, cmd.Stderr = &out, &errOut
	err := cmd.Run()
	r := result{stdout: out.String(), stderr: errOut.String()}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		r.code = exit.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return r, dir
}

func TestExitCodes(t *testing.T) {
	cases := []struct {
		name   string
		args   []string
		code   int
		stderr string
	}{
		{"remit", nil, 2, "remit: no command given"},
		{"remit", []string{"some-name"}, 2, `remit: unknown command "some-name"`},
		{"remit", []string{"task"}, 2, "remit: task needs a command"},
		{"remit", []string{"session", "go"}, 2, `remit: unknown command "session go"`},
		{"remit", []string{"run"}, 2, "remit: wrong number of arguments\nusage: remit run WORK"},
		{"remit", []string{"run", "td-1", "td-2"}, 2, "remit: wrong number of arguments"},
		{"remit", []string{"run", "td-1", "--bogus"}, 2, "remit: unknown flag --bogus"},
		{"remit", []string{"run", "td-1", "--on"}, 2, "remit: --on needs a value"},
		{"remit", []string{"pickup", "maybe"}, 2, `remit: pickup takes on or off, not "maybe"`},
		{"remit", []string{"session", "tell", "b1", "hello"}, 2, "remit: wrong number of arguments"},
		{"remit", []string{"session", "tell", "b1"}, 2, "remit: the text goes in -m TEXT"},
		{"remit", []string{"task", "verdict", "maybe", "-m", "x"}, 2, `remit: verdict is pass, fail, gap or steered, not "maybe"`},
		{"remit", []string{"task", "verdict", "steered", "-m", "x"}, 2, "remit: verdict steered takes no -m"},
		{"remit", []string{"task", "verdict", "pass", "-m", "ok"}, 1, "remit: remit task verdict acts on a session's task, and REMIT_TASK is not set"},
		{"remit", []string{"task", "reply", "-m", "ok", "--pr", "x"}, 2, `remit: --pr takes a PR number, not "x"`},
		{"remit", []string{"done", "b1"}, 1, "remit: "},
		{"remit", []string{"help"}, 0, ""},
		{"remit", []string{"help", "session", "tell"}, 0, ""},
		{"remit", []string{"help", "nothing"}, 2, `remit: no help for "nothing"`},
		{"remit", []string{"run", "--help"}, 0, ""},
		{"ai-ws", []string{"some-name"}, 2, `remit: unknown command "some-name"`},
		{"ai-ws", []string{"agent-exec"}, 2, `remit: unknown command "agent-exec"`},
		{"ai-ws", []string{"validate", "pass", "td-1"}, 2, "remit: usage: ai-ws validate"},
		{"ai-ws", []string{"--help"}, 0, "remit: ai-ws is deprecated; use: remit help\n"},
		{"ai-ws", []string{"task"}, 2, "remit: ai-ws is deprecated; use: remit run\nremit: wrong number of arguments"},
	}
	for _, c := range cases {
		t.Run(c.name+" "+strings.Join(c.args, " "), func(t *testing.T) {
			r, dir := invoke(t, c.name, c.args...)
			if r.code != c.code || !strings.HasPrefix(r.stderr, c.stderr) {
				t.Fatalf("exit %d, stderr %q; want %d, stderr starting %q", r.code, r.stderr, c.code, c.stderr)
			}
			if c.code == 2 {
				// A usage error does nothing, not even log the run.
				if _, err := os.Stat(dir + "/state"); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("usage error left state behind: %v", err)
				}
			}
		})
	}
}

func TestHelpListsCommandsByStage(t *testing.T) {
	r, _ := invoke(t, "remit", "help")
	last := -1
	for _, want := range []string{"RUN WORK", "remit run WORK", "REVIEW", "LAND AND RECOVER", "remit land WORK",
		"OPERATE", "remit status", "REACH A SESSION", "remit session tell", "IN A SESSION", "remit task verdict",
		"remit help config", "remit help labels"} {
		i := strings.Index(r.stdout, want)
		if i < last {
			t.Fatalf("%q missing or out of order in:\n%s", want, r.stdout)
		}
		last = i
	}
	if strings.Contains(r.stdout, "internal") {
		t.Fatalf("main help lists the internal group:\n%s", r.stdout)
	}
	for _, topic := range []string{"config", "labels"} {
		if r, _ := invoke(t, "remit", "help", topic); r.code != 0 || r.stdout == "" {
			t.Fatalf("help %s: exit %d, stdout %q", topic, r.code, r.stdout)
		}
	}
}

func TestParse(t *testing.T) {
	spec := flags{"--on": true, "--no-focus": false, "-m": true}
	cases := []struct {
		args  []string
		pos   []string
		flags map[string][]string
		err   string
	}{
		{args: []string{"--no-focus", "td-1"}, pos: []string{"td-1"}, flags: map[string][]string{"--no-focus": {""}}},
		{args: []string{"td-1", "--on", "b", "--no-focus"}, pos: []string{"td-1"}, flags: map[string][]string{"--on": {"b"}, "--no-focus": {""}}},
		{args: []string{"--on=b", "td-1"}, pos: []string{"td-1"}, flags: map[string][]string{"--on": {"b"}}},
		{args: []string{"-m", "--no-focus is text"}, flags: map[string][]string{"-m": {"--no-focus is text"}}},
		{args: []string{"-m", "-"}, flags: map[string][]string{"-m": {"-"}}},
		{args: []string{"a", "--", "--on", "b"}, pos: []string{"a", "--on", "b"}, flags: map[string][]string{}},
		{args: []string{"--help"}, flags: map[string][]string{"--help": {""}}},
		{args: []string{"--force"}, err: "unknown flag --force"},
		{args: []string{"--no-focus=yes"}, err: "--no-focus takes no value"},
		{args: []string{"td-1", "-m"}, err: "-m needs a value"},
	}
	for _, c := range cases {
		p, err := parse(c.args, spec)
		if c.err != "" {
			var u usageError
			if !errors.As(err, &u) || err.Error() != c.err {
				t.Errorf("parse(%q) = %v, want usage error %q", c.args, err, c.err)
			}
			continue
		}
		if err != nil || !reflect.DeepEqual(p.pos, c.pos) || !reflect.DeepEqual(p.flags, c.flags) {
			t.Errorf("parse(%q) = %q %q %v, want %q %q", c.args, p.pos, p.flags, err, c.pos, c.flags)
		}
	}
}

func TestMessage(t *testing.T) {
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	stdin := os.Stdin
	os.Stdin = r
	defer func() { os.Stdin = stdin }()
	_, _ = w.WriteString("from\nstdin\n")
	w.Close()
	p, _ := parse([]string{"-m", "-"}, flags{"-m": true})
	if got, err := p.message(); err != nil || got != "from\nstdin" {
		t.Fatalf("message() = %q, %v", got, err)
	}
	p, _ = parse([]string{"-m", " "}, flags{"-m": true})
	if _, err := p.message(); err == nil {
		t.Fatal("an empty -m was accepted")
	}
}

func TestTranslate(t *testing.T) {
	cases := []struct {
		old  []string
		new  []string
		task string
	}{
		{[]string{"task", "--no-focus", "td-1"}, []string{"run", "--no-focus", "td-1"}, ""},
		{[]string{"land", "b1"}, []string{"land", "b1"}, ""},
		{[]string{"done", "b1"}, []string{"done", "b1"}, ""},
		{[]string{"pickup", "on"}, []string{"pickup", "on"}, ""},
		{[]string{"prune"}, []string{"prune"}, ""},
		{[]string{"status"}, []string{"status"}, ""},
		{[]string{"doctor", "--json"}, []string{"doctor", "--json"}, ""},
		{[]string{"log", "-f"}, []string{"log", "-f"}, ""},
		{[]string{"watchd"}, []string{"watchd"}, ""},
		{[]string{"tell", "b1", "hi there"}, []string{"session", "tell", "b1", "-m", "hi there"}, ""},
		{[]string{"reply", "7", "done"}, []string{"task", "reply", "-m", "done", "--pr", "7"}, ""},
		{[]string{"validate", "pass", "td-1", "ok"}, []string{"task", "verdict", "pass", "-m", "ok"}, "td-1"},
		{[]string{"validate", "fail", "td-1", "no"}, []string{"task", "verdict", "fail", "-m", "no"}, "td-1"},
		{[]string{"validate", "gap", "td-e", "gaps"}, []string{"task", "verdict", "gap", "-m", "gaps"}, "td-e"},
		{[]string{"validate", "steered", "td-e"}, []string{"task", "verdict", "steered"}, "td-e"},
		{[]string{"session-exec", "--record", "td-1", "build", "--", "opencode"}, []string{"internal", "session-exec", "--record", "td-1", "build", "--", "opencode"}, ""},
	}
	for _, c := range cases {
		got, task, err := translate(c.old)
		if err != nil || !reflect.DeepEqual(got, c.new) || task != c.task {
			t.Errorf("translate(%q) = %q %q %v, want %q %q", c.old, got, task, err, c.new, c.task)
		}
		if _, _, err := lookup(got); err != nil {
			t.Errorf("lookup(%q): %v", got, err)
		}
	}
	for _, old := range [][]string{nil, {"bogus"}, {"tell", "b1"}, {"reply", "7"}, {"validate", "steered"}} {
		if _, _, err := translate(old); !errors.As(err, new(usageError)) {
			t.Errorf("translate(%q) = %v, want a usage error", old, err)
		}
	}
}

// fakeTD answers td show and td list --labels from tasks, keyed by ID.
func fakeTD(tasks map[string]string) run.Runner {
	return run.Func(func(c run.Cmd) (string, error) {
		switch {
		case c.Name == "td" && c.Args[0] == "show":
			if t, ok := tasks[c.Args[1]]; ok {
				return t, nil
			}
			return `{"error":{"message":"issue not found"}}`, errors.New("exit 1")
		case c.Name == "td" && c.Args[0] == "list":
			label := c.Args[len(c.Args)-2]
			var out []json.RawMessage
			for _, t := range tasks {
				if strings.Contains(t, `"`+label+`"`) {
					out = append(out, json.RawMessage(t))
				}
			}
			b, _ := json.Marshal(out)
			return string(b), nil
		}
		return "", errors.New("unexpected " + c.String())
	})
}

func TestWork(t *testing.T) {
	c := &cli{repo: &ws.Repo{Root: "/repo"}, r: fakeTD(map[string]string{
		"td-1": `{"id":"td-1","status":"in_progress","labels":["bookmark:b1"]}`,
		"td-2": `{"id":"td-2","status":"open","labels":[]}`,
		"td-3": `{"id":"td-3","status":"in_review","labels":["bookmark:b3"]}`,
		"td-4": `{"id":"td-4","status":"open","labels":["bookmark:b3"]}`,
		"td-5": `{"id":"td-5","status":"open","labels":["bookmark:b5"]}`,
		"td-6": `{"id":"td-6","status":"blocked","labels":["bookmark:b5"]}`,
		// A task ID that is also a bookmark name reads as the task.
		"b9": `{"id":"b9","status":"open","labels":["bookmark:other"]}`,
	})}
	bookmarks := []struct{ work, want, err string }{
		{"td-1", "b1", ""},
		{"b1", "b1", ""},
		{"b9", "other", ""},
		{"td-2", "", "td-2 has no bookmark"},
	}
	for _, b := range bookmarks {
		got, err := c.bookmark(b.work)
		if got != b.want || (err == nil) != (b.err == "") || err != nil && !strings.HasPrefix(err.Error(), b.err) {
			t.Errorf("bookmark(%s) = %q, %v; want %q, %q", b.work, got, err, b.want, b.err)
		}
	}
	tasks := []struct{ work, want, err string }{
		{"td-2", "td-2", ""},
		{"b1", "td-1", ""},
		{"b3", "td-4", ""},
		{"b5", "", "bookmark b5 has 2 open tasks"},
		{"nothing", "", "nothing is not a task, nor a bookmark with an open task"},
	}
	for _, tc := range tasks {
		got, err := c.taskOf(tc.work)
		if got != tc.want || (err == nil) != (tc.err == "") || err != nil && !strings.HasPrefix(err.Error(), tc.err) {
			t.Errorf("taskOf(%s) = %q, %v; want %q, %q", tc.work, got, err, tc.want, tc.err)
		}
	}
}
