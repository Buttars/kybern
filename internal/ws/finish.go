package ws

import (
	"fmt"
	"strings"

	"github.com/Buttars/kybern/internal/jj"
)

// Finish removes NAME's workspace now that its work has landed. The handoff
// already records what the session did, so nothing is asked of its agent.
func (r *Repo) Finish(name string) error {
	if err := r.Remove(name); err != nil {
		r.Notify(name, "landed, but kept its workspace: "+err.Error()+"; save or discard its changes, then run 'ai-ws done "+name+"'", "request")
	}
	return nil
}

// DropBookmark deletes bookmark NAME here and on every remote that has it.
// Left on a remote, its pre-rebase commits come back with each fetch as
// divergent copies of the ones that landed. A failed remote delete is
// reported to the user; only a failed local delete is an error.
func (r *Repo) DropBookmark(name string) error {
	remotes, err := r.JJ.BookmarkRemotes(name)
	if err != nil {
		return err
	}
	for _, remote := range remotes {
		// An untracked remote bookmark ignores the local delete.
		_ = r.JJ.BookmarkTrack(name, remote)
	}
	if err := r.JJ.BookmarkDelete(name); err != nil {
		return err
	}
	for _, remote := range remotes {
		if err := r.JJ.Push(remote, name); err != nil {
			r.Notify(name, "deleted locally, but deleting it from "+remote+" failed: "+err.Error()+"; run 'jj git push --remote "+remote+" -b exact:"+name+"'", "request")
		}
	}
	return nil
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
		if err := r.DropBookmark(name); err != nil {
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
