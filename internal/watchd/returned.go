package watchd

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Buttars/kybern/internal/config"
	"github.com/Buttars/kybern/internal/run"
	"github.com/Buttars/kybern/internal/state"
	"github.com/Buttars/kybern/internal/td"
	"github.com/Buttars/kybern/internal/ws"
)

const (
	rejectedLog  = "Rejected"
	submittedLog = "Submitted for review"
)

func isRejection(msg string) bool {
	return msg == rejectedLog || strings.HasPrefix(msg, rejectedLog+": ")
}

// Rejection returns the log of a rejection the task has not moved on from: it
// is open, has a bookmark, and its newest log is td's reject entry. A task
// launched but not yet started is open with a bookmark too; the log tells the
// two apart.
func Rejection(t td.Task) (td.Log, bool) {
	if t.Status != "open" || t.Label("bookmark") == "" {
		return td.Log{}, false
	}
	last, ok := t.LastLog()
	if !ok || !isRejection(last.Message) {
		return td.Log{}, false
	}
	return last, true
}

// ReviewNote is what the agent is told about a rejection: the reason and the
// comments posted since the task was last submitted for review. `td review
// --reason` logs the reason instead of submittedLog, so the previous rejection
// also bounds the window, keeping earlier rounds' comments out.
func ReviewNote(t td.Task, rejected td.Log, comments []td.Comment) string {
	rejectedAt, _ := time.Parse(time.RFC3339Nano, rejected.Timestamp)
	var since time.Time
	for _, l := range t.Logs {
		at, err := time.Parse(time.RFC3339Nano, l.Timestamp)
		if err == nil && at.Before(rejectedAt) && at.After(since) && (l.Message == submittedLog || isRejection(l.Message)) {
			since = at
		}
	}
	var b strings.Builder
	b.WriteString(t.ID + " was rejected")
	if reason := strings.TrimPrefix(rejected.Message, rejectedLog+": "); reason != rejected.Message {
		b.WriteString(": " + reason)
	}
	b.WriteString(".")
	var notes []string
	for _, c := range comments {
		at, err := time.Parse(time.RFC3339Nano, c.CreatedAt)
		if err == nil && at.After(since) {
			notes = append(notes, "- "+c.Text)
		}
	}
	if len(notes) > 0 {
		b.WriteString(" Review comments:\n" + strings.Join(notes, "\n") + "\n")
	} else {
		b.WriteString(" ")
	}
	b.WriteString("Address this in this workspace, then hand off and run `td review " + t.ID + "` again.")
	return b.String()
}

// returning reports whether an open task is rejected and its agent may still
// be on the way: ReturnRejected has not handed it back yet, or did so within
// ws.AgentGrace. Until then a missing agent is not a dead one.
func (d *Daemon) returning(repo *ws.Repo, tasks td.TD, t td.Task) (bool, error) {
	full, err := tasks.Show(t.ID)
	if err != nil {
		return false, err
	}
	rejected, ok := Rejection(full)
	if !ok {
		return false, nil
	}
	rec, err := d.Store.LoadReturned(repo.Root, t.ID)
	if err != nil {
		return false, err
	}
	return rec == nil || rec.Rejected != rejected.Timestamp || time.Since(rec.At) < ws.AgentGrace, nil
}

// BookmarkRepo is the repo holding t's bookmark: repo itself, or the
// registered repo its repo: label names. It is nil when that one is unknown.
func BookmarkRepo(r run.Runner, store state.Store, repo *ws.Repo, t td.Task) (*ws.Repo, error) {
	name := t.Label("repo")
	if name == "" || name == repo.Name {
		return repo, nil
	}
	roots, err := store.Repos()
	if err != nil {
		return nil, err
	}
	for _, root := range roots {
		if filepath.Base(root) == name {
			return ws.Open(r, store, root)
		}
	}
	return nil, nil
}

// ReturnRejected hands each rejected task of root back to its agent once per
// rejection: a queued message when the agent's tab is live, otherwise, in a
// repo that has opted into pickup, a new agent on the task's existing
// bookmark, as slots allow. Without pickup the user is told to restart it.
func (d *Daemon) ReturnRejected(root string) error {
	repo, err := ws.Open(d.R, d.Store, root)
	if err != nil {
		return err
	}
	tasks := td.TD{R: d.R, Dir: repo.Root}
	open, err := tasks.Open()
	if err != nil {
		return err
	}
	r := returner{d: d, repo: repo, tasks: tasks}
	var failed []error
	var waiting []relaunch
	for _, t := range open {
		if t.Status != "open" || t.Label("bookmark") == "" {
			continue
		}
		w, err := r.task(t)
		if err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", t.ID, err))
		} else if w != nil {
			waiting = append(waiting, *w)
		}
	}
	if len(waiting) == 0 {
		return errors.Join(failed...)
	}
	if repo.JJ.Config("ai-ws.pickup") != "true" {
		for _, w := range waiting {
			bookmark := w.task.Label("bookmark")
			repo.Notify(bookmark, w.task.ID+" rejected, and its agent is gone; restart it with 'ai-ws task "+w.task.ID+"'", "request")
			if err := w.mark(); err != nil {
				failed = append(failed, fmt.Errorf("%s: %w", w.task.ID, err))
			}
		}
		return errors.Join(failed...)
	}
	// Tasks waiting for a relaunch have no agent, so they don't count against
	// the slots they compete for; counting them would let them hold each other
	// off forever.
	without := slices.DeleteFunc(slices.Clone(open), func(t td.Task) bool {
		return slices.ContainsFunc(waiting, func(w relaunch) bool { return w.task.ID == t.ID })
	})
	slots := maxAgents(repo) - Running(without)
	for _, w := range waiting {
		if slots <= 0 {
			break
		}
		started, err := r.relaunch(w)
		if err != nil {
			failed = append(failed, fmt.Errorf("%s: %w", w.task.ID, err))
		}
		if started {
			slots--
		}
	}
	return errors.Join(failed...)
}

type returner struct {
	d     *Daemon
	repo  *ws.Repo
	tasks td.TD
	cfg   *config.Config
}

// relaunch is a rejected task whose agent is gone, waiting for a slot.
type relaunch struct {
	task      td.Task
	tab, note string
	mark      func() error
}

// task returns one rejected task, or hands it back as waiting for a new agent.
// Its rejection counts as returned once the message is queued: delivery is
// watchd's loop's job, so a herdr hiccup there can't make it queue the
// message, or open the tab, a second time.
func (r *returner) task(t td.Task) (*relaunch, error) {
	full, err := r.tasks.Show(t.ID)
	if err != nil {
		return nil, err
	}
	rejected, ok := Rejection(full)
	if !ok {
		return nil, nil
	}
	if rec, err := r.d.Store.LoadReturned(r.repo.Root, t.ID); err != nil {
		return nil, err
	} else if rec != nil && rec.Rejected == rejected.Timestamp {
		return nil, nil
	}
	bookmark := t.Label("bookmark")
	mark := func() error { return r.d.Store.MarkReturned(r.repo.Root, t.ID, rejected.Timestamp) }
	target, err := BookmarkRepo(r.d.R, r.d.Store, r.repo, t)
	if err != nil {
		return nil, err
	}
	if target == nil {
		r.repo.Notify(bookmark, t.ID+" rejected, but repo "+t.Label("repo")+" is not one ai-ws knows; return it by hand", "request")
		return nil, mark()
	}
	comments, err := r.tasks.Comments(t.ID)
	if err != nil {
		return nil, err
	}
	note := ReviewNote(full, rejected, comments)
	tab, err := target.Herdr.TabID(target.TabLabel(bookmark))
	if err != nil {
		return nil, err
	}
	if tab != "" {
		agent, err := target.Herdr.AgentInTab(tab)
		if err != nil {
			return nil, err
		}
		if agent != nil {
			if err := r.d.Store.Enqueue(state.Message{Repo: target.Root, Name: bookmark, Text: note}); err != nil {
				return nil, err
			}
			target.Notify(bookmark, t.ID+" rejected; returned to its agent", "done")
			return nil, mark()
		}
	}
	if target != r.repo {
		// The new agent's td would read the other repo's database, where the
		// task is not.
		r.repo.Notify(bookmark, t.ID+" rejected, and its agent in repo "+target.Name+" is gone; return it by hand", "request")
		return nil, mark()
	}
	return &relaunch{task: t, tab: tab, note: note, mark: mark}, nil
}

// relaunch starts a new agent on a waiting task's bookmark and reports whether
// it took a slot.
func (r *returner) relaunch(w relaunch) (bool, error) {
	if r.cfg == nil {
		cfg, err := config.Load()
		if err != nil {
			return false, err
		}
		r.cfg = &cfg
	}
	bookmark := w.task.Label("bookmark")
	agent, err := r.repo.TaskCommand(*r.cfg, ws.DefaultAgent(), w.task)
	if err != nil {
		r.repo.Notify(bookmark, w.task.ID+" rejected, but "+err.Error()+"; no agent started", "request")
		return false, w.mark()
	}
	plans, err := ws.Plans(r.tasks, w.task.ID)
	if err != nil {
		return false, err
	}
	if w.tab != "" {
		if err := r.repo.Herdr.CloseTab(w.tab); err != nil {
			return false, err
		}
	}
	err = r.repo.Relaunch(w.task.ID, bookmark, agent, ws.OpeningPrompt(w.task.ID, bookmark, plans)+" "+w.note)
	if errors.Is(err, ws.ErrNoBookmark) {
		r.repo.Notify(bookmark, w.task.ID+" rejected, but bookmark "+bookmark+" is gone; no agent started", "request")
		return false, w.mark()
	}
	if err != nil {
		return true, fmt.Errorf("relaunching: %w", err)
	}
	r.repo.Notify(bookmark, w.task.ID+" rejected; new agent started on "+bookmark, "done")
	return true, w.mark()
}
