package td_test

import (
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Buttars/kybern/internal/td"
	"github.com/Buttars/kybern/internal/testrepo"
)

// world is a td database the contract suite can arrange: the fake in
// testrepo, or the real td behind -tags contract.
type world interface {
	TD() td.TD
	Create(t *testing.T, title string, labels ...string) string
	DependOn(t *testing.T, id, dep string)
	Start(t *testing.T, id string)
	// Submit takes an open task to in_review.
	Submit(t *testing.T, id string)
}

func ids(tasks []td.Task) []string {
	var out []string
	for _, t := range tasks {
		out = append(out, t.ID)
	}
	slices.Sort(out)
	return out
}

func sorted(s ...string) []string {
	slices.Sort(s)
	return s
}

func runContract(t *testing.T, w world) {
	c := w.TD()
	a := w.Create(t, "first", "bookmark:x", "keep")
	b := w.Create(t, "second")
	w.DependOn(t, a, b)

	t.Run("show", func(t *testing.T) {
		task, err := c.Show(a)
		if err != nil {
			t.Fatal(err)
		}
		if task.ID != a || task.Title != "first" || task.Status != "open" || task.Label("bookmark") != "x" {
			t.Fatalf("task = %+v", task)
		}
	})
	t.Run("show missing names the task", func(t *testing.T) {
		_, err := c.Show("td-nope")
		if err == nil || !strings.Contains(err.Error(), "not found") {
			t.Fatalf("err = %v", err)
		}
	})
	t.Run("lists", func(t *testing.T) {
		got, err := c.WithLabel("bookmark:x")
		if err != nil || !slices.Equal(ids(got), []string{a}) {
			t.Fatalf("WithLabel = %v, %v", ids(got), err)
		}
		got, err = c.Open()
		if err != nil || !slices.Equal(ids(got), sorted(a, b)) {
			t.Fatalf("Open = %v, %v", ids(got), err)
		}
		got, err = c.All()
		if err != nil || !slices.Equal(ids(got), sorted(a, b)) {
			t.Fatalf("All = %v, %v", ids(got), err)
		}
	})
	t.Run("deps", func(t *testing.T) {
		deps, err := c.Deps(a)
		if err != nil || !slices.Equal(deps, []string{b}) {
			t.Fatalf("Deps(a) = %v, %v", deps, err)
		}
		deps, err = c.Deps(b)
		if err != nil || len(deps) != 0 {
			t.Fatalf("Deps(b) = %v, %v", deps, err)
		}
	})
	t.Run("comments", func(t *testing.T) {
		if err := c.Comment(a, "hello"); err != nil {
			t.Fatal(err)
		}
		got, err := c.Comments(a)
		if err != nil || len(got) != 1 || got[0].Text != "hello" {
			t.Fatalf("Comments(a) = %+v, %v", got, err)
		}
		if _, err := time.Parse(time.RFC3339Nano, got[0].CreatedAt); err != nil {
			t.Fatalf("created_at: %v", err)
		}
		if got, err := c.Comments(b); err != nil || len(got) != 0 {
			t.Fatalf("Comments(b) = %+v, %v", got, err)
		}
	})
	t.Run("labels", func(t *testing.T) {
		if err := c.AddLabel(b, "hold"); err != nil {
			t.Fatal(err)
		}
		if task, _ := c.Show(b); !slices.Contains(task.Labels, "hold") {
			t.Fatalf("labels after add = %v", task.Labels)
		}
		if err := c.RemoveLabel(b, "hold"); err != nil {
			t.Fatal(err)
		}
		if task, _ := c.Show(b); slices.Contains(task.Labels, "hold") {
			t.Fatalf("labels after remove = %v", task.Labels)
		}
	})
	t.Run("block and unblock", func(t *testing.T) {
		if err := c.Block(b, "why"); err != nil {
			t.Fatal(err)
		}
		if task, _ := c.Show(b); task.Status != "blocked" {
			t.Fatalf("status after block = %q", task.Status)
		}
		if err := c.Unblock(b); err != nil {
			t.Fatal(err)
		}
		if task, _ := c.Show(b); task.Status != "open" {
			t.Fatalf("status after unblock = %q", task.Status)
		}
	})
	t.Run("in progress", func(t *testing.T) {
		w.Start(t, b)
		got, err := c.InProgress()
		if err != nil || !slices.Equal(ids(got), []string{b}) {
			t.Fatalf("InProgress = %v, %v", ids(got), err)
		}
	})
	t.Run("review and reject", func(t *testing.T) {
		w.Submit(t, a)
		got, err := c.InReview()
		if err != nil || !slices.Equal(ids(got), []string{a}) {
			t.Fatalf("InReview = %v, %v", ids(got), err)
		}
		if err := c.Reject(a, "bad work"); err != nil {
			t.Fatal(err)
		}
		task, err := c.Show(a)
		if err != nil || task.Status != "open" {
			t.Fatalf("after reject = %+v, %v", task, err)
		}
		if l, ok := task.LastLog(); !ok || l.Message != "Rejected: bad work" {
			t.Fatalf("last log = %+v, %v", l, ok)
		}
	})
}

type fakeWorld struct {
	e *testrepo.Env
	n int
}

func (f *fakeWorld) TD() td.TD { return td.TD{R: f.e.Runner(), Dir: f.e.Root} }

func (f *fakeWorld) Create(t *testing.T, title string, labels ...string) string {
	f.n++
	id := fmt.Sprintf("td-%d", f.n)
	f.e.Tasks = append(f.e.Tasks, td.Task{ID: id, Title: title, Status: "open", Labels: labels})
	return id
}

func (f *fakeWorld) DependOn(t *testing.T, id, dep string) {
	if f.e.Deps == nil {
		f.e.Deps = map[string][]string{}
	}
	f.e.Deps[id] = append(f.e.Deps[id], dep)
}

func (f *fakeWorld) status(id, status string) {
	for i := range f.e.Tasks {
		if f.e.Tasks[i].ID == id {
			f.e.Tasks[i].Status = status
		}
	}
}

func (f *fakeWorld) Start(t *testing.T, id string)  { f.status(id, "in_progress") }
func (f *fakeWorld) Submit(t *testing.T, id string) { f.status(id, "in_review") }

func TestContractFake(t *testing.T) {
	runContract(t, &fakeWorld{e: testrepo.New(t)})
}
