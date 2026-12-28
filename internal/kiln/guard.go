package kiln

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"unicode"

	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/plain"
	"github.com/fwilkerson/kiln/internal/settings"
)

// Diff is what the work of a job that is [job.Ready] changes, with the files first that it waits for. It holds what the
// session did, and not what kiln deletes as it lands.
func (r *Repo) Diff(ctx context.Context, j job.Facts) (string, error) {
	c, m, err := r.rules(ctx, &j)
	if err != nil {
		return "", err
	}

	g, err := r.guard(ctx, c, m, &j)
	if err != nil {
		return "", err
	}

	text, err := r.git.Diff(ctx, j.Base, j.Moved, g.Files...)

	return printable(text), err
}

// Source returns the spec or the bug's report that a job is for, as its session last read it.
func (r *Repo) Source(ctx context.Context, j job.Facts) (string, error) {
	version := j.Read[j.Source]
	if version == "" {
		return "", fmt.Errorf("main did not hold %s as the session of %s began", j.Source, j.ID)
	}

	return r.git.Text(ctx, version)
}

// guard finds what waits for the developer in the work of a job that last passed. A build may change its own spec. What
// they accepted stays in it, also where the project or the monitor no longer asks for that.
func (r *Repo) guard(
	ctx context.Context, c settings.Config, m settings.Monitor, j *job.Facts,
) (g job.Change, err error) {
	files, err := r.git.Changed(ctx, j.Base, j.Moved)
	if err != nil {
		return g, err
	}

	var sensitive []string

	for _, commit := range []string{j.Base, j.Moved} { // the work may lay a symlink, and change what is behind it
		names, err := c.Sensitive(ctx, r.git, commit)
		if err != nil {
			return g, err
		}

		sensitive = append(sensitive, names...)
	}

	var (
		was   job.Change
		known []string
	)

	if j.Accepted != nil {
		was = *j.Accepted
		known = slices.Concat(was.Files, was.Gone)
	} else if j.Held != nil {
		known = j.Held.Gone
	}

	for _, file := range files {
		// A name can also lie below what changed, such as in a submodule.
		in := func(name string) bool { return settings.Under(file, name) || settings.Under(name, file) }
		if !(j.Spec && file == j.Source) && slices.ContainsFunc(sensitive, in) || slices.Contains(known, file) {
			g.Files = append(g.Files, file)
		}
	}

	g.All, g.Gone = m.Ask || was.All, without(known, g.Files)
	if len(files) == 0 {
		return g, nil
	}

	if g.Withdrawn, err = r.withdrawn(ctx, j, j.Base); err != nil || len(g.Files) == 0 && !g.All {
		return g, err
	}

	shown := g.Files
	if g.All {
		shown = nil // which is all of them
	}

	g.Sum, err = r.git.Fingerprint(ctx, j.Base, j.Moved, shown...)

	return g, err
}

// withdrawn names the spec or the report that a job is for, where a commit of main lacks it, and neither kiln nor work
// of the job took it from there. Else it is "".
func (r *Repo) withdrawn(ctx context.Context, j *job.Facts, commit string) (string, error) {
	if j.Source == "" {
		return "", nil
	}

	if there, err := r.git.Version(ctx, commit, j.Source); err != nil || there != "" {
		return "", err
	}

	by, err := r.git.Removal(ctx, commit, j.Source)
	if err != nil || by != "" && by == j.Settled {
		return "", err
	}

	return j.Source, nil
}

// workAccepted is whether the developer accepted the very work that is on its way to main. Then it lands once it
// passes, and need not look the same: on a newer main, other lines may stand around the change.
func (r *Repo) workAccepted(ctx context.Context, c settings.Config, m settings.Monitor, j *job.Facts) (bool, error) {
	if j.Accepted == nil || !j.LandsNow(j.Work) {
		return false, nil
	}

	g, err := r.guard(ctx, c, m, j)

	return j.Accepts(g), err
}

// printable shows each character that a terminal would act on, or not show, as a sign. A file could otherwise hide from
// the developer what it holds.
func printable(text string) string {
	return strings.Map(func(c rune) rune {
		switch {
		case c == '\n' || c == '\t':
			return c
		case c < ' ':
			return '␀' + c
		case c >= 0x7f && c < 0xa0:
			return '␡'
		case unicode.Is(unicode.Cf, c): // such as one that turns the direction of the text
			return '◌'
		}

		return c
	}, text)
}

// spans lists files in a note.
func spans(files []string) string {
	var list []string
	for _, file := range files {
		list = append(list, plain.Span(file))
	}

	return strings.Join(list, ", ")
}

// whyWaits says why the change in a job's work waits. accepted is whether the developer accepted it as it was before.
func whyWaits(g job.Change, accepted bool) string {
	list, gone := spans(g.Files), spans(g.Gone)
	if g.Withdrawn != "" {
		note := "Main no longer holds " + plain.Span(g.Withdrawn) + ", which this work is for. Drop the job, or " +
			"accept the work as it is."
		if list+gone != "" {
			// Also where they accepted the work, it waits for the lost file. The change may be the very one they
			// accepted, so the note must not call it another.
			note += " " + whyWaits(job.Change{Files: g.Files, Gone: g.Gone}, false)
		}

		return note
	}

	switch {
	case gone != "" && list != "":
		return "No longer changes " + gone + ", as the work that you accepted did. It changes " + list + "."
	case gone != "":
		return "No longer changes " + gone + ", as the work that you accepted did."
	case accepted && list != "":
		return "Changes " + list + ", and this change is another by now than the one you accepted."
	case accepted:
		return "This change is another by now than the one you accepted."
	case list != "":
		return "Changes " + list + ", which you want to see first."
	}

	return "Its monitor has you see all of its work first."
}

// without are the files that are not among others.
func without(files, others []string) []string {
	return slices.DeleteFunc(slices.Clone(files), func(file string) bool { return slices.Contains(others, file) })
}
