package board

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/claude/claudetest"
	"github.com/fwilkerson/kiln/internal/fixture"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/kiln"
)

// TestADiffComesBackAtAnotherWidth checks that a person goes on reading at the same line once the window has another
// size, though its lines fold elsewhere.
func TestADiffComesBackAtAnotherWidth(t *testing.T) {
	t.Parallel()
	d := reads(t, 5)
	d.open("e")
	d.press("enter")

	for range 30 {
		d.press("j")
	}

	at := d.shown.diff.places[d.from]

	for _, w := range []int{60, 100} {
		next, read := d.Update(tea.WindowSizeMsg{Width: w, Height: 24})
		if read == nil {
			t.Fatalf("nothing draws the diff in %d columns", w)
		}

		next, _ = next.Update(read())
		if d.model = next.(model); d.shown.diff.w != w-1 || d.shown.diff.places[d.from] != at {
			t.Errorf("in %d columns, the diff stands at %v, want %v", w, d.shown.diff.places[d.from], at)
		}
	}
}

// TestALandedDiffHoldsOnlyItsJob checks that the diff of a job which landed twice holds what its session did, and
// neither the work that came between nor the spec that kiln deleted.
func TestALandedDiffHoldsOnlyItsJob(t *testing.T) {
	t.Parallel()
	s := build(t)
	far := strings.Repeat("// far\n", 9)
	s.commit("feat: list carts", map[string]string{"cart.go": "package cart\n" + far})
	s.turn()
	s.change("feat: greet", map[string]string{"cart.go": "package cart\n" + far + "// greets\n", "greet.go": "package cart\n"})
	s.hook(claudetest.Prompted("Also wrap gifts."))
	s.in(s.tree(), "rebase", "--quiet", "main")
	s.commit("feat: wrap gifts", map[string]string{"cart.go": "package cart // wraps\n" + far + "// greets\n",
		"gift.go": "package cart\n"})
	s.turn()
	s.look()

	for s.selectedName() != s.job {
		s.press("down")
	}

	s.press("e")

	var names []string
	for _, f := range s.shown.diff.files {
		names = append(names, f.Name)
	}

	if got := strings.Join(names, " "); got != "cart.go gift.go" {
		t.Errorf("the diff holds %s, want cart.go and gift.go, once each", got)
	}

	if text := s.wholeDiff(); strings.Contains(text, "greets") || !strings.Contains(text, "wraps") {
		t.Errorf("the diff holds the work of another job, or lacks a part of its own:\n%s", text)
	}
}

// TestBatsKeysScrollEachText checks that d, u, f, space and b move each text by half a page or a page, and do nothing
// else.
func TestBatsKeysScrollEachText(t *testing.T) {
	t.Parallel()

	for name, open := range map[string][]string{"the report": nil, "the help": {"?"}, "the diff": {"e", "enter"},
		"the spec": {"s"}} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := reads(t, 20)

			for _, key := range open {
				d.open(key)
			}

			sheet, help := d.sheet, d.help
			_, _, page := d.scrolled()

			for _, step := range []struct {
				key  string
				want int
			}{{"d", page / 2}, {"u", 0}, {"f", page}, {"b", 0}, {"space", page}, {"b", 0}} {
				d.press(step.key)

				if _, from, _ := d.scrolled(); from != step.want || d.sheet != sheet || d.help != help {
					t.Errorf("after %s, the text starts at line %d, want %d, or another one is shown", step.key, from,
						step.want)
				}
			}
		})
	}
}

// TestDeltaDrawsADiff checks that the diff has the lines of the pager that git's settings name, and where n stops in
// them. Where that one fails, the diff is there all the same, and says so. A script stands in for delta.
func TestDeltaDrawsADiff(t *testing.T) {
	t.Parallel()
	s := build(t)
	s.change("style: leave room", map[string]string{"room.go": "package shop\n" + strings.Repeat("\n", 20)})
	s.in(s.tree(), "rebase", "--quiet", "main")
	s.commit("feat: tax", map[string]string{"billing/tax.go": tax("7"),
		"room.go": "package shop // at the start\n" + strings.Repeat("\n", 20) + "// at the end\n"})
	s.turn()
	s.look()

	pager := filepath.Join(t.TempDir(), "delta")
	fixture.Write(t, pager, "#!/bin/sh\ncase $* in *--max-line-length=0*) sed '1,/^+++/d; s/^/| /' ;; *) exit 1 ;; esac\n")
	s.git("config", "core.pager", pager)
	s.press("e")

	if text := s.wholeDiff(); !strings.Contains(text, "| +const Rate = 7") || strings.Contains(text, string(rune(0xe000))) {
		t.Errorf("delta did not draw the diff, or it shows kiln's mark:\n%s", text)
	}

	for _, key := range []string{"j", "enter", "n"} {
		s.press(key)
	}

	if got := ansi.Strip(s.shown.diff.lines[s.from]); !strings.Contains(got, "@@ -19") {
		t.Errorf("n goes to %q, want the next change of the file", got)
	}

	s.press("esc")
	s.press("esc")

	if err := os.Remove(pager); err != nil {
		t.Fatal(err)
	}

	s.press("e")

	if text := s.wholeDiff(); !strings.Contains(text, "+const Rate = 7") || !strings.Contains(s.text(), "without your colors") {
		t.Errorf("without delta, the diff is missing, or does not say why it looks different:\n%s", s.text())
	}
}

// TestFilesArePickedInThePanel checks that the diff follows the file that is picked, by key, wheel or click, that return
// reads on there, and that q goes back to where the person was. Then q goes to the list, and never quits.
func TestFilesArePickedInThePanel(t *testing.T) {
	t.Parallel()
	d := reads(t, 20)
	d.open("e")

	if text := ansi.Strip(d.draw()); !strings.Contains(text, "Files 1 of 20") {
		t.Fatalf("the diff does not open with its files:\n%s", text)
	}

	at := func(file int, after string) {
		t.Helper()

		if want := d.shown.diff.files[file].at; d.from != want {
			t.Errorf("after %s, the diff starts at line %d, want %d, where file %d is", after, d.from, want, file)
		}
	}

	d.press("j")
	d.press("j")
	at(2, "j j")

	over := tea.Mouse{X: d.w - 10, Y: headRows + 4, Button: tea.MouseWheelDown}
	d.update(tea.MouseWheelMsg(over))
	at(3, "the wheel over the panel")

	over.Button = tea.MouseLeft
	d.update(tea.MouseClickMsg(over))
	at(2, "a click on the third file, below its folder")
	d.press("n")
	d.press("j")
	at(4, "n and j")

	for range 30 {
		d.press("j")
	}

	at(19, "going down to the last file")
	d.press("enter")
	at(19, "return")
	d.press("k")

	stood := d.from
	for _, key := range []string{"e", "k", "k", "q"} {
		d.press(key)
	}

	if d.from != stood || d.panel.open {
		t.Errorf("q leads to line %d, want %d, where the person was", d.from, stood)
	}

	if d.press("q"); d.sheet != reportSheet || d.selectedName() != "pay" {
		t.Error("the next q does not lead back to the row on the list")
	}

	if _, quit := d.Update(tea.KeyPressMsg(keyOf("esc"))); quit != nil {
		t.Error("esc on the list quits")
	}
}

// TestFoldDiffLineKeepsAllOfALine checks that a line of a diff loses nothing as it is broken, fits, and has its color and its
// link in each part.
func TestFoldDiffLineKeepsAllOfALine(t *testing.T) {
	t.Parallel()

	const (
		numbers = "  1 ⋮  1 │"
		green   = "\x1b[32m"
		link    = "\x1b]8;;goland://open\x1b\\"
	)

	for _, text := range []string{strings.Repeat("a word ", 40) + "end", strings.Repeat("x", 500), strings.Repeat("日本", 90)} {
		for _, w := range []int{30, 79} {
			whole := ""

			for i, part := range foldDiffLine(numbers+link+green+text+"\x1b[0K\x1b[0m", w, lipgloss.NewStyle()) {
				if ansi.StringWidth(part) > w {
					t.Errorf("%q takes more than %d columns", part, w)
				}

				if i > 0 && (!strings.Contains(part, green) || !strings.Contains(part, link)) {
					t.Errorf("%q lost its color or its link", part)
				}

				_, rest, _ := strings.Cut(ansi.Strip(part), "│")
				whole += rest
			}

			if strings.TrimRight(whole, " ") != text {
				t.Errorf("in %d columns, the line reads %q, want %q", w, whole, text)
			}
		}
	}
}

// TestNoDiffLeavesTheBoardAsItWas checks that e says why there is nothing to show, and changes nothing else.
func TestNoDiffLeavesTheBoardAsItWas(t *testing.T) {
	t.Parallel()

	for want, e := range map[string]book.Event{
		"since pay landed nothing":     {What: string(job.Done)},
		"git no longer has its commit": {What: string(job.Landed), Commits: []string{"abc"}},
	} {
		d := newDesk(t)
		d.repo = library{lost: true}
		e.Job, e.Note = "pay", strings.Repeat("A line.\n\n", 60)
		next, _ := d.showLook(looked{now: kiln.Now{Log: []book.Event{e}}})
		d.model = next.(model)
		d.read()
		d.press("d")

		before, _, _ := strings.Cut(d.draw(), d.foot())
		d.press("e")

		if d.sheet == diffSheet {
			d.read()
		}

		if after, _, _ := strings.Cut(d.draw(), d.foot()); after != before || !strings.Contains(d.foot(), want) {
			t.Errorf("e changes the board, or the foot does not say %q:\n%s", want, ansi.Strip(d.draw()))
		}
	}
}

// TestNothingInADiffIsHidden checks that the diff tells all that became of a file, and shows each character of it, where
// git, delta or a terminal would leave something out.
func TestNothingInADiffIsHidden(t *testing.T) {
	t.Parallel()
	s := build(t)

	sly := "sly\x1b[31m\n" + string(rune(0x200b)) + ".txt"
	s.put(s.tree(), map[string]string{"billing/tax.go": tax("7"), "run.sh": "#!/bin/sh\n", "logo.png": "\x89PNG\x00",
		"long.txt": strings.Repeat("word ", 1000) + "the end\n", sly: "a\x1b[2Jb\r\n"})
	fixture.Write(t, filepath.Join(s.tree(), "empty.txt"), "")

	if err := os.Chmod(filepath.Join(s.tree(), "billing/tax.go"), 0o644); err != nil {
		t.Fatal(err)
	}

	s.in(s.tree(), "mv", "internal/auth/session.go", "internal/auth/user.go")
	s.in(s.tree(), "add", "--all")
	s.in(s.tree(), "commit", "--quiet", "-m", "feat: much")
	s.turn()
	s.look()
	s.press("e")

	text := s.wholeDiff()
	for _, want := range []string{"logo.png  new, executable, binary", "empty.txt  new, executable, empty",
		"user.go  renamed from internal/auth/session.go", "billing/tax.go  no longer executable, you want to see it first",
		"sly␛[31m␊◌.txt", "a␛[2Jb␍", "the end"} {
		if !strings.Contains(text, want) {
			t.Errorf("the diff does not show %q:\n%s", want, text)
		}
	}

	if got := strings.Count(text, "word"); got != 1000 {
		t.Errorf("the diff shows %d words of the long line, want 1000", got)
	}
}

// TestSearchGoesFromMatchToMatch checks what the person finds in a diff as they type, that n and N go through it, and
// that they go through the changes once esc ended the search.
func TestSearchGoesFromMatchToMatch(t *testing.T) {
	t.Parallel()
	d := reads(t, 5)

	shows := func(want string) {
		t.Helper()

		if got := ansi.Strip(d.shown.diff.lines[d.from]); !strings.Contains(got, want) {
			t.Errorf("the diff starts at %q, want %q", got, want)
		}
	}

	d.open("e")

	for _, key := range []string{"enter", "/", "c", "a", "r", "t", " ", "n"} {
		d.press(key)
	}

	shows("Cart number 0")

	if text := d.draw(); !strings.Contains(text, d.found.Reverse(true).Render("Cart n")) {
		t.Errorf("the match is not marked:\n%q", text)
	}

	for _, step := range [][2]string{{"enter", "Cart number 0"}, {"n", "Cart number 1"}, {"n", "Cart number 2"},
		{"N", "Cart number 1"}, {"esc", "Cart number 1"}} {
		d.press(step[0])
		shows(step[1])
	}

	if d.sheet != diffSheet {
		t.Fatal("esc leaves the diff, and does not end the search first")
	}

	d.press("n")
	shows("pkg/file02.go")

	for _, key := range []string{"/", "C", "A"} {
		d.press(key)
	}

	if n := len(d.search.found.starts); n != 0 {
		t.Errorf("CA is found %d times, though the text has only Ca", n)
	}
}

// TestSearchGoesOnBehindTheHelp checks that a search stays one of the diff while the help is shown over it, also as the
// window changes, and that / starts one there, and none of the list.
func TestSearchGoesOnBehindTheHelp(t *testing.T) {
	t.Parallel()
	d := reads(t, 3)
	d.open("e")

	for _, key := range []string{"/", "C", "a", "r", "t", "enter", "?"} {
		d.press(key)
	}

	d.update(tea.WindowSizeMsg{Width: d.w, Height: d.h + 2})

	if n := len(d.search.found.starts); !d.help || n != 3 {
		t.Errorf("behind the help, the word is found %d times, want 3", n)
	}

	if d.press("/"); d.help || !d.search.typing || d.find.typing {
		t.Error("/ in the help does not search the diff")
	}
}

// TestSearchReachesOverABreak checks that words are found where the board broke the line between them.
func TestSearchReachesOverABreak(t *testing.T) {
	t.Parallel()
	d := reads(t, 1)
	d.open("s")

	for _, key := range append([]string{"/"}, strings.Split("sixth of the paragraph and seventh", "")...) {
		d.press(key)
	}

	if len(d.search.found.starts) != 1 || len(d.search.found.marks) != 2 {
		t.Errorf("the board finds the words %d times, on %d lines, want once on 2:\n%s", len(d.search.found.starts),
			len(d.search.found.marks), ansi.Strip(d.draw()))
	}
}

// TestWordsForASearchAreNoCommands checks that what a person types for a search does nothing else once the text went
// away under it, since the job works again or left the board.
func TestWordsForASearchAreNoCommands(t *testing.T) {
	t.Parallel()

	for name, now := range map[string]kiln.Now{
		"it works again": {Jobs: []kiln.JobNow{{ID: "pay", State: job.Working}}},
		"it left":        {Jobs: []kiln.JobNow{{ID: "cart", State: job.Ready}}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			d := reads(t, 3)
			d.open("e")
			d.press("/")
			d.press("p")
			d.update(looked{now: now})

			d.left = nil // and the person sees what took its place

			for _, key := range []string{"x", "y", "q"} {
				next, quit := d.Update(tea.KeyPressMsg(keyOf(key)))
				if d.model = next.(model); quit != nil || d.sure != nil {
					t.Errorf("%s does something, though the person types a word", key)
				}
			}

			if d.press("enter"); d.search.typing || d.sheet != reportSheet {
				t.Error("return does not give the keys back")
			}
		})
	}
}

// library is a repository with one diff and one spec, or one that lost its commits.
type library struct {
	Repo

	files int
	lost  bool
}

// open presses a key that opens a text, and has that arrive.
func (d *desk) open(key string) {
	d.press(key)
	d.read()
}

// update has the board take a message, and leaves what follows undone.
func (d *desk) update(msg tea.Msg) {
	next, _ := d.Update(msg)
	d.model = next.(model)
}

// Commits implements [Repo].
func (l library) Commits(context.Context, []string) (string, error) { return "abc", nil }

// Diff implements [Repo].
func (l library) Diff(context.Context, job.Facts) (d kiln.Diff, err error) {
	for i := range l.files {
		d.Files = append(d.Files, kiln.FileDiff{Name: fmt.Sprintf("pkg/file%02d.go", i), OldMode: "100644",
			NewMode: "100644", Added: 1, Hunks: fmt.Sprintf("@@ -1,3 +1,4 @@\n package pkg\n+// Cart number %d%s\n x\n y", i,
				strings.Repeat(" is long", 20))})
	}

	return d, nil
}

// DiffOnMain implements [Repo].
func (l library) DiffOnMain(context.Context, book.Event) (kiln.Diff, error) {
	return kiln.Diff{}, errors.New("git no longer has its commit abc")
}

// Source implements [Repo].
func (l library) Source(context.Context, job.Facts) (string, error) {
	return "The first of the paragraph and second of the paragraph and third of the paragraph and sixth of the " +
		"paragraph and seventh.\n\n" + strings.Repeat("Another one.\n\n", 60), nil
}

// selectedName is the name of the selected row.
func (m model) selectedName() string {
	r, _ := m.selected()
	return r.name()
}

// wholeDiff is all of the diff, with the lines whole that the board broke.
func (s *shop) wholeDiff() string {
	s.Helper()

	if s.shown.diff == nil {
		s.Fatalf("the board shows no diff:\n%s", s.text())
	}

	var text strings.Builder

	for i, l := range s.shown.diff.lines {
		l = ansi.Strip(l)
		if i > 0 && s.shown.diff.places[i] == s.shown.diff.places[i-1] {
			l = l[1:]
		} else {
			l = "\n" + l
		}

		text.WriteString(l)
	}

	return text.String()
}

// reads is a desk with work that waits, which changed some files and has a spec.
func reads(t *testing.T, files int) *desk {
	t.Helper()

	d := newDesk(t)
	d.w, d.h, d.repo = 100, 24, library{files: files}
	next, _ := d.showLook(looked{now: kiln.Now{Jobs: []kiln.JobNow{{ID: "pay", State: job.Ready, Spec: true, Source: "pay.md",
		Reports: []string{strings.Repeat("A line.\n\n", 60)}}}}})
	d.model = next.(model)
	d.read()

	return d
}
