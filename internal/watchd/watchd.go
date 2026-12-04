// Package watchd is the one long-running ai-ws process: it delivers queued
// messages to agents once they are idle, and follows every open PR until it
// merges, relaying review comments and failing checks to the agent.
package watchd

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"

	"ai-ws/internal/config"
	"ai-ws/internal/gh"
	"ai-ws/internal/herdr"
	"ai-ws/internal/land"
	"ai-ws/internal/run"
	"ai-ws/internal/state"
	"ai-ws/internal/ws"
)

// ErrRunning means another watchd holds the lock.
var ErrRunning = errors.New("watchd is already running")

type Daemon struct {
	R     run.Runner
	Store state.Store
	// Poll is how often PRs are checked; Tick how often queued messages are tried.
	Poll, Tick time.Duration
}

func (d *Daemon) Run(ctx context.Context) error {
	unlock, ok, err := d.Store.TryLock("watchd")
	if err != nil {
		return err
	}
	if !ok {
		return ErrRunning
	}
	defer unlock()
	var polled time.Time
	for {
		if err := ws.Deliver(d.Store, herdr.Herdr{R: d.R}); err != nil {
			fmt.Fprintln(os.Stderr, "watchd: delivering messages:", err)
		}
		if time.Since(polled) >= d.Poll {
			d.PollAll()
			polled = time.Now()
		}
		select {
		case <-ctx.Done():
			return nil
		case <-time.After(d.Tick):
		}
	}
}

func (d *Daemon) PollAll() {
	prs, err := d.Store.PRs()
	if err != nil {
		fmt.Fprintln(os.Stderr, "watchd: reading followed PRs:", err)
		return
	}
	for _, rec := range prs {
		if err := d.PollPR(rec); err != nil {
			fmt.Fprintf(os.Stderr, "watchd: %s %s: %v\n", rec.Repo, rec.Name, err)
		}
	}
}

// PollPR checks one followed PR. Errors leave it followed, to retry next poll.
func (d *Daemon) PollPR(rec state.PR) error {
	if _, err := os.Stat(rec.Repo); err != nil {
		return d.Store.DeletePR(rec.Repo, rec.Name)
	}
	repo, err := ws.Open(d.R, d.Store, rec.Repo)
	if err != nil {
		return err
	}
	// The landing lock keeps a concurrent `ai-ws land` from rewriting the record.
	unlock, err := d.Store.Lock("land-" + repo.Name + "-" + rec.Name)
	if err != nil {
		return err
	}
	defer unlock()
	cfg, err := config.Load()
	if err != nil {
		return err
	}
	l, err := land.New(d.R, repo, rec.Login, cfg)
	if err != nil {
		return err
	}
	pr, err := l.GH.View(rec.Number)
	if err != nil {
		return err
	}
	switch pr.State {
	case "MERGED":
		repo.Notify(rec.Name, "merged: "+pr.URL, "done")
		return l.Merged(rec.Name)
	case "CLOSED":
		repo.Notify(rec.Name, "closed without merging; workspace kept", "request")
		return d.Store.DeletePR(rec.Repo, rec.Name)
	}
	if info, err := os.Stat(repo.Dir(rec.Name)); err != nil || !info.IsDir() {
		repo.Notify(rec.Name, "workspace gone; stopped following "+pr.URL, "request")
		return d.Store.DeletePR(rec.Repo, rec.Name)
	}

	inline, err := l.GH.InlineComments(pr.Number)
	if err != nil {
		return err
	}
	if count, authors, latest := Activity(pr, inline, rec.SeenAt, rec.AgentLogin); count > 0 {
		msg := fmt.Sprintf("PR %s has %d new review comment(s) from %s. Read them (gh pr view %d --comments; inline ones: gh api repos/{owner}/{repo}/pulls/%d/comments), address them in this workspace, push with `jj git push -b %s`, and reply on the PR, ending each reply with %s. Never merge it.",
			pr.URL, count, strings.Join(authors, ", "), pr.Number, pr.Number, rec.Name, land.Marker)
		if err := repo.Tell(rec.Name, msg); err != nil {
			return err
		}
		rec.SeenAt = latest
	}
	if failing := pr.Failing(); len(failing) > 0 && pr.HeadRefOid != rec.FailingHead {
		msg := fmt.Sprintf("Checks are failing on PR %s: %s. Inspect them (gh pr checks %d; gh run view --log-failed), fix them in this workspace, and push with `jj git push -b %s`.",
			pr.URL, strings.Join(failing, ", "), pr.Number, rec.Name)
		if err := repo.Tell(rec.Name, msg); err != nil {
			return err
		}
		rec.FailingHead = pr.HeadRefOid
	}
	return d.Store.SavePR(rec)
}

// Activity counts review activity newer than seen, leaving out the agent's own
// replies (they end with land.Marker or come from the agent account), and returns its authors and the newest
// timestamp. GitHub timestamps are RFC 3339 in UTC, so they order as strings.
func Activity(pr *gh.PR, inline []gh.InlineComment, seen, agent string) (count int, authors []string, latest string) {
	type item struct{ who, at, body string }
	var items []item
	for _, r := range pr.Reviews {
		items = append(items, item{r.Author.Login, r.SubmittedAt, r.Body})
	}
	for _, c := range pr.Comments {
		items = append(items, item{c.Author.Login, c.CreatedAt, c.Body})
	}
	for _, c := range inline {
		items = append(items, item{c.User.Login, c.CreatedAt, c.Body})
	}
	who := map[string]bool{}
	latest = seen
	for _, it := range items {
		if it.at == "" || it.at <= seen || strings.Contains(it.body, land.Marker) || (agent != "" && it.who == agent) {
			continue
		}
		count++
		who[it.who] = true
		if it.at > latest {
			latest = it.at
		}
	}
	for w := range who {
		authors = append(authors, w)
	}
	sort.Strings(authors)
	return count, authors, latest
}
