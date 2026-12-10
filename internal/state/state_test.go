package state_test

import (
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Buttars/kybern/internal/state"
)

func corrupt(t *testing.T, s state.Store, parts ...string) string {
	t.Helper()
	p := filepath.Join(append([]string{s.Root}, parts...)...)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(`{"name": `), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func TestListingsSkipCorruptRecords(t *testing.T) {
	s := state.Store{Root: t.TempDir()}
	repo := "/src/proj"

	must(t, s.SavePR(state.PR{Repo: repo, Name: "a", Number: 1}))
	must(t, s.SavePR(state.PR{Repo: "/src/other", Name: "c", Number: 3}))
	must(t, s.SaveWaiting(repo, state.Waiting{Name: "a", Parents: []string{"p"}}))
	must(t, s.SaveRepo(repo))
	must(t, s.Enqueue(state.Message{Repo: repo, Name: "a", Text: "hi"}))
	must(t, s.QueueLand(repo, "a"))
	must(t, s.SaveValidation(state.Validation{Repo: repo, Task: "td-1"}))

	want := []string{
		corrupt(t, s, "prs", "proj", "b.json"),
		corrupt(t, s, "waiting", "proj", "b.json"),
		corrupt(t, s, "repos", "bad.json"),
		corrupt(t, s, "queue", "0-proj-b.json"),
		corrupt(t, s, "lands", "proj", "b.json"),
		corrupt(t, s, "validations", "proj", "td-2.json"),
	}
	slices.Sort(want)

	prs, err := s.PRs()
	must(t, err)
	if len(prs) != 2 {
		t.Errorf("PRs = %+v, want the two good ones", prs)
	}
	waiting, err := s.WaitingOn(repo, "p")
	must(t, err)
	if len(waiting) != 1 || waiting[0].Name != "a" {
		t.Errorf("WaitingOn = %+v", waiting)
	}
	repos, err := s.Repos()
	must(t, err)
	if !slices.Equal(repos, []string{repo}) {
		t.Errorf("Repos = %v", repos)
	}
	msgs, err := s.Pending()
	must(t, err)
	if len(msgs) != 1 || msgs[0].Text != "hi" {
		t.Errorf("Pending = %+v", msgs)
	}
	lands, err := s.QueuedLands()
	must(t, err)
	if len(lands) != 1 || lands[0].Name != "a" {
		t.Errorf("QueuedLands = %+v", lands)
	}
	vals, err := s.Validations(repo)
	must(t, err)
	if len(vals) != 1 || vals[0].Task != "td-1" {
		t.Errorf("Validations = %+v", vals)
	}

	got, err := s.Corrupt()
	must(t, err)
	if !slices.Equal(got, want) {
		t.Errorf("Corrupt = %v, want %v", got, want)
	}
}

func TestCorruptEmptyStore(t *testing.T) {
	got, err := state.Store{Root: t.TempDir()}.Corrupt()
	must(t, err)
	if len(got) != 0 {
		t.Fatalf("Corrupt = %v", got)
	}
}
