// Package ws manages the jj workspaces ai-ws gives each agent: ../<repo>-NAME
// with bookmark NAME and a herdr tab labelled "ai · <repo>-NAME".
package ws

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/Buttars/kybern/internal/herdr"
	"github.com/Buttars/kybern/internal/jj"
	"github.com/Buttars/kybern/internal/logx"
	"github.com/Buttars/kybern/internal/run"
	"github.com/Buttars/kybern/internal/state"
)

// ErrDirty means a workspace holds changes that are not in any bookmark.
var ErrDirty = errors.New("workspace has uncommitted changes")

type Repo struct {
	Root  string // default workspace root
	Name  string // basename of Root
	JJ    jj.JJ  // runs in Root
	Herdr herdr.Herdr
	Store state.Store
}

// Open finds the repo containing dir, from any of its workspaces.
func Open(r run.Runner, store state.Store, dir string) (*Repo, error) {
	root, err := jj.JJ{R: r, Dir: dir}.WorkspaceRoot("default")
	if err != nil {
		return nil, err
	}
	return &Repo{
		Root:  root,
		Name:  filepath.Base(root),
		JJ:    jj.JJ{R: r, Dir: root},
		Herdr: herdr.Herdr{R: r},
		Store: store,
	}, nil
}

func (r *Repo) Dir(name string) string {
	return filepath.Join(filepath.Dir(r.Root), r.Name+"-"+name)
}

func (r *Repo) TabLabel(name string) string { return "ai · " + r.Name + "-" + name }

func (r *Repo) exists(name string) bool {
	info, err := os.Stat(r.Dir(name))
	return err == nil && info.IsDir()
}

// Notify tells the user; sound is "done" for news, "request" when they need to act.
func (r *Repo) Notify(name, body, sound string) {
	title := "ai-ws: " + name
	logx.Printf("notify %s: %s", title, body)
	fmt.Fprintf(os.Stderr, "%s: %s\n", title, body)
	r.Herdr.Notify(title, body, sound)
}

// Clean snapshots NAME's workspace and reports whether its working copy is
// empty. A missing workspace is clean. A workspace that cannot be snapshotted
// (stale) is an error: its unrecorded files are invisible, so nothing may
// treat it as clean.
func (r *Repo) Clean(name string) (bool, error) {
	if !r.exists(name) {
		return true, nil
	}
	if err := r.JJ.In(r.Dir(name)).Snapshot(); err != nil {
		return false, fmt.Errorf("can't snapshot %s (stale?): %w", r.Dir(name), err)
	}
	return r.JJ.Has(jj.WorkingCopy(name) + " & empty()")
}

// ErrOffLine means a workspace holds commits that its bookmark can't reach by
// moving forward, so landing the bookmark would leave them behind.
var ErrOffLine = errors.New("workspace has commits that are not on its bookmark's line")

// Advance moves bookmark NAME forward to the last commit in its workspace
// when the agent committed past it: agents run `jj new` without moving the
// bookmark, and landing only takes what the bookmark points at.
func (r *Repo) Advance(name string) error {
	if !r.exists(name) {
		return nil
	}
	b := jj.Bookmark(name)
	last := jj.WorkingCopy(name) + "-"
	ahead, err := r.JJ.Has("(::(" + last + ") ~ ::(" + b + " | trunk())) ~ empty()")
	if err != nil || !ahead {
		return err
	}
	if onLine, err := r.JJ.Has(b + " & ::(" + last + ")"); err != nil {
		return err
	} else if !onLine {
		return ErrOffLine
	}
	return r.JJ.BookmarkSet(name, last)
}

// ErrBusy means NAME's agent is mid-turn, so its files may be changing.
var ErrBusy = errors.New("its agent is working")

// Freshen updates NAME's stale workspace, as rewriting a commit below it from
// another workspace leaves it. jj moves changes it had not snapshotted into a
// divergent copy of the working-copy commit; Freshen checks that copy out
// again so they are back on disk. It refuses while the agent is working: a
// file written during the update could be lost.
func (r *Repo) Freshen(name string) error {
	tab, err := r.Herdr.TabID(r.TabLabel(name))
	if err != nil {
		return err
	}
	if tab != "" {
		agent, err := r.Herdr.AgentInTab(tab)
		if err != nil {
			return err
		}
		if agent != nil && !agent.Idle() {
			return ErrBusy
		}
	}
	in := r.JJ.In(r.Dir(name))
	if err := in.UpdateStale(); err != nil {
		return err
	}
	wc := jj.WorkingCopy(name)
	change, err := r.JJ.ChangeID(wc)
	if err != nil {
		return err
	}
	fresh, err := r.JJ.Revs(wc)
	if err != nil || len(fresh) != 1 {
		return fmt.Errorf("resolving %s: %v", wc, err)
	}
	kept, err := r.JJ.Revs("change_id(" + change + ") ~ " + wc)
	if err != nil {
		return err
	}
	switch len(kept) {
	case 0:
		return nil
	case 1:
		if err := in.Edit(kept[0]); err != nil {
			return err
		}
		// jj abandons an empty working copy it moves off on its own.
		if left, _ := r.JJ.Has(fresh[0] + " & visible()"); !left {
			return nil
		}
		return in.Abandon(fresh[0])
	default:
		return fmt.Errorf("working copy of %s is divergent %d ways", name, len(kept)+1)
	}
}

// Remove forgets NAME's workspace, deletes its directory and closes its tab.
// It is the only code that deletes a workspace, and it refuses unless the
// workspace is verifiably clean. Closing the tab comes last: when the caller
// runs inside that tab, it ends the caller.
func (r *Repo) Remove(name string) error {
	unlock, err := r.Store.Lock("ws-" + r.Name + "-" + name)
	if err != nil {
		return err
	}
	defer unlock()
	dir := r.Dir(name)
	if r.exists(name) {
		clean, err := r.Clean(name)
		if err != nil {
			return err
		}
		if !clean {
			return ErrDirty
		}
		if cwd, err := os.Getwd(); err == nil && (cwd == dir || strings.HasPrefix(cwd, dir+string(os.PathSeparator))) {
			if err := os.Chdir(r.Root); err != nil {
				return err
			}
		}
		if err := r.JJ.WorkspaceForget(name); err != nil {
			return err
		}
		if err := os.RemoveAll(dir); err != nil {
			return err
		}
	}
	return r.CloseTab(name)
}

func (r *Repo) CloseTab(name string) error {
	tab, err := r.Herdr.TabID(r.TabLabel(name))
	if err != nil || tab == "" {
		return err
	}
	return r.Herdr.CloseTab(tab)
}

// Create adds workspace NAME with bookmark NAME and opens an agent tab there.
func (r *Repo) Create(name, herdrWorkspace, agent string) error {
	dir := r.Dir(name)
	if err := r.JJ.WorkspaceAdd(name, dir, ""); err != nil {
		return err
	}
	if err := r.JJ.BookmarkCreate(name, jj.WorkingCopy(name)); err != nil {
		return err
	}
	if err := r.Store.SaveRepo(r.Root); err != nil {
		return err
	}
	if err := r.allowEnv(dir); err != nil {
		return err
	}
	return r.Herdr.OpenAgentTab(r.where(herdrWorkspace), dir, r.TabLabel(name), agent, nil, true)
}

// allowEnv trusts a new workspace's .envrc and devenv.nix so its dev shell
// loads for the agent. The user approved this for every ai-ws workspace; a
// machine without direnv or devenv simply skips that step.
func (r *Repo) allowEnv(dir string) error {
	steps := []struct {
		file string
		cmd  run.Cmd
	}{
		{".envrc", run.Cmd{Name: "direnv", Args: []string{"allow", dir}}},
		{"devenv.nix", run.Cmd{Dir: dir, Name: "devenv", Args: []string{"allow"}}},
	}
	for _, s := range steps {
		if _, err := os.Stat(filepath.Join(dir, s.file)); err != nil {
			continue
		}
		if _, err := r.JJ.R.Run(s.cmd); err != nil && !errors.Is(err, exec.ErrNotFound) {
			return err
		}
	}
	return nil
}

// Tell queues text for the agent in NAME's tab and delivers it now if the
// agent is idle. A busy agent gets it from watchd once its turn ends; it may
// be the very agent whose approval triggered this.
func (r *Repo) Tell(name, text string) error {
	logx.Printf("queued for %s-%s: %s", r.Name, name, text)
	if err := r.Store.Enqueue(state.Message{Repo: r.Root, Name: name, Text: text}); err != nil {
		return err
	}
	return Deliver(r.Store, r.Herdr)
}

// AgentGrace is how long a tab may go without an agent before ai-ws takes the
// agent for gone: one starts some seconds after its tab opens.
var AgentGrace = 10 * time.Minute

// Deliver sends each idle agent everything queued for it as one prompt, so
// news found together costs it one turn. Messages whose tab is gone, or has
// had no agent for AgentGrace, go to the user instead.
func Deliver(store state.Store, h herdr.Herdr) error {
	unlock, err := store.Lock("queue")
	if err != nil {
		return err
	}
	defer unlock()
	pending, err := store.Pending()
	if err != nil {
		return err
	}
	var keys []string
	queued := map[string][]state.Message{}
	for _, m := range pending {
		key := m.Repo + "\x00" + m.Name
		if queued[key] == nil {
			keys = append(keys, key)
		}
		queued[key] = append(queued[key], m)
	}
	for _, key := range keys {
		msgs := queued[key]
		m := msgs[0]
		texts := make([]string, len(msgs))
		for i, q := range msgs {
			texts[i] = q.Text
		}
		m.Text = strings.Join(texts, "\n\n")
		done := func() error {
			for _, q := range msgs {
				if err := store.Done(q); err != nil {
					return err
				}
			}
			return nil
		}
		repo := &Repo{Root: m.Repo, Name: filepath.Base(m.Repo), Herdr: h}
		tab, err := h.TabID(repo.TabLabel(m.Name))
		if err != nil {
			return err
		}
		var agent *herdr.Agent
		if tab != "" {
			if agent, err = h.AgentInTab(tab); err != nil {
				return err
			}
		}
		if agent == nil {
			if tab != "" && time.Since(m.Queued) < AgentGrace {
				continue
			}
			repo.Notify(m.Name, "no agent to tell: "+m.Text, "request")
			if err := done(); err != nil {
				return err
			}
			continue
		}
		if !agent.Idle() {
			continue
		}
		if err := h.Prompt(agent.PaneID, m.Text); err != nil {
			// Kept for the next pass; the agent may have just turned busy.
			fmt.Fprintf(os.Stderr, "ai-ws: prompting %s: %v\n", m.Name, err)
			continue
		}
		logx.Printf("told %s-%s: %s", repo.Name, m.Name, m.Text)
		if err := done(); err != nil {
			return err
		}
	}
	return nil
}

// SetPickup turns unattended pickup on or off for the repo. Turning it on
// also registers the repo, which watchd only checks once ai-ws knows it.
func (r *Repo) SetPickup(on bool) error {
	if !on {
		return r.JJ.SetRepoConfig("ai-ws.pickup", "")
	}
	if err := r.JJ.SetRepoConfig("ai-ws.pickup", "true"); err != nil {
		return err
	}
	return r.Store.SaveRepo(r.Root)
}
