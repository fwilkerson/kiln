package board

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/fwilkerson/kiln/internal/claude/claudetest"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/kiln"
	"github.com/fwilkerson/kiln/internal/rex"
)

// TestAMonitorsJobShowsWhatItIsFor checks that a job without a report shows what the check found, as it was printed,
// and what the monitor asks for.
func TestAMonitorsJobShowsWhatItIsFor(t *testing.T) {
	t.Parallel()
	d, given := tasked(t)
	given.job.Spec, given.job.Source = false, ""
	given.job.Item, given.job.Prompt, given.job.Terms = "FAIL: Test__a__b", "Find **out** why.", "Commit your work."
	d.shows(given)
	d.shown = detailed{} // as on a board that just opened
	d.read()

	text := ansi.Strip(d.draw())
	for _, want := range []string{"FAIL: Test__a__b", "Find out why."} {
		if !strings.Contains(text, want) {
			t.Errorf("the board does not show %q:\n%s", want, text)
		}
	}

	if strings.Contains(text, "Commit your work.") {
		t.Errorf("the board shows what kiln adds for the session:\n%s", text)
	}
}

// TestAQuestionTakesThePlaceOfTheTask checks that the developer sees and answers what a job asks while they read its
// spec, beside the list or over the whole board. After that they read on where they were.
func TestAQuestionTakesThePlaceOfTheTask(t *testing.T) {
	t.Parallel()

	for _, sheet := range []string{"", "s"} {
		t.Run("after "+sheet, func(t *testing.T) {
			t.Parallel()
			d, given := tasked(t)

			if sheet != "" {
				d.open(sheet)
			}

			if text := ansi.Strip(d.draw()); !strings.Contains(text, "Line 0 of the spec") {
				t.Fatalf("the spec does not open at its top:\n%s", text)
			}

			d.press("space")
			d.press("d")

			was := ansi.Strip(strings.Join(d.details(), "\n"))
			given.job.Live = rex.Status{State: rex.Blocked, Kind: rex.Question, Says: "Which size?"}
			d.shows(given)
			d.read()

			if text := ansi.Strip(d.draw()); !strings.Contains(text, "Which size?") || !strings.Contains(text, working) &&
				!strings.Contains(text, waiting) || strings.Contains(text, "of the spec") {
				t.Fatalf("the question does not take the place of the spec beside the list:\n%s", text)
			}

			d.press("k") // which selects the row anew, as a look at another one and back does
			d.read()
			d.asked = time.Time{} // as if the question had been there for a while

			_, late := d.readSelected() // which arrives once the session went on

			d.press("2")

			if want := []string{"press block:1 2"}; !slices.Equal(*d.calls, want) {
				t.Errorf("the key asks for %q, want %q", *d.calls, want)
			}

			given.job.Live = rex.Status{State: rex.Working}
			given.job.Changed = given.job.Changed.Add(1) // as words from the board do to a job
			d.shows(given)
			d.update(late())
			d.read()

			if is := ansi.Strip(strings.Join(d.details(), "\n")); is != was {
				t.Errorf("after the answer, the board shows\n%s\nwant\n%s", is, was)
			}

			if sheet == "" {
				return
			}

			given.job.State, given.job.Changed = job.Ready, given.job.Changed.Add(1)
			given.job.Note = "Changes tax.go, which you want to see first."
			line := d.from
			d.shows(given)
			d.read()

			if d.from != line || d.shown.screen {
				t.Errorf("once the work is ready, its spec stands at line %d, want %d", d.from, line)
			}
		})
	}
}

// TestAReportOpensAtItsTop checks that the developer reads why work was refused from its start, though they had scrolled
// in the spec that stood there. A tab that is killed does not change the job.
func TestAReportOpensAtItsTop(t *testing.T) {
	t.Parallel()
	d, given := tasked(t)
	d.press("space")

	given.job.Note = strings.Repeat("The gate failed.\n\n", 100)
	given.job.Open, given.job.Halted = false, true
	d.shows(given)
	d.read()

	if text := ansi.Strip(d.draw()); d.from != 0 || !strings.Contains(text, "The gate failed.") {
		t.Errorf("the report opens at line %d:\n%s", d.from, text)
	}
}

// TestATaskIsReadOnce checks that git does not have to show a spec anew each second, while the status line beside it
// stays up to date. The developer sees the version that the session last read.
func TestATaskIsReadOnce(t *testing.T) {
	t.Parallel()

	for _, sheet := range []string{"", "s"} {
		t.Run("after "+sheet, func(t *testing.T) {
			t.Parallel()
			d, given := tasked(t)

			if sheet != "" {
				d.open(sheet)
			}

			before := given.reads
			given.status = "$2.00"

			d.reading = false
			if d.update(again{}); !d.reading {
				t.Fatal("the board does not look at the status line again")
			}

			d.read()

			if text := ansi.Strip(d.draw()); given.reads != before || !strings.Contains(text, "$2.00") {
				t.Errorf("the spec was read %d times more, want none, and $2.00 below it:\n%s", given.reads-before, text)
			}

			given.job.Read = map[string]string{given.job.Source: "v2"}
			d.shows(given)
			d.read()

			if text := ansi.Strip(d.draw()); !strings.Contains(text, "of the spec v2") {
				t.Errorf("the board does not show the version that the session read since:\n%s", text)
			}
		})
	}
}

// TestTheStatusLineStandsWhole checks that the developer reads all of the status line in a pane of any width, and that
// one which says nothing leaves no trace.
func TestTheStatusLineStandsWhole(t *testing.T) {
	t.Parallel()

	const line = "\x1b[96mshop\x1b[0m kiln/cart +12 -3 │ a model with a name │ ctx 331k · cache 59m · and more of all that · $120"

	for _, size := range []tea.WindowSizeMsg{{Width: 80, Height: 24}, {Width: 200, Height: 40}} {
		for _, sheet := range []string{"", "s"} {
			d, given := tasked(t)
			given.status = "\n" + line + "\n\n"

			d.update(size)
			d.read()

			if sheet != "" {
				d.open(sheet)
			}

			rows := d.details()

			var below []string

			for _, l := range rows[slices.IndexFunc(rows, func(l string) bool { return strings.Contains(l, " more: ") })+2:] {
				below = append(below, strings.TrimSpace(ansi.Strip(l)))
			}

			if got := strings.Join(below, " "); got != ansi.Strip(line) {
				t.Errorf("in %d columns, below the spec stands %q, want %q", size.Width, got, ansi.Strip(line))
			}

			if !strings.Contains(strings.Join(rows, ""), "\x1b[96mshop") {
				t.Error("the status line lost its colors")
			}

			given.status = "\n"

			d.read()

			if rows := d.details(); !strings.Contains(rows[len(rows)-1], " more: ") {
				t.Errorf("without a status line, the last row reads %q", rows[len(rows)-1])
			}
		}
	}
}

// given is a repository with one job, which builds a spec.
type given struct {
	heard

	job    kiln.JobNow
	status string
	reads  int // of the spec
}

// shows has the board look at the job as it is now.
func (d *desk) shows(g *given) {
	next, _ := d.showLook(looked{now: kiln.Now{Jobs: []kiln.JobNow{g.job}}})
	d.model = next.(model)
}

// Source implements [Repo].
func (g *given) Source(_ context.Context, j job.Facts) (string, error) {
	g.reads++

	var lines []string
	for i := range 100 {
		lines = append(lines, fmt.Sprintf("Line %d of the spec %s", i, j.Read[j.Source]))
	}

	return strings.Join(lines, "\n\n"), nil
}

// StatusLine implements [Repo].
func (g *given) StatusLine(string) (string, error) { return g.status, nil }

// tasked is a desk with a job at work on a spec, whose text is there.
func tasked(t *testing.T) (*desk, *given) {
	t.Helper()

	d := newDesk(t)
	g := &given{status: "$1.00",
		calls: d.calls, screen: claudetest.Question("Which size?", "One", "Two"),
		job: kiln.JobNow{ID: "cart", State: job.Working, Spec: true, Source: ".kiln/specs/cart.md", Open: true,
			Block: "block:1", Read: map[string]string{".kiln/specs/cart.md": "v1"},
			Live: rex.Status{State: rex.Working}}}
	d.repo = g
	d.shows(g)
	d.read()

	return d, g
}
