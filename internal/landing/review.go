package landing

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/plain"
	"github.com/fwilkerson/kiln/internal/settings"
)

// RanSkill notes that a job's session ran a skill, in the background where it names a task. Where that is a review
// that the project names, it covers the session's work, and its repairs after that.
func (w *Way) RanSkill(ctx context.Context, id, skill, task string) error {
	j, err := w.book.Job(id)
	if err != nil {
		return err
	}

	review, err := w.reviewCoverage(ctx, &j, skill)
	if err == nil && review != nil {
		// This counts only where [Way.ReviewBegins] noted no start.
		review.ReviewStart, err = w.startOfReview(ctx, id, skill)
	}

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

// ReviewBegins notes that a job's session is about to run a skill, with some arguments. A review sees only what is
// committed by then.
func (w *Way) ReviewBegins(ctx context.Context, id, skill, args string) error {
	c, err := settings.ReadConfig(ctx, w.git)

	at := slices.IndexFunc(c.Review, func(r settings.Review) bool { return r.Skill() == skill })
	if err != nil || at < 0 {
		return err
	}

	start, err := w.startOfReview(ctx, id, skill)
	if err != nil {
		return err
	}

	if asked := c.Review[at]; strings.HasPrefix(args+" ", asked.Args()+" ") {
		start.Review = strings.TrimPrefix(string(asked), "/")
	}

	return w.book.Update(ctx, func(b *book.Book) error {
		j, err := b.Job(id)
		if err == nil {
			j.ReviewBegins(skill, start)
		}

		return err
	})
}

// Told notes that a job's session was told something, by a person or by kiln. What a person asks for ends the landing,
// and needs each review anew.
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

// TooEarly says why a review that a job owes cannot start yet, or is "" for each other skill. The review would miss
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

	if err == nil && (len(reviewsAsked(c, m, &j)) == 0 || !j.OwesReview(skill)) {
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

// lackingReviews names each review that a job's work up to a commit still needs, and the part that it has to cover, in
// the project's order.
func (w *Way) lackingReviews(
	ctx context.Context, c settings.Config, m settings.Monitor, j *job.Facts, work string,
) (lacking []string, err error) {
	for _, review := range reviewsAsked(c, m, j) {
		last := j.Reviews[review.Skill()]

		switch {
		case !j.OwesReview(review.Skill()):
		case last == nil:
			lacking = append(lacking, fmt.Sprintf("`%s` on the work", review))
		default:
			changed, err := w.hasChangedSince(ctx, work, last.Until)
			if err != nil {
				return nil, err
			}

			if changed {
				lacking = append(lacking,
					fmt.Sprintf("`%s` on what was asked for and done after %.12s", review, last.Until))
			}
		}
	}

	return lacking, nil
}

// reviewCoverage is what a run of a skill covers of a job's work, or nil where it is no review of that, or where main
// lacks none of the work. For a review, it first notes the versions of specs and reports that the session found, in the
// book and in j, since those call for a new one.
//
// Where the session was asked for more since any of its reviews, and has changed nothing for that yet, this one covers
// only the work so far. What follows needs each of them again.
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

	// One that still runs in the background tells too.
	for _, last := range slices.Concat(slices.Collect(maps.Values(j.Reviews)), slices.Collect(maps.Values(j.Unheard))) {
		if last == nil || last.Until == "" {
			continue
		}

		if changed, err := w.hasChangedSince(ctx, work, last.Until); err != nil {
			return nil, err
		} else if !changed {
			return &job.Review{Skill: skill, Until: work}, nil
		}
	}

	return &job.Review{Skill: skill}, nil
}

// startOfReview is the start of a review by a skill that begins now, on the session's last commit.
func (w *Way) startOfReview(ctx context.Context, id, skill string) (job.ReviewStart, error) {
	head, err := w.worktree(id).Head(ctx)
	return job.ReviewStart{Review: skill, Head: head, At: time.Now()}, err
}

// reviewsAsked are the reviews that the project asks for of a job's work.
func reviewsAsked(c settings.Config, m settings.Monitor, j *job.Facts) []settings.Review {
	if j.Spec || m.Review {
		return c.Review
	}

	return nil
}
