package ws

import (
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/Buttars/kybern/internal/config"
	"github.com/Buttars/kybern/internal/jj"
	"github.com/Buttars/kybern/internal/state"
	"github.com/Buttars/kybern/internal/td"
)

// Validation is a status between In review and approval (ADR-0005). td has no
// custom statuses, so a validating task is in_review with the Validating
// label. Only tasks labelled ValidateLabel are validated.
const (
	ValidateLabel = "validate"
	Validating    = "validating"
	// ValidateAgent is the agent validate sessions run in.
	ValidateAgent = "validate"
)

// IsValidating reports whether t is in the Validating status.
func IsValidating(t td.Task) bool {
	return t.Status == "in_review" && slices.Contains(t.Labels, Validating)
}

// ValidatePrompt is a validate session's first prompt.
func ValidatePrompt(task, bookmark string) string {
	return "Validate " + task + ": check the work on bookmark " + bookmark + ", checked out in this workspace, against what " + task +
		" was meant to deliver (td show " + task + "). Don't change the work. Give your verdict with `ai-ws validate pass " + task +
		" \"<what you checked>\"`, or `ai-ws validate fail " + task + " \"<what is missing or wrong>\"`, which returns it to its build session."
}

// LaunchValidate starts a validate session on task t, which is in review on
// its bookmark: a workspace and bookmark stacked on the build's last commit,
// and a tab running the validate agent. rejected is the review's key
// (state.Validation.Rejected).
func (r *Repo) LaunchValidate(tasks td.TD, cfg config.Config, harness string, t td.Task, rejected string) (string, error) {
	bookmark := t.Label("bookmark")
	b := jj.Bookmark(bookmark)
	if ok, err := r.JJ.Has(b); err != nil {
		return "", err
	} else if !ok {
		return "", fmt.Errorf("no bookmark %s to validate %s on", bookmark, t.ID)
	}
	// Commits the build made past its bookmark land with it (Advance), so
	// they are part of what is validated. Without a build workspace the
	// revset fails: the bookmark is all there is.
	base := b
	last := jj.WorkingCopy(bookmark) + "-"
	if ok, err := r.JJ.Has(b + " & ::(" + last + ")"); err == nil && ok {
		base = last
	}
	name, err := Unique(bookmark+"-validate", func(n string) (bool, error) {
		if r.exists(n) {
			return true, nil
		}
		return r.JJ.BookmarkTaken(n)
	})
	if err != nil {
		return "", err
	}
	dir := r.Dir(name)
	if err := r.JJ.WorkspaceAdd(name, dir, base); err != nil {
		return "", err
	}
	if err := r.JJ.BookmarkCreate(name, jj.WorkingCopy(name)); err != nil {
		return "", err
	}
	if err := tasks.AddLabel(t.ID, Validating); err != nil {
		return "", errors.Join(err, r.dropValidate(name))
	}
	rec := state.Validation{Repo: r.Root, Task: t.ID, Name: name, Rejected: rejected, Since: time.Now().UTC()}
	if err := r.Store.SaveValidation(rec); err != nil {
		return name, err
	}
	if err := r.Store.SaveRepo(r.Root); err != nil {
		return name, err
	}
	if err := r.allowEnv(dir); err != nil {
		return name, err
	}
	agent := r.AgentCommand(cfg, agentSession(cfg, harness, ValidateAgent))
	if err := r.Herdr.OpenAgentTab(r.where(""), dir, r.TabLabel(name), agent, []string{"TD_TASK=" + t.ID}, false); err != nil {
		return name, err
	}
	return name, r.Store.Enqueue(state.Message{Repo: r.Root, Name: name, Text: ValidatePrompt(t.ID, bookmark)})
}

// Verdict ends the validation of task id: a pass comments verdict on the
// task, a fail rejects it with verdict as the reason, which watchd returns to
// its build session. Either way the task leaves Validating; watchd removes
// the validate workspace once its session is idle.
func (r *Repo) Verdict(tasks td.TD, id string, pass bool, verdict string) error {
	rec, err := r.Store.LoadValidation(r.Root, id)
	if err != nil {
		return err
	}
	if rec == nil || rec.Verdict != "" || rec.Cleared {
		return fmt.Errorf("no validation of %s is waiting for a verdict", id)
	}
	t, err := tasks.Show(id)
	if err != nil {
		return err
	}
	if !IsValidating(t) {
		return fmt.Errorf("%s is %s, not validating", id, t.Status)
	}
	rec.Verdict = "fail"
	if pass {
		rec.Verdict = "pass"
		err = tasks.Comment(id, "Validated: "+verdict)
	} else {
		err = tasks.Reject(id, verdict)
	}
	if err != nil {
		return err
	}
	if err := tasks.RemoveLabel(id, Validating); err != nil {
		return err
	}
	if err := r.Store.SaveValidation(*rec); err != nil {
		return err
	}
	bookmark := t.Label("bookmark")
	if pass {
		r.Notify(bookmark, id+" passed validation; ready to approve", "request")
	} else {
		r.Notify(bookmark, id+" failed validation: "+verdict, "done")
	}
	return nil
}

// ClearValidation removes a validation's workspace, tab and bookmark and
// records that it has. A workspace with changes is kept for the user, as
// removeLanded keeps one.
func (r *Repo) ClearValidation(rec state.Validation) error {
	if err := r.Remove(rec.Name); err != nil {
		r.Notify(rec.Name, "validation over, but kept its workspace: "+err.Error()+"; save or discard its changes, then run 'ai-ws done "+rec.Name+"'", "request")
	}
	if err := r.deleteBookmark(rec.Name); err != nil {
		return err
	}
	rec.Cleared = true
	return r.Store.SaveValidation(rec)
}

func (r *Repo) dropValidate(name string) error {
	return errors.Join(r.Remove(name), r.deleteBookmark(name))
}

func (r *Repo) deleteBookmark(name string) error {
	if ok, err := r.JJ.Has(jj.Bookmark(name)); err != nil || !ok {
		return err
	}
	return r.JJ.BookmarkDelete(name)
}
