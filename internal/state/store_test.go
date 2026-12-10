package state

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func store(t *testing.T) Store { return Store{Root: t.TempDir()} }

func TestPRReadWriteList(t *testing.T) {
	s := store(t)
	if prs, err := s.PRs(); err != nil || prs != nil {
		t.Fatalf("PRs of an empty store = %v, %v", prs, err)
	}
	if pr, err := s.LoadPR("/src/a", "x"); err != nil || pr != nil {
		t.Fatalf("LoadPR missing = %v, %v", pr, err)
	}
	want := PR{Repo: "/src/a", Name: "x", Login: "me", Number: 3, Head: "abc"}
	for _, pr := range []PR{want, {Repo: "/src/b", Name: "y", Number: 4}} {
		if err := s.SavePR(pr); err != nil {
			t.Fatal(err)
		}
	}
	if got, err := s.LoadPR("/src/a", "x"); err != nil || *got != want {
		t.Fatalf("LoadPR = %+v, %v", got, err)
	}
	prs, err := s.PRs()
	if err != nil || len(prs) != 2 || prs[0].Number != 3 || prs[1].Number != 4 {
		t.Fatalf("PRs = %+v, %v", prs, err)
	}
	if err := s.DeletePR("/src/a", "x"); err != nil {
		t.Fatal(err)
	}
	if err := s.DeletePR("/src/a", "x"); err != nil {
		t.Fatalf("deleting a missing PR: %v", err)
	}
	if prs, _ := s.PRs(); len(prs) != 1 || prs[0].Name != "y" {
		t.Fatalf("PRs after delete = %+v", prs)
	}
}

func TestWriteLeavesNoTempFile(t *testing.T) {
	s := store(t)
	if err := s.SavePR(PR{Repo: "/src/a", Name: "x"}); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(filepath.Join(s.Root, "prs", "a"))
	if len(entries) != 1 || entries[0].Name() != "x.json" {
		t.Fatalf("files = %v", entries)
	}
}

func TestLoadingACorruptRecordNamesItsPath(t *testing.T) {
	s := store(t)
	bad := filepath.Join(s.Root, "prs", "a", "bad.json")
	if err := os.MkdirAll(filepath.Dir(bad), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(bad, []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := s.LoadPR("/src/a", "bad"); err == nil || !strings.Contains(err.Error(), bad) {
		t.Fatalf("LoadPR err = %v", err)
	}
}

func TestListIgnoresNonRecords(t *testing.T) {
	s := store(t)
	if err := s.SaveRepo("/src/a"); err != nil {
		t.Fatal(err)
	}
	dir := filepath.Join(s.Root, "repos")
	_ = os.WriteFile(filepath.Join(dir, "x.json.tmp"), []byte("{"), 0o644)
	_ = os.Mkdir(filepath.Join(dir, "sub.json"), 0o755)
	if roots, err := s.Repos(); err != nil || !slices.Equal(roots, []string{"/src/a"}) {
		t.Fatalf("Repos = %v, %v", roots, err)
	}
}

func TestWaiting(t *testing.T) {
	s := store(t)
	for _, w := range []Waiting{
		{Name: "c1", Parents: []string{"p"}},
		{Name: "c2", Parents: []string{"q", "p"}, Base: "abc"},
		{Name: "c3", Parents: []string{"q"}},
	} {
		if err := s.SaveWaiting("/src/a", w); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.WaitingOn("/src/a", "p")
	if err != nil || len(got) != 2 || got[0].Name != "c1" || got[1].Base != "abc" {
		t.Fatalf("WaitingOn = %+v, %v", got, err)
	}
	if got, _ := s.WaitingOn("/src/other", "p"); got != nil {
		t.Fatalf("another repo's waiting = %+v", got)
	}
	if err := s.DeleteWaiting("/src/a", "c1"); err != nil {
		t.Fatal(err)
	}
	if w, err := s.LoadWaiting("/src/a", "c1"); err != nil || w != nil {
		t.Fatalf("LoadWaiting deleted = %+v, %v", w, err)
	}
}

func TestLanded(t *testing.T) {
	s := store(t)
	if s.Landed("/src/a", "x") {
		t.Fatal("landed before marking")
	}
	if err := s.MarkLanded("/src/a", "x"); err != nil {
		t.Fatal(err)
	}
	if !s.Landed("/src/a", "x") || s.Landed("/src/b", "x") {
		t.Fatal("Landed is not per repo and name")
	}
}

func TestReturnedSessionAndNote(t *testing.T) {
	s := store(t)
	if err := s.MarkReturned("/src/a", "td-1", "2026-01-01T00:00:00Z"); err != nil {
		t.Fatal(err)
	}
	if r, err := s.LoadReturned("/src/a", "td-1"); err != nil || r.Rejected != "2026-01-01T00:00:00Z" || r.At.IsZero() {
		t.Fatalf("LoadReturned = %+v, %v", r, err)
	}

	if err := s.SaveSession("/src/a", "td-1", Session{Harness: "claude", ID: "s1"}); err != nil {
		t.Fatal(err)
	}
	if sess, err := s.LoadSession("/src/a", "td-1"); err != nil || sess.ID != "s1" || sess.At.IsZero() {
		t.Fatalf("LoadSession = %+v, %v", sess, err)
	}

	if note, err := s.ReturnNote("/src/a", "td-1"); err != nil || note != "" {
		t.Fatalf("missing note = %q, %v", note, err)
	}
	if err := s.SaveReturnNote("/src/a", "td-1", "fix it"); err != nil {
		t.Fatal(err)
	}
	if note, _ := s.ReturnNote("/src/a", "td-1"); note != "fix it" {
		t.Fatalf("note = %q", note)
	}
	if err := s.DropReturnNote("/src/a", "td-1"); err != nil {
		t.Fatal(err)
	}
	if note, _ := s.ReturnNote("/src/a", "td-1"); note != "" {
		t.Fatalf("dropped note = %q", note)
	}
}

func TestRepos(t *testing.T) {
	s := store(t)
	// Same base name, different roots: both are kept.
	for _, r := range []string{"/x/proj", "/y/proj"} {
		if err := s.SaveRepo(r); err != nil {
			t.Fatal(err)
		}
	}
	roots, err := s.Repos()
	slices.Sort(roots)
	if err != nil || !slices.Equal(roots, []string{"/x/proj", "/y/proj"}) {
		t.Fatalf("Repos = %v, %v", roots, err)
	}
	if err := s.DeleteRepo("/x/proj"); err != nil {
		t.Fatal(err)
	}
	if roots, _ := s.Repos(); !slices.Equal(roots, []string{"/y/proj"}) {
		t.Fatalf("Repos after delete = %v", roots)
	}
}

func TestQueueOldestFirst(t *testing.T) {
	s := store(t)
	now := time.Now().UTC()
	for _, m := range []Message{
		{Repo: "/src/a", Name: "x", Text: "second", Queued: now.Add(time.Second)},
		{Repo: "/src/a", Name: "x", Text: "first", Queued: now},
	} {
		if err := s.Enqueue(m); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.Pending()
	if err != nil || len(got) != 2 || got[0].Text != "first" || got[1].Text != "second" {
		t.Fatalf("Pending = %+v, %v", got, err)
	}
	if err := s.Done(got[0]); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.Pending(); len(got) != 1 || got[0].Text != "second" {
		t.Fatalf("Pending after Done = %+v", got)
	}
}

func TestAccountCache(t *testing.T) {
	s := store(t)
	if err := s.CacheLogin("git@github.com:o/r", "me"); err != nil {
		t.Fatal(err)
	}
	if got := s.CachedLogin("git@github.com:o/r"); got != "me" {
		t.Fatalf("CachedLogin = %q", got)
	}
	if got := s.CachedLogin("git@github.com:o/other"); got != "" {
		t.Fatalf("CachedLogin of an uncached key = %q", got)
	}
}

func TestLands(t *testing.T) {
	s := store(t)
	for _, r := range []LandRequest{{Repo: "/src/a", Name: "x"}, {Repo: "/src/b", Name: "y"}} {
		if err := s.QueueLand(r.Repo, r.Name); err != nil {
			t.Fatal(err)
		}
	}
	got, err := s.QueuedLands()
	if err != nil || len(got) != 2 || got[0] != (LandRequest{Repo: "/src/a", Name: "x"}) {
		t.Fatalf("QueuedLands = %+v, %v", got, err)
	}
	if err := s.DoneLand(got[0]); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.QueuedLands(); len(got) != 1 || got[0].Name != "y" {
		t.Fatalf("QueuedLands after done = %+v", got)
	}
}

func TestValidations(t *testing.T) {
	s := store(t)
	v := Validation{Repo: "/src/a", Task: "td-1", Name: "validate-td-1", Verdict: "pass", Since: time.Now().UTC().Truncate(time.Second)}
	if err := s.SaveValidation(v); err != nil {
		t.Fatal(err)
	}
	if err := s.SaveValidation(Validation{Repo: "/src/a", Task: "td-2", Epic: true}); err != nil {
		t.Fatal(err)
	}
	if got, err := s.LoadValidation("/src/a", "td-1"); err != nil || !got.Since.Equal(v.Since) || got.Verdict != "pass" {
		t.Fatalf("LoadValidation = %+v, %v", got, err)
	}
	if all, err := s.Validations("/src/a"); err != nil || len(all) != 2 || !all[1].Epic {
		t.Fatalf("Validations = %+v, %v", all, err)
	}
	if err := s.DeleteValidation("/src/a", "td-1"); err != nil {
		t.Fatal(err)
	}
	if got, _ := s.LoadValidation("/src/a", "td-1"); got != nil {
		t.Fatalf("deleted validation = %+v", got)
	}
}

func TestLocks(t *testing.T) {
	s := store(t)
	unlock, err := s.Lock("watchd")
	if err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.TryLock("watchd"); err != nil || ok {
		t.Fatalf("TryLock of a held lock = %v, %v", ok, err)
	}
	if !s.Held("watchd") || s.Held("other") {
		t.Fatal("Held does not report the holder")
	}
	unlock()
	if s.Held("watchd") {
		t.Fatal("still held after unlock")
	}
}
