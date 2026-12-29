package landing

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/git"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/settings"
)

// Diff is what the work of a job that is [job.Ready] changes, and names the files among it that the work waits for. It
// holds what the session did, and not what kiln deletes as it lands.
func (w *Way) Diff(ctx context.Context, j job.Facts) (files []git.FileDiff, waitsFor []string, err error) {
	c, m, err := w.rules(ctx, &j)
	if err != nil {
		return nil, nil, err
	}

	g, err := w.changeToAccept(ctx, c, m, &j)
	if err != nil {
		return nil, nil, err
	}

	files, err = w.git.Diff(ctx, j.Base, j.Moved)

	return files, g.Files, err
}

// DiffOnMain is what a job changed on main, by the event of its last landing. It holds what the session did in all of
// its landings, and neither the work of other jobs between them nor what kiln deleted.
func (w *Way) DiffOnMain(ctx context.Context, landed book.Event) ([]git.FileDiff, error) {
	var its []string

	for _, commit := range landed.Commits {
		kilns, err := w.kilnDeletedSpec(ctx, commit, landed.From)
		if err != nil {
			return nil, err
		}

		if !kilns {
			its = append(its, commit)
		}
	}

	return w.git.DiffOf(ctx, its)
}

// kilnDeletedSpec is whether a commit is one in which kiln deleted a spec that was built, and nothing else.
func (w *Way) kilnDeletedSpec(ctx context.Context, commit, spec string) (bool, error) {
	why, err := w.git.Subject(ctx, commit)
	if errors.Is(err, git.ErrMissing) {
		return false, fmt.Errorf("git no longer has its commit %.7s", commit)
	}

	if err != nil || why != whyDeleteSpec(spec) && why != whyDeleteMerged {
		return false, err
	}

	source := []string{path.Join(settings.Specs, spec+".md")}

	deleted, err := w.git.Deleted(ctx, commit+"^", commit)
	if err != nil || !slices.Equal(deleted, source) {
		return false, err
	}

	changed, err := w.git.Changed(ctx, commit+"^", commit)

	return slices.Equal(changed, source), err
}
