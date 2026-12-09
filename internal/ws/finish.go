package ws

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Buttars/kybern/internal/jj"
	"github.com/Buttars/kybern/internal/logx"
	"github.com/Buttars/kybern/internal/state"
	"github.com/Buttars/kybern/internal/td"
)

// SummaryPrefix starts the td comment an agent leaves on its tasks once its
// work has landed; finding it is how ai-ws knows the summary is written.
const SummaryPrefix = "Session summary:"

// SummaryWait is how long a landed workspace waits for its agent's summary
// before it is removed without one.
var SummaryWait = 20 * time.Minute

// Finish removes NAME's workspace now that its work has landed (why says
// how), unless its agent is still there: then the agent is asked to record a
// session summary on the bookmark's tasks first, and FinishPending removes
// the workspace once it has.
func (r *Repo) Finish(name, why string) error {
	alive, err := r.AgentAlive(name)
	if err != nil || !alive {
		return r.removeLanded(name)
	}
	ids, err := r.bookmarkTasks(name)
	if err != nil || len(ids) == 0 {
		return r.removeLanded(name)
	}
	var cmds []string
	for _, id := range ids {
		cmds = append(cmds, fmt.Sprintf("`td comment %s \"%s ...\"`", id, SummaryPrefix))
	}
	msg := fmt.Sprintf("%s. Before this workspace closes, record what this session did on %s: %s, in a few lines covering what changed, decisions made and why, and anything left undone. Nothing else is needed; the workspace and this tab close once it is written.",
		why, strings.Join(ids, ", "), strings.Join(cmds, ", "))
	if err := r.Tell(name, msg); err != nil {
		return errors.Join(err, r.removeLanded(name))
	}
	return r.Store.SaveFinishing(state.Finishing{Repo: r.Root, Name: name, Tasks: ids, Since: time.Now().UTC()})
}

// FinishPending removes a waiting workspace once its summary is written and
// its agent is idle, or once its agent is gone or SummaryWait has passed.
func (r *Repo) FinishPending(f state.Finishing) error {
	tasks := td.TD{R: r.JJ.R, Dir: r.Root}
	late := time.Since(f.Since) > SummaryWait
	written := false
	for _, id := range f.Tasks {
		comments, err := tasks.Comments(id)
		if err != nil {
			return err
		}
		for _, c := range comments {
			at, err := time.Parse(time.RFC3339Nano, c.CreatedAt)
			if err == nil && !at.Before(f.Since) && strings.HasPrefix(c.Text, SummaryPrefix) {
				written = true
			}
		}
	}
	tab, err := r.Herdr.TabID(r.TabLabel(f.Name))
	if err != nil {
		return err
	}
	idle, gone := true, tab == ""
	if !gone {
		agent, err := r.Herdr.AgentInTab(tab)
		if err != nil {
			return err
		}
		gone = agent == nil
		idle = gone || agent.Idle()
	}
	switch {
	case written && idle, gone:
	case late:
		logx.Printf("%s-%s: no session summary after %s; removing anyway", r.Name, f.Name, SummaryWait)
	default:
		return nil
	}
	if err := r.Store.DeleteFinishing(f.Repo, f.Name); err != nil {
		return err
	}
	return r.removeLanded(f.Name)
}

// DropPlan deletes NAME's bookmark and removes its workspace once its plan
// task is approved: a plan is a Plan: comment, so there is nothing to land.
// Commits on the bookmark or in its workspace are not a plan, so a bookmark
// with any is kept and the user asked to deal with them.
func (r *Repo) DropPlan(name string) error {
	b := jj.Bookmark(name)
	has, err := r.JJ.Has(b)
	if err != nil {
		return err
	}
	var heads []string
	if has {
		heads = append(heads, b)
	}
	if r.exists(name) {
		heads = append(heads, jj.WorkingCopy(name))
	}
	if len(heads) > 0 {
		work, err := r.JJ.Revs("trunk()..(" + strings.Join(heads, " | ") + ") ~ empty()")
		if err != nil {
			return err
		}
		if len(work) > 0 {
			r.Notify(name, fmt.Sprintf("plan approved, but %s carries %d commit(s) a plan should not have: %s; land them with 'ai-ws land %s' or abandon them, then run 'ai-ws done %s' and 'jj bookmark delete %s'",
				name, len(work), strings.Join(work, ", "), name, name, name), "request")
			return nil
		}
	}
	// Before Remove: closing the tab ends the caller when it runs there.
	if has {
		if err := r.JJ.BookmarkDelete(name); err != nil {
			return err
		}
	}
	if err := r.Remove(name); err != nil {
		r.Notify(name, "plan approved and bookmark dropped, but kept its workspace: "+err.Error()+"; run 'ai-ws done "+name+"'", "request")
		return nil
	}
	r.Notify(name, "plan approved; bookmark and workspace dropped", "done")
	return nil
}

func (r *Repo) removeLanded(name string) error {
	if err := r.Remove(name); err != nil {
		r.Notify(name, "landed, but kept its workspace: "+err.Error()+"; save or discard its changes, then run 'ai-ws done "+name+"'", "request")
	}
	return nil
}

// bookmarkTasks lists the IDs of the tasks labelled with bookmark NAME in
// this repo's td database.
func (r *Repo) bookmarkTasks(name string) ([]string, error) {
	tasks, err := td.TD{R: r.JJ.R, Dir: r.Root}.WithLabel("bookmark:" + name)
	if err != nil {
		return nil, err
	}
	var ids []string
	for _, t := range tasks {
		if repo := t.Label("repo"); repo == "" || repo == r.Name {
			ids = append(ids, t.ID)
		}
	}
	return ids, nil
}
