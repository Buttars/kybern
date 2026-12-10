package land

import (
	"fmt"
	"os"
	"slices"

	"github.com/Buttars/kybern/internal/gh"
	"github.com/Buttars/kybern/internal/jj"
	"github.com/Buttars/kybern/internal/state"
)

// Prune removes every ai-ws workspace whose work is done: its bookmark
// reached trunk, or its PR merged (a squash merge never puts the bookmark's
// commits in trunk). Open PRs it finds are followed from then on. skip is a
// workspace directory to leave alone, the caller's own. A workspace whose
// bookmark is gone goes only when deleted is set: one is briefly bookmarkless
// while ai-ws creates it, so watchd leaves that case to `remit prune`.
func (l *Lander) Prune(skip string, deleted bool) error {
	repo := l.Repo
	if err := repo.JJ.Fetch(); err != nil {
		fmt.Fprintln(os.Stderr, "remit: fetch failed, using local bookmarks:", err)
	}
	names, err := repo.JJ.WorkspaceNames()
	if err != nil {
		return err
	}
	for _, name := range names {
		dir := repo.Dir(name)
		if name == "default" || dir == skip {
			continue
		}
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			continue // not made by ai-ws
		}
		b := jj.Bookmark(name)
		exists, _ := repo.JJ.Has(b)
		// A followed PR without its bookmark is a merge whose handling
		// stopped part way.
		rec, err := repo.Store.LoadPR(repo.Root, name)
		if err != nil {
			return err
		}
		followed := !exists && !deleted && rec != nil
		if !exists && !deleted && !followed {
			continue
		}
		inTrunk := false
		if exists {
			inTrunk, _ = repo.JJ.Has(b + " & ::trunk()")
		}
		if exists && !inTrunk || followed {
			if err := l.followPR(name); err != nil {
				fmt.Fprintf(os.Stderr, "remit: %s: %v\n", name, err)
			}
			continue
		}
		if err := repo.Remove(name); err != nil {
			fmt.Fprintf(os.Stderr, "remit: kept %s: %v\n", name, err)
			continue
		}
		fmt.Println("remit: pruned", name)
		l.LandWaiting(name)
	}
	prs, err := repo.Store.PRs()
	if err != nil {
		return err
	}
	for _, rec := range prs {
		if rec.Repo != repo.Root || slices.Contains(names, rec.Name) || deleted {
			continue
		}
		if exists, err := repo.JJ.Has(jj.Bookmark(rec.Name)); err != nil || exists {
			continue
		}
		// Neither bookmark nor workspace: a merge whose handling stopped
		// after removing the workspace.
		if err := l.followPR(rec.Name); err != nil {
			fmt.Fprintf(os.Stderr, "remit: %s: %v\n", rec.Name, err)
		}
	}
	return nil
}

// followPR cleans up after NAME's merged PR, or starts following an open one.
func (l *Lander) followPR(name string) error {
	repo := l.Repo
	rec, err := repo.Store.LoadPR(repo.Root, name)
	if err != nil {
		return err
	}
	var pr *gh.PR
	if rec != nil {
		pr, err = l.GH.View(rec.Number)
	} else {
		var head []string
		if head, err = repo.JJ.Revs(jj.Bookmark(name)); err == nil && len(head) > 0 {
			pr, err = l.GH.PRForHead(name, head[0])
		}
	}
	if err != nil || pr == nil {
		return err
	}
	switch pr.State {
	case "MERGED":
		return l.Merged(name)
	case "OPEN":
		if rec == nil {
			return repo.Store.SavePR(state.PR{Repo: repo.Root, Name: name, Number: pr.Number, URL: pr.URL, Head: pr.HeadRefOid, Login: l.Login})
		}
	}
	return nil
}
