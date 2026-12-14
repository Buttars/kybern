// Package state keeps ai-ws's records under $XDG_STATE_HOME/ai-ws: locks, the
// PRs being followed, bookmarks waiting on a parent, queued agent messages, and
// the repos ai-ws has made workspaces in.
package state

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"github.com/Buttars/kybern/internal/logx"
)

type Store struct {
	Root string
	// Changed, when set, runs after each record is written or removed. Tests
	// stop a handler there to check that a rerun finishes its work.
	Changed func(path string)
}

// Default is the store under $XDG_STATE_HOME (or ~/.local/state).
func Default() Store {
	base := os.Getenv("XDG_STATE_HOME")
	if base == "" {
		home, _ := os.UserHomeDir()
		base = filepath.Join(home, ".local", "state")
	}
	return Store{Root: filepath.Join(base, "ai-ws")}
}

func (s Store) path(parts ...string) string {
	return filepath.Join(append([]string{s.Root}, parts...)...)
}

// Lock takes an exclusive lock on key, waiting for any holder. The lock is
// released by the returned function or when the process exits.
func (s Store) Lock(key string) (func(), error) {
	unlock, _, err := s.lock(key, true)
	return unlock, err
}

// TryLock takes the lock only when nobody holds it.
func (s Store) TryLock(key string) (unlock func(), ok bool, err error) {
	return s.lock(key, false)
}

func (s Store) lock(key string, wait bool) (func(), bool, error) {
	p := s.path("locks", key+".lock")
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return nil, false, err
	}
	f, err := os.OpenFile(p, os.O_CREATE|os.O_RDWR, 0o644)
	if err != nil {
		return nil, false, err
	}
	how := syscall.LOCK_EX
	if !wait {
		how |= syscall.LOCK_NB
	}
	if err := syscall.Flock(int(f.Fd()), how); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, false, nil
		}
		return nil, false, err
	}
	return func() { f.Close() }, true, nil
}

func (s Store) write(p string, v any) error {
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return err
	}
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	tmp := p + ".tmp"
	if err := os.WriteFile(tmp, data, 0o644); err != nil {
		return err
	}
	if err := os.Rename(tmp, p); err != nil {
		return err
	}
	s.changed(p)
	return nil
}

func (s Store) remove(p string) error {
	if err := os.Remove(p); err != nil {
		return ignoreMissing(err)
	}
	s.changed(p)
	return nil
}

func (s Store) changed(p string) {
	if s.Changed != nil {
		s.Changed(p)
	}
}

// read decodes p into v and reports whether it existed.
func (s Store) read(p string, v any) (bool, error) {
	data, err := os.ReadFile(p)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if err := json.Unmarshal(data, v); err != nil {
		return false, fmt.Errorf("%s: %w: %w", p, errCorrupt, err)
	}
	return true, nil
}

var errCorrupt = errors.New("record does not parse")

func (s Store) list(dir string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var files []string
	for _, e := range entries {
		if !e.IsDir() && strings.HasSuffix(e.Name(), ".json") {
			files = append(files, filepath.Join(dir, e.Name()))
		}
	}
	sort.Strings(files)
	return files, nil
}

type record[T any] struct {
	v    T
	path string
}

// records decodes every record in dirs. One that doesn't parse is skipped and
// its path returned in bad, so it stalls no other record; Corrupt reports it.
func records[T any](s Store, dirs ...string) (ok []record[T], bad []string, err error) {
	for _, dir := range dirs {
		files, err := s.list(dir)
		if err != nil {
			return nil, nil, err
		}
		for _, f := range files {
			var v T
			if _, err := s.read(f, &v); err != nil {
				if !errors.Is(err, errCorrupt) {
					return nil, nil, err
				}
				logx.Printf("skipped corrupt record %v", err)
				bad = append(bad, f)
				continue
			}
			ok = append(ok, record[T]{v, f})
		}
	}
	return ok, bad, nil
}

func values[T any](rs []record[T], _ []string, err error) ([]T, error) {
	if err != nil {
		return nil, err
	}
	var out []T
	for _, r := range rs {
		out = append(out, r.v)
	}
	return out, nil
}

// allRepos decodes the records of kind across every repo.
func allRepos[T any](s Store, kind string) ([]record[T], []string, error) {
	entries, err := os.ReadDir(s.path(kind))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil, nil
	}
	if err != nil {
		return nil, nil, err
	}
	var dirs []string
	for _, e := range entries {
		if e.IsDir() {
			dirs = append(dirs, s.path(kind, e.Name()))
		}
	}
	return records[T](s, dirs...)
}

func corrupt[T any](_ []record[T], bad []string, err error) ([]string, error) { return bad, err }

// Corrupt lists the paths of the records the listings skip because they don't
// parse.
func (s Store) Corrupt() ([]string, error) {
	var all []string
	for _, scan := range []func() ([]string, error){
		func() ([]string, error) { return corrupt(allRepos[PR](s, "prs")) },
		func() ([]string, error) { return corrupt(allRepos[Waiting](s, "waiting")) },
		func() ([]string, error) { return corrupt(records[Repo](s, s.path("repos"))) },
		func() ([]string, error) { return corrupt(records[Message](s, s.path("queue"))) },
		func() ([]string, error) { return corrupt(allRepos[LandRequest](s, "lands")) },
		func() ([]string, error) { return corrupt(allRepos[Validation](s, "validations")) },
	} {
		bad, err := scan()
		if err != nil {
			return nil, err
		}
		all = append(all, bad...)
	}
	sort.Strings(all)
	return all, nil
}

// PR is a pull request being followed until it merges.
type PR struct {
	Repo string `json:"repo"` // default workspace root
	Name string `json:"name"` // bookmark
	// Login is the GitHub account the PR is handled as.
	Login  string `json:"login"`
	Number int    `json:"number"`
	URL    string `json:"url"`
	Head   string `json:"head"`
	// SeenAt is the newest review activity already relayed to the agent.
	SeenAt string `json:"seen_at"`
	// FailingHead is the head whose failing checks were already relayed.
	FailingHead string `json:"failing_head"`
	// ConflictHead is the head whose merge conflict was already relayed.
	ConflictHead string `json:"conflict_head"`
}

func (s Store) prPath(repo, name string) string {
	return s.path("prs", filepath.Base(repo), name+".json")
}

func (s Store) SavePR(pr PR) error { return s.write(s.prPath(pr.Repo, pr.Name), pr) }

func (s Store) LoadPR(repo, name string) (*PR, error) {
	var pr PR
	ok, err := s.read(s.prPath(repo, name), &pr)
	if !ok || err != nil {
		return nil, err
	}
	return &pr, nil
}

func (s Store) DeletePR(repo, name string) error {
	return s.remove(s.prPath(repo, name))
}

// PRs lists every followed PR across repos.
func (s Store) PRs() ([]PR, error) { return values(allRepos[PR](s, "prs")) }

// Waiting is a bookmark whose landing waits for bookmarks below it.
type Waiting struct {
	Name    string   `json:"name"`
	Parents []string `json:"parents"`
	// Base is the commit the bookmark forked from a parent that was merged
	// without its own commits reaching trunk (a squash). Landing rebases only
	// the commits after it.
	Base string `json:"base,omitempty"`
}

func (s Store) waitingPath(repo, name string) string {
	return s.path("waiting", filepath.Base(repo), name+".json")
}

func (s Store) SaveWaiting(repo string, w Waiting) error {
	return s.write(s.waitingPath(repo, w.Name), w)
}

func (s Store) LoadWaiting(repo, name string) (*Waiting, error) {
	var w Waiting
	ok, err := s.read(s.waitingPath(repo, name), &w)
	if !ok || err != nil {
		return nil, err
	}
	return &w, nil
}

func (s Store) DeleteWaiting(repo, name string) error {
	return s.remove(s.waitingPath(repo, name))
}

func (s Store) WaitingOn(repo, parent string) ([]Waiting, error) {
	all, err := values(records[Waiting](s, s.path("waiting", filepath.Base(repo))))
	if err != nil {
		return nil, err
	}
	var out []Waiting
	for _, w := range all {
		for _, p := range w.Parents {
			if p == parent {
				out = append(out, w)
				break
			}
		}
	}
	return out, nil
}

// Landed records that a bookmark was pushed to trunk, so a repeated landing
// (one close hook per task) is a quiet no-op.
func (s Store) MarkLanded(repo, name string) error {
	return s.write(s.path("landed", filepath.Base(repo), name+".json"), time.Now().UTC())
}

func (s Store) Landed(repo, name string) bool {
	_, err := os.Stat(s.path("landed", filepath.Base(repo), name+".json"))
	return err == nil
}

func (s Store) returnedPath(repo, task string) string {
	return s.path("returned", filepath.Base(repo), task+".json")
}

// Returned records that a task's rejection was handed back to its agent, so it
// is handed back once.
type Returned struct {
	// Rejected is the timestamp of td's reject log.
	Rejected string    `json:"rejected"`
	At       time.Time `json:"at"`
}

func (s Store) MarkReturned(repo, task, rejected string) error {
	return s.write(s.returnedPath(repo, task), Returned{Rejected: rejected, At: time.Now().UTC()})
}

func (s Store) LoadReturned(repo, task string) (*Returned, error) {
	var r Returned
	ok, err := s.read(s.returnedPath(repo, task), &r)
	if !ok || err != nil {
		return nil, err
	}
	return &r, nil
}

// Session is the harness session a task's agent last started, so restarting
// the task can resume it.
type Session struct {
	// Harness is the harness's command name (claude, opencode).
	Harness string    `json:"harness"`
	ID      string    `json:"id"`
	At      time.Time `json:"at"`
}

func (s Store) sessionPath(repo, task string) string {
	return s.path("sessions", filepath.Base(repo), task+".json")
}

func (s Store) SaveSession(repo, task string, sess Session) error {
	if sess.At.IsZero() {
		sess.At = time.Now().UTC()
	}
	return s.write(s.sessionPath(repo, task), sess)
}

func (s Store) LoadSession(repo, task string) (*Session, error) {
	var sess Session
	ok, err := s.read(s.sessionPath(repo, task), &sess)
	if !ok || err != nil {
		return nil, err
	}
	return &sess, nil
}

func (s Store) returnNotePath(repo, task string) string {
	return s.path("return-notes", filepath.Base(repo), task+".json")
}

// SaveReturnNote keeps the review note of a rejected task whose agent was
// gone, for whoever restarts it: a message queued for a closed tab would go
// to the user instead.
func (s Store) SaveReturnNote(repo, task, note string) error {
	return s.write(s.returnNotePath(repo, task), note)
}

// ReturnNote is task's kept review note, "" when there is none.
func (s Store) ReturnNote(repo, task string) (string, error) {
	var note string
	_, err := s.read(s.returnNotePath(repo, task), &note)
	return note, err
}

func (s Store) DropReturnNote(repo, task string) error {
	return s.remove(s.returnNotePath(repo, task))
}

// Repo is a repo ai-ws has created a workspace in.
type Repo struct {
	Root string `json:"root"` // default workspace root
}

func (s Store) repoPath(root string) string {
	sum := sha256.Sum256([]byte(root))
	return s.path("repos", filepath.Base(root)+"-"+hex.EncodeToString(sum[:4])+".json")
}

func (s Store) SaveRepo(root string) error { return s.write(s.repoPath(root), Repo{Root: root}) }

func (s Store) DeleteRepo(root string) error { return s.remove(s.repoPath(root)) }

// Repos lists the roots of every registered repo.
func (s Store) Repos() ([]string, error) {
	repos, err := values(records[Repo](s, s.path("repos")))
	if err != nil {
		return nil, err
	}
	var roots []string
	for _, r := range repos {
		roots = append(roots, r.Root)
	}
	return roots, nil
}

// Message is a prompt queued for the agent in a workspace's tab.
type Message struct {
	Repo   string    `json:"repo"`
	Name   string    `json:"name"`
	Text   string    `json:"text"`
	Queued time.Time `json:"queued"`
	file   string
}

func (s Store) Enqueue(m Message) error {
	if m.Queued.IsZero() {
		m.Queued = time.Now().UTC()
	}
	name := fmt.Sprintf("%d-%s-%s.json", m.Queued.UnixNano(), filepath.Base(m.Repo), m.Name)
	return s.write(s.path("queue", name), m)
}

// Pending lists queued messages, oldest first.
func (s Store) Pending() ([]Message, error) {
	rs, _, err := records[Message](s, s.path("queue"))
	if err != nil {
		return nil, err
	}
	var out []Message
	for _, r := range rs {
		r.v.file = r.path
		out = append(out, r.v)
	}
	return out, nil
}

func (s Store) Done(m Message) error { return s.remove(m.file) }

func ignoreMissing(err error) error {
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

// Account caches which GitHub account a remote URL answers for, since finding
// out costs a network round trip.
type Account struct {
	Key   string `json:"key"`
	Login string `json:"login"`
}

func (s Store) accountPath(key string) string {
	sum := sha256.Sum256([]byte(key))
	return s.path("accounts", hex.EncodeToString(sum[:8])+".json")
}

func (s Store) CachedLogin(key string) string {
	var a Account
	if ok, err := s.read(s.accountPath(key), &a); !ok || err != nil || a.Key != key {
		return ""
	}
	return a.Login
}

func (s Store) CacheLogin(key, login string) error {
	return s.write(s.accountPath(key), Account{Key: key, Login: login})
}

// Held reports whether another process holds lock key right now, as watchd
// holds "watchd" for as long as it runs.
func (s Store) Held(key string) bool {
	unlock, ok, err := s.TryLock(key)
	if err != nil {
		return false
	}
	if ok {
		unlock()
	}
	return !ok
}

// LandRequest is a bookmark queued for watchd to land.
type LandRequest struct {
	Repo string `json:"repo"` // default workspace root
	Name string `json:"name"`
}

func (s Store) landPath(repo, name string) string {
	return s.path("lands", filepath.Base(repo), name+".json")
}

func (s Store) QueueLand(repo, name string) error {
	return s.write(s.landPath(repo, name), LandRequest{Repo: repo, Name: name})
}

func (s Store) DoneLand(r LandRequest) error {
	return s.remove(s.landPath(r.Repo, r.Name))
}

// QueuedLands lists every queued landing across repos.
func (s Store) QueuedLands() ([]LandRequest, error) {
	return values(allRepos[LandRequest](s, "lands"))
}

// Validation is a validate session on one review of a task. It stays once a
// verdict is in, so that review is not validated twice; a rejection starts a
// new review, which Rejected then no longer matches.
type Validation struct {
	Repo string `json:"repo"`
	Task string `json:"task"`
	// Name is the validate session's workspace and bookmark.
	Name string `json:"name"`
	// Rejected is the timestamp of the task's newest rejection before this
	// review, "" when it has none.
	Rejected string `json:"rejected"`
	// Epic marks the validation of an epic against its outcomes.
	Epic bool `json:"epic,omitempty"`
	// Key is the state of an epic's tasks this validation was started on,
	// so the same state is not validated twice.
	Key string `json:"key,omitempty"`
	// Verdict is "pass" or "fail" once given; an epic's is "pass", "gap"
	// while the user steers its gaps, then "steered".
	Verdict string    `json:"verdict,omitempty"`
	Since   time.Time `json:"since"`
	// Cleared is set once the session's workspace and bookmark are gone.
	Cleared bool `json:"cleared,omitempty"`
}

func (s Store) validationPath(repo, task string) string {
	return s.path("validations", filepath.Base(repo), task+".json")
}

func (s Store) SaveValidation(v Validation) error {
	return s.write(s.validationPath(v.Repo, v.Task), v)
}

func (s Store) LoadValidation(repo, task string) (*Validation, error) {
	var v Validation
	ok, err := s.read(s.validationPath(repo, task), &v)
	if !ok || err != nil {
		return nil, err
	}
	return &v, nil
}

func (s Store) DeleteValidation(repo, task string) error {
	return s.remove(s.validationPath(repo, task))
}

// Validations lists repo's validations.
func (s Store) Validations(repo string) ([]Validation, error) {
	return values(records[Validation](s, s.path("validations", filepath.Base(repo))))
}

// Launch is an agent launch on a td task, saved before its first side effect
// and removed after its last, so a launch stopped part way is finished rather
// than started again under a new name.
type Launch struct {
	Repo string `json:"repo"`
	Task string `json:"task"`
	// Name is the task's bookmark and workspace.
	Name string `json:"name"`
	// On is the bookmark it builds on, "" for trunk, and Base the revset the
	// workspace is added on.
	On   string `json:"on,omitempty"`
	Base string `json:"base"`
	// Agent is the command its tab runs, and Session the harness session it
	// starts, recorded for the task.
	Agent   string  `json:"agent"`
	Session Session `json:"session"`
	Prompt  string  `json:"prompt"`
	// HerdrWorkspace is the herdr workspace ID the tab opens in.
	HerdrWorkspace string `json:"herdr_workspace,omitempty"`
	// Adopt marks a launch of an unmanaged task, and AdoptFrom the td session
	// that had started it. The task is unstarted only while that session
	// still holds it, so a resumed launch never unstarts the new session.
	Adopt     bool      `json:"adopt,omitempty"`
	AdoptFrom string    `json:"adopt_from,omitempty"`
	At        time.Time `json:"at"`
}

func (s Store) launchPath(repo, task string) string {
	return s.path("launches", filepath.Base(repo), task+".json")
}

func (s Store) SaveLaunch(l Launch) error { return s.write(s.launchPath(l.Repo, l.Task), l) }

func (s Store) LoadLaunch(repo, task string) (*Launch, error) {
	var l Launch
	ok, err := s.read(s.launchPath(repo, task), &l)
	if !ok || err != nil {
		return nil, err
	}
	return &l, nil
}

func (s Store) DeleteLaunch(repo, task string) error { return s.remove(s.launchPath(repo, task)) }

// Launches lists repo's unfinished launches.
func (s Store) Launches(repo string) ([]Launch, error) {
	return values(records[Launch](s, s.path("launches", filepath.Base(repo))))
}
