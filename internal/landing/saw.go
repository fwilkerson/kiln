package landing

import (
	"cmp"
	"context"
	"path"
	"slices"

	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/settings"
)

// saw is what kiln knows by itself of the work of a job that last passed. merged is whether the developer merged it
// themselves. No work is kept from landing because git cannot tell some of this, so that is left out.
func (w *Way) saw(ctx context.Context, j *job.Facts, merged bool) *job.Saw {
	saw := &job.Saw{Base: j.Base, GateSeconds: j.GateSeconds, Merged: merged}

	var ran []job.ReviewStart
	for _, review := range j.Reviews {
		ran = append(ran, review.ReviewStart)
	}

	slices.SortFunc(ran, func(a, b job.ReviewStart) int { return a.At.Compare(b.At) })

	for _, start := range ran {
		later, err := w.git.CountAfter(ctx, start.Head, j.Work, j.Base)
		if err != nil {
			later = -1
		}

		saw.Reviews = append(saw.Reviews, job.RanReview{Review: start.Review, Later: later})
	}

	commits, err := w.git.Commits(ctx, j.Base, j.Moved)
	if err != nil {
		return saw
	}

	stat, err := w.git.Stat(ctx, j.Base, j.Moved)
	if err != nil {
		return saw
	}

	saw.Commits, saw.Files, saw.Range = len(commits), len(stat), j.Base+".."+j.Moved
	if merged {
		saw.Range = j.Base + "..." + j.Work // main never got the commits that passed
	}

	lines := map[string]int{}

	for file, changed := range stat {
		saw.Added += changed.Added
		saw.Deleted += changed.Deleted
		lines[path.Dir(file)] += changed.Added + changed.Deleted
	}

	for folder := range lines {
		saw.Folders = append(saw.Folders, folder)
	}

	last := func(folder string) int {
		if settings.Under(folder, settings.Specs) || settings.Under(folder, settings.Reports) {
			return 1
		}

		return 0
	}

	slices.SortFunc(saw.Folders, func(a, b string) int {
		return cmp.Or(last(a)-last(b), lines[b]-lines[a], cmp.Compare(a, b))
	})

	return saw
}
