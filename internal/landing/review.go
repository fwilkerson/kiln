package landing

import (
	"context"
	"errors"
	"fmt"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/plain"
	"github.com/fwilkerson/kiln/internal/settings"
)

// RanSkill notes that a job's session ran a skill, in the background where it names a task. Where that is the project's
// review, it covers the session's work, and its repairs after that.
func (w *Way) RanSkill(ctx context.Context, id, skill, task string) error {
	j, err := w.book.Job(id)
	if err != nil {
		return err
	}

	review, err := w.reviewCoverage(ctx, &j, skill)
	if err != nil {
		return err
	}

	return w.book.Update(ctx, func(b *book.Book) error {
		j, err := b.Job(id)
		if err == nil {
			j.RanSkill(task, review)
		}

		return err
	})
}

// Told notes that a job's session was told something, by a person or by kiln. What a person asks for ends the landing,
// and needs a new review.
func (w *Way) Told(ctx context.Context, id string, person bool) error {
	j, err := w.book.Job(id)
	if err != nil {
		return err
	}

	work, err := w.worktree(id).Head(ctx)
	if err != nil {
		return err
	}

	unknown := w.noteFoundVersions(ctx, &j) // the words count all the same

	return errors.Join(unknown, w.book.Update(ctx, func(b *book.Book) error {
		j, err := b.Job(id)
		if err == nil {
			j.Told(person, work)
		}

		return err
	}))
}

// TooEarly says why the review that a job owes cannot start yet, or is "" for each other skill. The review would miss
// what is not committed. A job whose work landed owes none until its session does more.
func (w *Way) TooEarly(ctx context.Context, id, skill string) (why string, err error) {
	j, err := w.book.Job(id)
	if err != nil {
		return "", err
	}

	c, m, err := w.rules(ctx, &j)
	if !c.IsReview(skill) {
		return "", err
	}

	if err == nil && !j.OwesReview(asksReview(c, m, &j)) {
		return "", nil
	}

	var (
		ahead string
		v     job.Verdict
	)
	if err == nil {
		ahead, v, err = w.committed(ctx, &j)
	}

	switch {
	case err != nil:
		return plain.ErrorNote("kiln could not look at your work", err), nil // an error would let the review run
	case v.Tell == "" && ahead == "" && j.Landed == "":
		return "Your branch holds no commit that main lacks.", nil
	}

	return v.Tell, nil
}

// reviewCoverage is what a run of a skill covers of a job's work, or nil where it is no review of that, or where main
// lacks none of the work. For a review, it first notes the versions of specs and reports that the session found, in the
// book and in j, since those call for a new one.
//
// Where the session was asked for more since the last review, and has changed nothing for that yet, this review covers
// only the work so far. What follows needs another.
func (w *Way) reviewCoverage(ctx context.Context, j *job.Facts, skill string) (*job.Review, error) {
	c, err := settings.ReadConfig(ctx, w.git)
	if err != nil || !c.IsReview(skill) {
		return nil, err
	}

	if lacks, err := w.mainLacks(ctx, j, job.Branch(j.ID)); err != nil || !lacks {
		return nil, err
	}

	work, err := w.worktree(j.ID).Head(ctx)
	if err != nil {
		return nil, err
	}

	if err := w.noteFoundVersions(ctx, j); err != nil {
		return nil, err
	}

	if j.Reviewed == nil || j.Reviewed.Until == "" {
		return new(job.Review), nil
	}

	changed, err := w.hasChangedSince(ctx, work, j.Reviewed.Until)
	if err != nil || changed {
		return new(job.Review), err
	}

	return &job.Review{Until: work}, nil
}

// unreviewedPart names the part of a job's work up to a commit that still needs the project's review, or is "".
func (w *Way) unreviewedPart(
	ctx context.Context, c settings.Config, m settings.Monitor, j *job.Facts, work string,
) (string, error) {
	switch {
	case !j.OwesReview(asksReview(c, m, j)):
		return "", nil
	case j.Reviewed == nil:
		return "the work", nil
	}

	changed, err := w.hasChangedSince(ctx, work, j.Reviewed.Until)
	if err != nil || !changed {
		return "", err
	}

	return fmt.Sprintf("what was asked for and done after %.12s", j.Reviewed.Until), nil
}

// asksReview is whether the project asks for a review of a job's work.
func asksReview(c settings.Config, m settings.Monitor, j *job.Facts) bool {
	return c.Review != "" && (j.Spec || m.Review)
}
