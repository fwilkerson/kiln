package board

import (
	"cmp"
	"context"
	"fmt"
	"path"
	"runtime"
	"slices"
	"strings"
	"sync"

	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/fwilkerson/kiln/internal/delta"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/kiln"
	"github.com/fwilkerson/kiln/internal/plain"
)

// submodule is git's mode for one.
const submodule = "160000"

// diff is what the work of a row changes, drawn to fit into w columns.
type diff struct {
	files []diffFile
	w     int
	lines []string
	// places says for each of lines what it shows. Those of a line that was folded have the same place.
	places []place
	// stops are the lines at which n and N stop: the title of each file, and each hunk but the first below it.
	stops []int
	// trouble is why delta did not draw it, though git's settings name delta, or "".
	trouble string
}

// diffFile is one file of a diff. Its names hold signs for what a terminal would not show.
type diffFile struct {
	kiln.FileDiff

	at int // the line with its title
}

// place is a line of a file's diff before it was folded, and so the same in each width. The title is line 0.
type place struct{ file, line int }

// at is the file that a line is in.
func (d *diff) at(line int) int {
	next := slices.IndexFunc(d.files, func(f diffFile) bool { return f.at > line })
	if next < 0 {
		next = len(d.files)
	}

	return max(0, next-1)
}

// counts are the files, and the lines added and deleted in them.
func (d *diff) counts(t theme) string {
	added, deleted := 0, 0
	for _, f := range d.files {
		added, deleted = added+f.Added, deleted+f.Deleted
	}

	return t.dim.Render(counted(len(d.files), "file")) + " " + t.lineCounts(added, deleted)
}

// lineOf is the first line that shows a place, or the next one where the diff has no such place.
func (d *diff) lineOf(p place) int {
	at, _ := slices.BinarySearchFunc(d.places, p, func(a, b place) int {
		return cmp.Or(a.file-b.file, a.line-b.line)
	})

	return at
}

// became says what became of the file beside its lines, or is "".
func (f diffFile) became() string {
	var all []string

	switch {
	case f.OldMode == "":
		all = append(all, "new")
	case f.NewMode == "":
		all = append(all, "deleted")
	case f.Was != "":
		all = append(all, "renamed from "+f.Was)
	}

	is, was := cmp.Or(f.NewMode, f.OldMode), f.OldMode
	if is != was || f.NewMode == "" {
		switch {
		case is == "100755":
			all = append(all, "executable")
		case is == "100644" && was == "100755":
			all = append(all, "no longer executable")
		case is == "120000":
			all = append(all, "a symlink")
		case is == submodule:
			all = append(all, "a submodule")
		case was != "" && is != was:
			all = append(all, "a plain file, and was "+map[string]string{"120000": "a symlink",
				submodule: "a submodule"}[was])
		}
	}

	switch {
	case f.Binary:
		all = append(all, "binary")
	case f.Hunks == "" && (f.OldMode == "" || f.NewMode == ""):
		all = append(all, "empty")
	}

	if f.Waits {
		all = append(all, "you want to see it first")
	}

	return strings.Join(all, ", ")
}

// draw draws all of the file: its title, and the lines that changed. trouble is why delta did not draw them.
func (f diffFile) draw(ctx context.Context, by *delta.Delta, w int, t theme) (lines []delta.Line, trouble string) {
	title := []delta.Line{{Text: t.title(f, w)}}

	switch {
	case f.Hunks == "":
		return title, ""
	case by != nil && f.OldMode != submodule && f.NewMode != submodule: // delta cuts the IDs of a submodule's commits
		lines, err := by.Draw(ctx, f.Name, f.Hunks, w, t.dark)
		if err == nil {
			return append(title, lines...), ""
		}

		trouble = err.Error()
	}

	return append(title, t.hunks(f.Hunks)...), trouble
}

// diff reads what the work of the row changes, and draws it.
func (r row) diff(ctx context.Context, repo Repo, w int, t theme) (*diff, error) {
	var (
		d   kiln.Diff
		err error
	)

	if r.event != nil {
		d, err = repo.DiffOnMain(ctx, *r.event)
	} else {
		d, err = repo.Diff(ctx, r.job.Facts)
	}

	if err != nil {
		return nil, fmt.Errorf("there is no diff of %s: %w", r.name(), err)
	}

	if len(d.Files) == 0 {
		return nil, fmt.Errorf("there is no diff, since the work of %s comes to no change", r.name())
	}

	return drawDiff(ctx, d, w, t), nil
}

// noDiff says why a row has no diff to show, or is "" where it has one.
func (r row) noDiff() string {
	name := r.name()

	switch {
	case r.ready(), r.event != nil && r.event.What == string(job.Landed) && len(r.event.Commits) > 0:
		return ""
	case r.event != nil && r.event.What == string(job.Landed):
		return "there is no diff, since kiln's log names no commit with which " + name + " landed"
	case r.event != nil && r.event.What == string(job.Dropped):
		return "there is no diff, since " + name + " was dropped"
	case r.event != nil:
		return "there is no diff, since " + name + " landed nothing"
	case r.job != nil:
		return "there is no diff of " + name + " until its work waits for you, or landed"
	}

	return "there is no diff, since " + name + " is no job"
}

// hunks draws changed lines without delta.
func (t theme) hunks(hunks string) (lines []delta.Line) {
	for l := range strings.SplitSeq(untabbed(hunks), "\n") {
		style := t.same

		switch {
		case strings.HasPrefix(l, "+"):
			style = t.added
		case strings.HasPrefix(l, "-"):
			style = t.deleted
		case strings.HasPrefix(l, "@@"), strings.HasPrefix(l, "\\"):
			style = t.dim
		}

		lines = append(lines, delta.Line{Text: style.Render(l), Hunk: strings.HasPrefix(l, "@@")})
	}

	return lines
}

// lineCounts counts lines added and deleted.
func (t theme) lineCounts(added, deleted int) string {
	return t.good.Render(fmt.Sprintf("+%d", added)) + " " + t.bad.Render(fmt.Sprintf("−%d", deleted))
}

// title is the line above a file's changed lines.
func (t theme) title(f diffFile, w int) string {
	name, became := " "+f.Name, f.became()
	if became != "" {
		became = "  " + became
	}

	lines := ""
	if f.Added+f.Deleted > 0 {
		lines = fmt.Sprintf("  +%d −%d ", f.Added, f.Deleted)
	}

	gap := strings.Repeat(" ", max(0, w-ansi.StringWidth(name+became+lines)))

	return t.bar.Bold(true).Render(name) + t.bar.Render(became+gap+lines)
}

// drawDiff draws a diff in lines of at most w columns. The files that the work waits for come first, and those of a
// folder stand together.
func drawDiff(ctx context.Context, of kiln.Diff, w int, t theme) *diff {
	d := &diff{w: w}

	for _, f := range of.Files {
		f.Name, f.Was, f.Hunks = visibleName(f.Name), visibleName(f.Was), plain.Visible(f.Hunks)
		d.files = append(d.files, diffFile{FileDiff: f})
	}

	slices.SortStableFunc(d.files, func(a, b diffFile) int {
		if a.Waits != b.Waits {
			if a.Waits {
				return -1
			}

			return 1
		}

		return strings.Compare(path.Dir(a.Name), path.Dir(b.Name))
	})

	var (
		drawn   = make([][]delta.Line, len(d.files))
		trouble = make([]string, len(d.files))
		each    sync.WaitGroup
		turns   = make(chan struct{}, 4*runtime.NumCPU()) // work of a thousand files must not start as many processes
	)

	for i, f := range d.files {
		each.Go(func() {
			turns <- struct{}{}
			defer func() { <-turns }()

			drawn[i], trouble[i] = f.draw(ctx, of.Delta, w, t)
		})
	}

	each.Wait()

	d.trouble = oneLine(cmp.Or(trouble...))

	for i, lines := range drawn {
		if i > 0 {
			d.lines, d.places = append(d.lines, ""), append(d.places, place{i - 1, len(drawn[i-1])})
		}

		d.files[i].at = len(d.lines)
		d.stops = append(d.stops, len(d.lines))
		hunks := 0

		for k, l := range lines {
			if l.Hunk {
				if hunks++; hunks > 1 {
					d.stops = append(d.stops, len(d.lines))
				}
			}

			for _, part := range fold(l.Text, w, t.frame) {
				d.lines, d.places = append(d.lines, part), append(d.places, place{i, k})
			}
		}
	}

	return d
}

// fold breaks a line with colors into parts of w columns, at a space where there is one near the end. It drops none of
// what the line holds. What goes on stands below the text of the line, and not below its numbers.
func fold(line string, w int, edge lipgloss.Style) []string {
	const (
		near     = 24
		linkEnds = "\x1b]8;;\x1b\\"
	)

	// A cut is where the line may break: how much of the part comes before, and what is in force there.
	type cut struct {
		at, w        int
		colors, link string
	}

	var (
		all   []string
		part  strings.Builder
		now   cut  // the end of the part so far
		space cut  // after its last space
		set   bool // whether there is one
	)

	line = strings.ReplaceAll(line, "\t", "    ")
	in := hangs(line, w)

	finish := func(text string, at cut) {
		if at.link != "" {
			text += linkEnds
		}

		all = append(all, text+ansi.ResetStyle)
	}

	state := byte(0)

	for rest := line; rest != ""; {
		seq, width, n, next := ansi.DecodeSequence(rest, state, nil)
		state, rest = next, rest[n:]

		if width == 0 {
			switch erases := strings.TrimPrefix(seq, "\x1b["); {
			case erases == "K" || erases == "0K": // which fills the line up in the color behind the text
				part.WriteString(strings.Repeat(" ", max(0, w-now.w)))
				now.w = max(w, now.w)
			case seq == ansi.ResetStyle || seq == "\x1b[0m":
				now.colors = ""

				part.WriteString(seq)
			case strings.HasPrefix(seq, "\x1b[") && strings.HasSuffix(seq, "m"):
				now.colors += seq
				part.WriteString(seq)
			case strings.HasPrefix(seq, "\x1b]8;"):
				if now.link = seq; seq == linkEnds || seq == "\x1b]8;;\a" {
					now.link = ""
				}

				part.WriteString(seq)
			case !strings.HasPrefix(seq, "\x1b") && seq >= " ": // such as a mark on nothing
				part.WriteString(seq)
			}

			continue
		}

		if now.w+width > w {
			text, rests := part.String(), ""
			end := now

			if set && now.w-space.w < near {
				text, rests, end = text[:space.at], text[space.at:], space
			}

			finish(text, end)

			start := strings.Repeat(" ", in)
			if in > 1 {
				start = strings.Repeat(" ", in-1) + edge.Render("│")
			}

			part.Reset()
			part.WriteString(start + end.colors + end.link + rests)
			now.w, set = in+now.w-end.w, false
		}

		part.WriteString(seq)

		now.w += width

		if seq == " " && now.w > in {
			space, set = now, true
			space.at = part.Len()
		}
	}

	finish(part.String(), now)

	return all
}

// hangs is the column at which the text of a line begins: after the numbers that delta puts before it, or after the
// sign that git does. It leaves most of the w columns to the text.
func hangs(line string, w int) int {
	head := ansi.Strip(ansi.Truncate(line, min(24, w/3), ""))
	if before, _, numbered := strings.Cut(head, "│"); numbered {
		return ansi.StringWidth(before) + 1
	}

	return 1
}

// visibleName shows a file's name on one line, with a sign for each character that a terminal would not draw.
func visibleName(name string) string {
	return strings.NewReplacer("\n", "␊", "\t", "␉").Replace(plain.Visible(name))
}
