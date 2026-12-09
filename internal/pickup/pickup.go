// Package pickup decides which td tasks an agent may start on its own
// (ADR-0001, ADR-0002), and labels the ones that are not specified.
package pickup

import (
	"cmp"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Buttars/kybern/internal/td"
)

const (
	Hold      = "hold"
	NeedsInfo = "needs-info"
)

// Missing names the fields a task needs before it is specified.
func Missing(t td.Task) []string {
	var m []string
	if strings.TrimSpace(t.Description) == "" {
		m = append(m, "description")
	}
	if strings.TrimSpace(t.Acceptance) == "" {
		m = append(m, "acceptance criteria")
	}
	return m
}

func Specified(t td.Task) bool { return len(Missing(t)) == 0 }

// Eligible returns the tasks an agent may pick up, by priority then age.
// tasks must include closed ones so dependencies can be resolved; deps maps a
// task ID to the IDs it depends on.
func Eligible(tasks []td.Task, deps map[string][]string, now time.Time) []td.Task {
	status := make(map[string]string, len(tasks))
	for _, t := range tasks {
		status[t.ID] = t.Status
	}
	var out []td.Task
	for _, t := range tasks {
		if t.Status != "open" || t.Type == "epic" || !Specified(t) ||
			slices.Contains(t.Labels, NeedsInfo) || t.Label("bookmark") != "" {
			continue
		}
		if len(Blockers(t, deps[t.ID], status, now)) == 0 {
			out = append(out, t)
		}
	}
	slices.SortStableFunc(out, func(a, b td.Task) int {
		return cmp.Or(
			cmp.Compare(rank(a.Priority), rank(b.Priority)),
			created(a).Compare(created(b)),
			cmp.Compare(a.ID, b.ID),
		)
	})
	return out
}

// Blockers says why t can't start yet: it is held, deferred past now's date,
// or depends on a task that is not in review or closed. deps are t's
// dependencies; status maps task IDs to their status, and a dependency it
// lacks counts as missing.
func Blockers(t td.Task, deps []string, status map[string]string, now time.Time) []string {
	var out []string
	if slices.Contains(t.Labels, Hold) {
		out = append(out, "on hold")
	}
	if t.DeferUntil > now.Format(time.DateOnly) {
		out = append(out, "deferred until "+t.DeferUntil)
	}
	var unmet []string
	for _, d := range deps {
		switch s := status[d]; s {
		case "in_review", "closed":
		case "":
			unmet = append(unmet, d+" (missing)")
		default:
			unmet = append(unmet, d+" ("+s+")")
		}
	}
	if len(unmet) > 0 {
		out = append(out, "depends on "+strings.Join(unmet, ", "))
	}
	return out
}

// rank puts a missing or unknown priority after P4.
func rank(p string) int {
	if len(p) == 2 && p[0] == 'P' && p[1] >= '0' && p[1] <= '4' {
		return int(p[1] - '0')
	}
	return 5
}

func created(t td.Task) time.Time {
	c, _ := time.Parse(time.RFC3339Nano, t.CreatedAt)
	return c
}

// Action adds or removes the needs-info label on one task. Comment is set only
// when adding.
type Action struct {
	ID      string
	Add     bool
	Comment string
}

// NeedsInfoActions labels open, unspecified tasks that an agent could
// otherwise pick up, and unlabels them once specified. The label records that
// the comment was posted, so a task is never commented on twice.
func NeedsInfoActions(tasks []td.Task) []Action {
	var out []Action
	for _, t := range tasks {
		labelled := slices.Contains(t.Labels, NeedsInfo)
		missing := Missing(t)
		switch {
		case labelled && len(missing) == 0:
			out = append(out, Action{ID: t.ID})
		case !labelled && len(missing) > 0 && t.Status == "open" && t.Type != "epic" &&
			!slices.Contains(t.Labels, Hold) && t.Label("bookmark") == "":
			out = append(out, Action{ID: t.ID, Add: true, Comment: fmt.Sprintf(
				"Needs info: add %s. No agent will pick this task up until then.",
				strings.Join(missing, " and "))})
		}
	}
	return out
}

// Apply carries out actions, stopping at the first failure.
func Apply(t td.TD, actions []Action) error {
	for _, a := range actions {
		if !a.Add {
			if err := t.RemoveLabel(a.ID, NeedsInfo); err != nil {
				return err
			}
			continue
		}
		// Label before commenting: a failed label after a posted comment would
		// repost the comment on the next poll.
		if err := t.AddLabel(a.ID, NeedsInfo); err != nil {
			return err
		}
		if err := t.Comment(a.ID, a.Comment); err != nil {
			_ = t.RemoveLabel(a.ID, NeedsInfo)
			return err
		}
	}
	return nil
}
