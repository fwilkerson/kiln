// Package cost holds the rules by which kiln counts what sessions cost: what is new in a total that one tells, and what
// that was spent on.
//
//	a.Began("s1", true)                 // a session started, and has spent nothing yet
//	a.Told(now, cost.Run{Session: "s1"}, 1.20) // all that it cost so far, as its status line says
//	a.ReviewBegan("code-review")        // what it tells from now on goes to that review
//	parts := a.TakeClosed()             // for the log, which gets each dollar once
//
// An [Account] is of one job, or of the project's coordinators. A session tells its own total, again and again. That
// goes on where the session is resumed, begins at 0 for the next session in the tab, and falls back where Claude Code
// was killed before it could write the total down. So an Account counts only by how much each total grew.
//
// The prices are Claude Code's.
package cost

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"time"
)

// Account is what the sessions of a job, or of the coordinators, cost. The zero value is one of no session.
type Account struct{ kept kept }

// Part is a part of the cost, for one line of the log.
type Part struct {
	Run

	// At is when the last of it was spent.
	At time.Time `json:"at"`
	// Review is the run of a review that it was spent on, such as "code-review #2", or "" for all other work.
	Review string  `json:"review,omitempty"`
	USD    float64 `json:"usd"`
}

// Run is which session it is, and what that runs with. Each is in Claude Code's words, or "" where it told none.
type Run struct {
	Session string `json:"session,omitempty"`
	Model   string `json:"model,omitempty"`
	Effort  string `json:"effort,omitempty"`
}

// Began notes that a session started, or goes on. [Account.Told] counts only what such a session tells. For one that
// the account does not know yet, anew is whether it has spent nothing so far. If it has spent, that was on something
// else, and the first total that it tells does not count.
func (a *Account) Began(session string, anew bool) {
	if session == "" {
		return
	}

	if a.kept.Totals == nil {
		a.kept.Totals = map[string]total{}
	}

	last, known := a.kept.Totals[session]
	if !known && anew {
		last.USD = new(float64)
	}

	last.MayFall = true
	a.kept.Totals[session] = last
}

// ClosePart ends the part that gathers what is spent, so that [Account.TakeClosed] returns it too. What is spent later
// begins another.
func (a *Account) ClosePart() {
	if a.kept.Open != nil {
		a.kept.Closed = append(a.kept.Closed, *a.kept.Open)
		a.kept.Open = nil
	}
}

// LastRun is what the last session ran with that told its cost.
func (a *Account) LastRun() Run { return a.kept.Run }

// MarshalJSON implements [json.Marshaler].
func (a *Account) MarshalJSON() ([]byte, error) { return json.Marshal(a.kept) }

// ReviewBegan notes that a session is about to run a review. That is under way until [Account.ReviewEnded] or the next
// one, or goes on beside the session where [Account.ReviewWentOn] follows.
func (a *Account) ReviewBegan(skill string) {
	a.ReviewEnded("")

	if a.kept.Runs == nil {
		a.kept.Runs = map[string]int{}
	}

	a.kept.Runs[skill]++
	a.kept.Reviews = append(a.kept.Reviews, review{Name: fmt.Sprintf("%s #%d", skill, a.kept.Runs[skill])})
}

// ReviewEnded notes that a review is over: the one of a task in the background, or with "" the one that its session ran
// or waited for.
func (a *Account) ReviewEnded(task string) {
	a.kept.Reviews = slices.DeleteFunc(a.kept.Reviews, func(r review) bool { return r.Task == task })
}

// ReviewWentOn notes that the review which just began goes on in the background, as a task.
func (a *Account) ReviewWentOn(task string) {
	for i := range a.kept.Reviews {
		if a.kept.Reviews[i].Task == "" {
			a.kept.Reviews[i].Task = task
		}
	}
}

// Reviewing is whether a review is under way.
func (a *Account) Reviewing() bool { return len(a.kept.Reviews) > 0 }

// ReviewsLost notes that no review goes on, since the process of the session is another now.
func (a *Account) ReviewsLost() { a.kept.Reviews, a.kept.SpendsOn = nil, "" }

// TakeClosed returns each part that is ready for the log, the oldest first, and has the account forget it. A part
// closes after ten minutes, and as something else about it changes.
func (a *Account) TakeClosed() []Part {
	parts := a.kept.Closed
	a.kept.Closed = nil

	for i := range parts {
		parts[i].USD = round(parts[i].USD)
	}

	return parts
}

// Told notes all that a session has cost so far, in dollars, and returns whether that changed the account.
//
// A session tells its cost a moment after it spent it. So what it tells first after a review began was spent before
// that, and what it tells first after one ended went to the review.
//
// Each total comes from a process of its own, and one may come late, after a higher one. That is no news.
func (a *Account) Told(at time.Time, run Run, usd float64) (changed bool) {
	last, began := a.kept.Totals[run.Session]
	if !began || last.USD != nil && usd < *last.USD && !last.MayFall {
		return false
	}

	spent := 0.0
	if last.USD != nil {
		spent = max(0, usd-*last.USD)
	}

	on, next := a.kept.SpendsOn, ""
	if a.Reviewing() {
		next = a.kept.Reviews[0].Name
	}

	changed = last.MayFall || *last.USD != usd || run != a.kept.Run || on != next
	a.kept.Totals[run.Session], a.kept.Run, a.kept.SpendsOn = total{USD: &usd}, run, next

	if open := a.kept.Open; open != nil {
		another := spent > 0 && (open.Run != run || open.Review != on)
		if another || at.Sub(a.kept.Opened) >= longest {
			a.ClosePart()

			changed = true
		}
	}

	if spent == 0 {
		return changed
	}

	if a.kept.Open == nil {
		a.kept.Open, a.kept.Opened = &Part{Run: run, Review: on}, at
	}

	a.kept.Open.At = at
	a.kept.Open.USD += spent
	a.kept.USD += spent

	return true
}

// USD is all that was spent, in dollars. It is 0 where no session told a cost yet.
func (a *Account) USD() float64 { return round(a.kept.USD) }

// UnmarshalJSON implements [json.Unmarshaler].
func (a *Account) UnmarshalJSON(text []byte) error { return json.Unmarshal(text, &a.kept) }

// longest is how long a part gathers what is spent. The log can then tell to about that time when it was.
const longest = 10 * time.Minute

// kept is what the disk holds of an [Account].
type kept struct {
	USD float64 `json:"usd,omitempty"`
	Run Run     `json:"run,omitzero"`
	// Totals holds what each session told last.
	Totals map[string]total `json:"totals,omitempty"`

	// Open is what was spent since Opened and is not ready for the log, or nil. Closed is what is.
	Open   *Part     `json:"open,omitempty"`
	Opened time.Time `json:"opened,omitzero"`
	Closed []Part    `json:"closed,omitempty"`

	// Reviews are those under way. What is spent goes to the first, since nothing tells two apart that run at once.
	Reviews []review `json:"reviews,omitempty"`
	// SpendsOn is the review to which the next total goes, or "".
	SpendsOn string `json:"spendsOn,omitempty"`
	// Runs counts the runs of each review.
	Runs map[string]int `json:"runs,omitempty"`
}

// review is a run of a review. Task is "" for one that its session runs or waits for.
type review struct {
	Name string `json:"name"`
	Task string `json:"task,omitempty"`
}

// total is what a session told last. USD is nil where what it tells next is not to count. MayFall is whether the
// session started since, so that a lower total is news of it, and not an older one.
type total struct {
	USD     *float64 `json:"usd,omitempty"`
	MayFall bool     `json:"mayFall,omitempty"`
}

// round cuts what a sum of floats adds behind the millionth of a dollar.
func round(usd float64) float64 { return math.Round(usd*1e6) / 1e6 }
