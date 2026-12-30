package board

import (
	"flag"
	"fmt"
	"html"
	"image/color"
	"os"
	"strings"
	"testing"
	"time"

	"charm.land/lipgloss/v2"

	"github.com/fwilkerson/kiln/docs"
	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/kiln"
	"github.com/fwilkerson/kiln/internal/rex"
)

// TestPictureShowsTheBoard checks that the README's picture is what the board draws today.
func TestPictureShowsTheBoard(t *testing.T) {
	want := svg(sample(t).draw())
	if *update {
		if err := os.WriteFile(picture, []byte(want), 0o644); err != nil {
			t.Fatal(err)
		}

		return
	}

	if docs.Board != want {
		t.Error("docs/board.svg is not what the board draws: run go test ./internal/board -update, and look at it")
	}
}

const picture = "../../docs/board.svg"

var update = flag.Bool("update", false, "draw "+picture+" anew")

func hex(c color.Color) string {
	r, g, b, _ := c.RGBA()
	return fmt.Sprintf("#%02x%02x%02x", r>>8, g>>8, b>>8)
}

// sample is the board of a project where something of each kind goes on.
func sample(t *testing.T) model {
	t.Helper()

	at := time.Date(2026, 1, 2, 15, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) time.Time { return at.Add(-d) }
	asks := kiln.JobNow{Open: true, Live: rex.Status{State: rex.Blocked, Kind: "question",
		Says: "How much of an order may a refund return?"},
		ID: "refunds", State: job.Working, Spec: true, Started: ago(12 * time.Minute), USD: 3.4}
	ready := kiln.JobNow{Open: true,
		ID: "guest-checkout", State: job.Ready, Spec: true, Started: ago(3 * time.Hour), USD: 14.85,
		Note: "Changes `billing/tax.go`, which you want to see first."}
	works := kiln.JobNow{Open: true, Live: rex.Status{State: rex.Working, Steps: []string{"go test ./..."}},
		ID: "bugs-last-page-is-lost", State: job.Working, Started: ago(4 * time.Minute), USD: 0.92}

	now := kiln.Now{At: at, Name: "shop", Tip: "4be19c0 fix: round tax once",
		Jobs: []kiln.JobNow{asks, ready, works}, Specs: []string{"gift-cards"}}

	for _, m := range []struct {
		name, note string
		every      time.Duration
		// looks holds a letter for each look: h for one that found nothing, and f for one that found work.
		looks string
	}{
		{"bugs", "bugs/last-page-is-lost.md", time.Hour, "hhhfhhhhhfhf"},
		{"deps", "", 24 * time.Hour, "hhfhhhh"},
		{"flaky-go", "", 20 * time.Hour, "hhhhfhh"},
	} {
		var last string
		for _, l := range m.looks {
			last = map[rune]string{'h': book.Healthy, 'f': book.Found}[l]
			now.Log = append(now.Log, book.Event{What: last, From: m.name})
		}

		now.Monitors = append(now.Monitors, kiln.MonitorNow{Name: m.name, Every: m.every,
			Last: book.Watch{What: last, Note: m.note}, On: true, Next: at.Add(m.every / 2)})
	}

	for i, seconds := range []float64{21, 22, 22, 24, 23, 26, 19, 20} {
		now.Log = append(now.Log, book.Event{At: ago(time.Duration(90-i) * time.Hour), What: book.Passed,
			Seconds: seconds})
	}

	now.Log = append(now.Log,
		book.Event{At: ago(26 * time.Hour), What: string(job.Landed), Job: "deps", JobTotalUSD: 1.27,
			Reports: []string{"Two modules and one action are at their new versions."}},
		book.Event{At: ago(5 * time.Hour), What: string(job.Landed), Job: "bugs-tax-is-rounded-twice", JobTotalUSD: 2.61,
			Reports: []string{"Tax is rounded once, on the order's total."}})

	m := newModel(t.Context(), nil)
	m.w, m.h = 100, 40
	next, _ := m.showLook(looked{now: now})
	m = next.(model)
	m.shown.of, m.shown.screen = m.rows[0], true
	m.shown.text = m.you.Render(" ☐ Refunds ") + "\n\n" +
		m.bold.Render("How much of an order may a refund return?") + "\n\n" +
		m.you.Render("❯ 1. What was paid, less earlier refunds") + "\n" +
		m.dim.Render("     A second refund returns only what is left.") + "\n" +
		"  2. What was paid, once\n" +
		m.dim.Render("     An order that had a refund takes no other.") + "\n" +
		"  3. Type something.\n\n" + m.dim.Render("Enter to select · ↑/↓ to navigate · Esc to cancel")

	return m
}

// svg draws a terminal's text with its colors. Each word has its own place and width, so columns line up in any font.
func svg(text string) string {
	const cellW, cellH, pad = 8.4, 19, 16

	w, h := lipgloss.Width(text), lipgloss.Height(text)
	cells := lipgloss.NewCanvas(w, h).Compose(lipgloss.NewLayer(text))

	var b strings.Builder

	width, height := float64(w)*cellW+2*pad, h*cellH+2*pad
	fmt.Fprintf(&b, `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 %.0f %d" role="img" aria-label="The board">
<!-- go test ./internal/board -update draws this file. -->
<rect width="100%%" height="100%%" rx="10" fill="#0d1117"/>
<g font-family="ui-monospace, Menlo, Consolas, monospace" font-size="14" fill="#e6edf3">
`, width, height)

	for y := range h {
		for x := 0; x < w; {
			style, start := cells.CellAt(x, y).Style, x
			for x < w && cells.CellAt(x, y).Style.Equal(&style) {
				x++
			}

			if style.Bg != nil {
				fmt.Fprintf(&b, "<rect x=\"%.1f\" y=\"%d\" width=\"%.1f\" height=\"%d\" fill=\"%s\"/>\n",
					pad+float64(start)*cellW, pad+y*cellH, float64(x-start)*cellW, cellH, hex(style.Bg))
			}

			look := ""
			if style.Fg != nil {
				look += fmt.Sprintf(` fill="%s"`, hex(style.Fg))
			}

			if style.Attrs&1 != 0 {
				look += ` font-weight="bold"`
			}

			for at := start; at < x; at++ {
				from := at

				var word strings.Builder
				for ; at < x && strings.TrimSpace(cells.CellAt(at, y).Content) != ""; at++ {
					word.WriteString(cells.CellAt(at, y).Content)
				}

				if at > from {
					fmt.Fprintf(&b, "<text x=\"%.1f\" y=\"%d\" textLength=\"%.1f\" lengthAdjust=\"spacingAndGlyphs\"",
						pad+float64(from)*cellW, pad+y*cellH+14, float64(at-from)*cellW)
					fmt.Fprintf(&b, "%s>%s</text>\n", look, html.EscapeString(word.String()))
				}
			}
		}
	}

	return b.String() + "</g>\n</svg>\n"
}
