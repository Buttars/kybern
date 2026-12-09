// Package land moves a workspace bookmark onto trunk: rebase, then a PR (the
// default) or a direct push when the repo sets `ai-ws.land = push`.
package land

import (
	"errors"
	"fmt"
	"os"
	"strings"

	"ai-ws/internal/config"
	"ai-ws/internal/gh"
	"ai-ws/internal/identity"
	"ai-ws/internal/jj"
	"ai-ws/internal/run"
	"ai-ws/internal/state"
	"ai-ws/internal/ws"
)

// Marker ends every PR reply an agent posts, so the watcher can tell the
// agent's own comments from a reviewer's.
const Marker = "<!-- ai-ws -->"

// ErrNotLanded means landing stopped for a reason already reported.
var ErrNotLanded = errors.New("not landed")

type Lander struct {
	Repo  *ws.Repo
	GH    gh.GH // runs in Repo.Root as Login
	Login string
	// Agent, when set, is the separate account agents act as: PRs are opened
	// as it, so the user can approve them.
	Agent      *gh.GH
	AgentLogin string
}

// New builds a Lander acting as login, or as the repo's own GitHub account
// when login is empty.
func New(r run.Runner, repo *ws.Repo, login string, cfg config.Config) (*Lander, error) {
	x := identity.Resolver{R: r, Store: repo.Store}
	if login == "" {
		var err error
		if login, err = x.Login(repo.JJ); err != nil {
			return nil, err
		}
	}
	token, err := x.Token(login)
	if err != nil {
		return nil, err
	}
	l := &Lander{Repo: repo, GH: gh.GH{R: r, Dir: repo.Root, Token: token}, Login: login}
	agentToken, file, err := cfg.AgentToken(login)
	if err != nil {
		return nil, err
	}
	if agentToken != "" {
		agentLogin, err := x.AgentLogin(file, agentToken)
		if err != nil {
			return nil, err
		}
		// A token of your own account (a narrower PAT for agents) is not a
		// separate account: ignoring its comments would ignore yours.
		if agentLogin != login {
			l.AgentLogin = agentLogin
			l.Agent = &gh.GH{R: r, Dir: repo.Root, Token: agentToken}
		}
	}
	return l, nil
}

func (l *Lander) notify(name, body string) { l.Repo.Notify(name, body, "done") }
func (l *Lander) ask(name, body string)    { l.Repo.Notify(name, body, "request") }

func (l *Lander) tell(name, text string) {
	if err := l.Repo.Tell(name, text); err != nil {
		l.ask(name, "couldn't queue a message for the agent: "+err.Error())
	}
}

// Land lands bookmark NAME. It is safe to call repeatedly: with the PR already
// open for the same head, or the bookmark already pushed, it does nothing.
func (l *Lander) Land(name string) error {
	r := l.Repo
	unlock, err := r.Store.Lock("land-" + r.Name + "-" + name)
	if err != nil {
		return err
	}
	defer unlock()

	if err := r.JJ.Fetch(); err != nil {
		fmt.Printf("ai-ws: fetch failed, using local bookmarks: %v\n", err)
	}
	b := jj.Bookmark(name)
	exists, _ := r.JJ.Has(b)
	if !exists {
		if r.Store.Landed(r.Root, name) {
			return nil
		}
		l.ask(name, "not landed: no bookmark "+name+" in "+r.Name+"; create it on the work to land, then run 'ai-ws land "+name+"'")
		return ErrNotLanded
	}

	clean, err := r.Clean(name)
	if err != nil && r.Freshen(name) == nil {
		clean, err = r.Clean(name)
	}
	if err != nil {
		l.ask(name, "not landed: "+err.Error()+"; check its files, run 'jj workspace update-stale' there, then 'ai-ws land "+name+"'")
		return ErrNotLanded
	}
	if !clean {
		l.ask(name, "not landed: its workspace has uncommitted changes")
		l.tell(name, fmt.Sprintf("Landing %s was refused: this workspace has uncommitted changes. Commit them into %s (or discard them), move the bookmark with `jj bookmark set %s -r @-`, then run `ai-ws land %s`.", name, name, name, name))
		return ErrNotLanded
	}
	if err := r.Advance(name); errors.Is(err, ws.ErrOffLine) {
		l.ask(name, "not landed: its workspace has commits that are not on "+name)
		l.tell(name, fmt.Sprintf("Landing %s was refused: this workspace has commits that don't descend from %s, so landing would leave them out. Rebase them onto %s (`jj rebase -s <first commit> -d %s`), then run `ai-ws land %s`.", name, name, name, name, name))
		return ErrNotLanded
	} else if err != nil {
		return err
	}

	parents, err := r.JJ.BookmarkNames("heads(::" + b + "- & bookmarks() ~ ::trunk())")
	if err != nil {
		return err
	}
	waiting, err := r.Store.LoadWaiting(r.Root, name)
	if err != nil {
		return err
	}
	if len(parents) > 0 {
		w := state.Waiting{Name: name, Parents: parents}
		if waiting != nil {
			w.Base = waiting.Base
		}
		if err := r.Store.SaveWaiting(r.Root, w); err != nil {
			return err
		}
		l.notify(name, "waiting for "+strings.Join(parents, ", ")+" to reach trunk")
		return nil
	}

	trunk, remote, err := r.JJ.Trunk()
	if err != nil {
		l.ask(name, "not landed: "+err.Error()+"; fix it, then run 'ai-ws land "+name+"'")
		return ErrNotLanded
	}
	push := r.JJ.Config("ai-ws.land") == "push"
	if !push {
		if done, err := l.alreadyInReview(name); err != nil || done {
			return err
		}
	}

	// From inside the workspace, so its working copy follows the rebase
	// instead of going stale.
	in := r.JJ
	if info, err := os.Stat(r.Dir(name)); err == nil && info.IsDir() {
		in = r.JJ.In(r.Dir(name))
	}
	src := []string{"-b", b}
	if waiting != nil && waiting.Base != "" {
		src = []string{"-s", "roots(" + waiting.Base + ".." + b + ")"}
	}
	rebaseOp, err := in.Mutate("rebase", append(append([]string{"rebase"}, src...), "-d", "trunk()", "--skip-emptied")...)
	if err != nil {
		l.ask(name, "not landed: rebase failed: "+err.Error()+"; run 'ai-ws land "+name+"' to retry")
		return ErrNotLanded
	}
	if conflicted, err := r.JJ.Has("trunk().." + b + " & conflicts()"); err != nil || conflicted {
		if rerr := in.OpRevert(rebaseOp); rerr != nil {
			l.ask(name, "rebase conflicted and undoing it failed: "+rerr.Error())
			return ErrNotLanded
		}
		l.ask(name, "not landed: conflicts with "+trunk+"; rebase undone")
		l.tell(name, fmt.Sprintf("Landing %s was refused: rebasing it onto %s conflicts. Rebase it yourself (`jj rebase -b %s -d 'trunk()'`), resolve the conflicts, make sure %s points at the resolved commit, then run `ai-ws land %s`.", name, trunk, name, name, name))
		return ErrNotLanded
	}
	if err := r.Store.DeleteWaiting(r.Root, name); err != nil {
		return err
	}

	if push {
		return l.pushToTrunk(name, trunk, remote, in, rebaseOp)
	}
	return l.openPR(name, trunk, remote)
}

func (l *Lander) pushToTrunk(name, trunk, remote string, in jj.JJ, rebaseOp string) error {
	r := l.Repo
	setOp, err := r.JJ.Mutate("point bookmark", "bookmark", "set", trunk, "-r", jj.Bookmark(name))
	if err != nil {
		_ = in.OpRevert(rebaseOp)
		l.ask(name, "not landed: moving "+trunk+" failed; rebase undone; run 'ai-ws land "+name+"' to retry")
		return ErrNotLanded
	}
	if err := r.JJ.Push(remote, trunk); err != nil {
		_ = r.JJ.OpRevert(setOp)
		_ = in.OpRevert(rebaseOp)
		l.ask(name, "not landed: pushing "+trunk+" failed; rebase undone; run 'ai-ws land "+name+"' to retry")
		return ErrNotLanded
	}
	if err := r.Store.MarkLanded(r.Root, name); err != nil {
		return err
	}
	if err := r.JJ.BookmarkDelete(name); err != nil {
		return err
	}
	l.notify(name, "pushed to "+trunk)
	l.LandWaiting(name)
	if err := r.Remove(name); err != nil {
		l.ask(name, "pushed, but kept its workspace: "+err.Error()+"; save or discard its changes, then run 'ai-ws done "+name+"'")
	}
	return nil
}

// alreadyInReview reports whether NAME already has an open PR at its current
// head that is being followed.
func (l *Lander) alreadyInReview(name string) (bool, error) {
	rec, err := l.Repo.Store.LoadPR(l.Repo.Root, name)
	if err != nil || rec == nil {
		return false, err
	}
	head, err := l.Repo.JJ.Revs(jj.Bookmark(name))
	if err != nil || len(head) == 0 {
		return false, err
	}
	return rec.Head == head[0], nil
}

func (l *Lander) openPR(name, trunk, remote string) error {
	r := l.Repo
	_ = r.JJ.BookmarkTrack(name, remote)
	if err := r.JJ.Push(remote, name); err != nil {
		l.ask(name, "not landed: pushing "+name+" failed; run 'ai-ws land "+name+"' to retry")
		return ErrNotLanded
	}
	head, err := r.JJ.Revs(jj.Bookmark(name))
	if err != nil || len(head) == 0 {
		return fmt.Errorf("resolving %s: %v", name, err)
	}
	pr, err := l.GH.PRForHead(name, head[0])
	if err == nil && (pr == nil || pr.State != "OPEN") {
		creator := l.GH
		if l.Agent != nil {
			creator = *l.Agent
		}
		pr, err = creator.Create(name, trunk)
	}
	if err != nil {
		l.ask(name, "pushed, but opening the PR failed: "+err.Error()+"; run 'ai-ws land "+name+"' to retry")
		return ErrNotLanded
	}
	rec, err := r.Store.LoadPR(r.Root, name)
	if err != nil {
		return err
	}
	first := rec == nil || rec.Number != pr.Number
	if first {
		rec = &state.PR{Repo: r.Root, Name: name, Number: pr.Number, URL: pr.URL}
	}
	rec.Head = head[0]
	rec.Login = l.Login
	rec.AgentLogin = l.AgentLogin
	if err := r.Store.SavePR(*rec); err != nil {
		return err
	}
	if first {
		l.notify(name, "up for review: "+pr.URL)
		l.tell(name, fmt.Sprintf("Bookmark %s is up for review as %s. Stay on it until it merges: when told about review comments or failing checks, read them (gh pr view %d --comments, gh pr checks %d), fix them in this workspace, push with `jj git push -b %s`, and reply on the PR. End every PR comment you post with %s. Never merge it yourself.", name, pr.URL, pr.Number, pr.Number, name, Marker))
	}
	return nil
}

// Merged cleans up after NAME's PR merged: bookmarks stacked on it get the
// commit they forked from recorded (a squash merge leaves NAME's own commits
// outside trunk), NAME's bookmark goes, the waiting bookmarks land, and the
// workspace is removed if it is clean.
func (l *Lander) Merged(name string) error {
	r := l.Repo
	if err := r.JJ.Fetch(); err != nil {
		fmt.Printf("ai-ws: fetch failed: %v\n", err)
	}
	b := jj.Bookmark(name)
	children, err := r.Store.WaitingOn(r.Root, name)
	if err != nil {
		return err
	}
	if exists, _ := r.JJ.Has(b); exists {
		for _, w := range children {
			base, err := r.JJ.Revs("heads(::" + jj.Bookmark(w.Name) + " & ::" + b + ")")
			if err != nil || len(base) == 0 {
				continue
			}
			w.Base = base[0]
			if err := r.Store.SaveWaiting(r.Root, w); err != nil {
				return err
			}
		}
		if outside, _ := r.JJ.Has(b + " ~ ::trunk()"); outside {
			if err := r.JJ.BookmarkDelete(name); err != nil {
				return err
			}
		}
	}
	if err := r.Store.DeletePR(r.Root, name); err != nil {
		return err
	}
	l.LandWaiting(name)
	if err := r.Remove(name); err != nil {
		l.ask(name, "merged, but kept its workspace: "+err.Error()+"; save or discard its changes, then run 'ai-ws done "+name+"'")
	}
	return nil
}

// LandWaiting lands the bookmarks that were waiting for parent.
func (l *Lander) LandWaiting(parent string) {
	children, err := l.Repo.Store.WaitingOn(l.Repo.Root, parent)
	if err != nil {
		l.ask(parent, "couldn't read the bookmarks waiting on it: "+err.Error())
		return
	}
	for _, w := range children {
		if err := l.Land(w.Name); err != nil && !errors.Is(err, ErrNotLanded) {
			l.ask(w.Name, "landing after "+parent+" failed: "+err.Error())
		}
	}
}
