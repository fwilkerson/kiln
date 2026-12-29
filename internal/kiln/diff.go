package kiln

import (
	"context"
	"slices"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/delta"
	"github.com/fwilkerson/kiln/internal/git"
	"github.com/fwilkerson/kiln/internal/job"
)

// Diff is what the work of a job changes, for a person to read.
type Diff struct {
	Files []FileDiff
	// Delta draws it, or is nil where git's pager is another program.
	Delta *delta.Delta
}

// FileDiff is what became of one file.
type FileDiff struct {
	git.FileDiff

	Waits bool // whether the work waits since it changes this file
}

// Diff is what the work of a job that is [job.Ready] changes. It holds what the session did, and not what kiln deletes
// as it lands.
func (r *Repo) Diff(ctx context.Context, j job.Facts) (Diff, error) {
	files, waitsFor, err := r.landing.Diff(ctx, j)
	if err != nil {
		return Diff{}, err
	}

	return r.diff(ctx, files, waitsFor, r.Tree(j.ID))
}

// DiffOnMain is what a job changed on main in all of its landings, of which landed is the last. No other job's work is
// in it.
func (r *Repo) DiffOnMain(ctx context.Context, landed book.Event) (Diff, error) {
	files, err := r.landing.DiffOnMain(ctx, landed)
	if err != nil {
		return Diff{}, err
	}

	return r.diff(ctx, files, nil, r.Top)
}

// diff makes a Diff of files. It marks those that the work waits for, and has delta draw them where git's settings for
// the checkout dir name it.
func (r *Repo) diff(ctx context.Context, files []git.FileDiff, waitsFor []string, dir string) (Diff, error) {
	settings, err := r.git.Config(ctx, dir, delta.Settings...)
	if err != nil {
		return Diff{}, err
	}

	d := Diff{Delta: delta.New(settings, dir)}

	for _, f := range files {
		waits := slices.Contains(waitsFor, f.Name) || f.Was != "" && slices.Contains(waitsFor, f.Was)
		d.Files = append(d.Files, FileDiff{FileDiff: f, Waits: waits})
	}

	return d, nil
}
