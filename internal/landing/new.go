package landing

import (
	"context"
	"fmt"
	"slices"

	"github.com/fwilkerson/kiln/internal/git"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/settings"
)

// differs is whether two commits or trees differ in more than specs and reports, where a session only says something.
func (w *Way) differs(ctx context.Context, a, b string) (bool, error) {
	files, err := w.git.Changed(ctx, a, b)
	says := func(file string) bool {
		return settings.Under(file, settings.Specs) || settings.Under(file, settings.Reports)
	}

	return slices.ContainsFunc(files, func(file string) bool { return !says(file) }), err
}

// forkVersions names what each of some files held where the work up to a commit left main, which is the commit fork.
func (w *Way) forkVersions(ctx context.Context, work, main string, files []string) (fork string,
	was map[string]string, err error,
) {
	if fork, err = w.git.Fork(ctx, work, main); err != nil {
		return "", nil, err
	}

	was, err = w.git.Versions(ctx, fork, files...)

	return fork, was, err
}

// hasChangedSince is whether a session's work up to a commit differs from its work up to an earlier one, in more than
// specs and reports. It does not where the session only put that on a newer main.
func (w *Way) hasChangedSince(ctx context.Context, work, earlier string) (bool, error) {
	if work == earlier {
		return false, nil
	}

	fork, err := w.git.Fork(ctx, work, git.Main)
	if err != nil {
		return false, err
	}

	// A file in which the two conflict holds git's marks in that tree, so it differs from what the session made of it.
	tree, _, err := w.git.Merge(ctx, "", earlier, fork)
	if err != nil {
		return false, err
	}

	return w.differs(ctx, tree, work)
}

// mainLacks is whether main lacks some of the work up to a commit of the session. Once some of it landed, that is where
// the session changed something since. Its own commits are then still not the ones that main got.
func (w *Way) mainLacks(ctx context.Context, j *job.Facts, work string) (bool, error) {
	if j.Took == "" {
		ahead, err := w.git.Commits(ctx, git.Main, work)
		return len(ahead) > 0, err
	}

	if work == j.Took {
		return false, nil
	}

	from, err := w.startOfWork(ctx, j, work, git.Main)
	if err != nil {
		return false, err
	}

	same, err := w.git.SameFiles(ctx, from, work)

	return err == nil && !same, err
}

// rebaseCommand is the command by which a session puts its work on main. What landed of it already stays out of that.
func (w *Way) rebaseCommand(ctx context.Context, j *job.Facts, work string) string {
	if j.Took != "" && w.git.Within(ctx, j.Took, work) && !w.git.Within(ctx, j.Landed, work) {
		return fmt.Sprintf("git rebase --onto main %.12s", j.Took)
	}

	return "git rebase main"
}

// rewrites is whether a session changed the commits themselves of which some landed, as by git commit --amend. It did
// not where it started anew from an older main, and what landed must then stay there.
func (w *Way) rewrites(ctx context.Context, j *job.Facts, work string) (bool, error) {
	if !w.git.Within(ctx, j.Root, work) {
		return false, nil
	}

	if work != j.Root && w.git.Within(ctx, work, j.Took) {
		return true, nil // it dropped the last of them
	}

	fork, err := w.git.Fork(ctx, j.Took, work)
	if err != nil {
		return false, err
	}

	if !w.git.Within(ctx, fork, git.Main) {
		return true, nil // it still stands on a commit of its own that landed in another form
	}

	was, err := w.git.Authorship(ctx, fork, j.Took)
	if err != nil {
		return false, err
	}

	is, err := w.git.Authorship(ctx, fork, work)
	if err != nil {
		return false, err
	}

	if slices.ContainsFunc(is, func(who string) bool { return slices.Contains(was, who) }) {
		return true, nil
	}

	// All of it may be in a new commit. That holds some file as it landed.
	landed, err := w.git.Changed(ctx, fork, j.Took)
	if err != nil {
		return false, err
	}

	differs, err := w.git.Changed(ctx, j.Took, work)

	return slices.ContainsFunc(landed, func(file string) bool { return !slices.Contains(differs, file) }), err
}

// root is the job's Root once its work up to a commit landed on base. What the session adds to work that landed stands
// where that did, though main may have got the very commits of it.
func (w *Way) root(ctx context.Context, j *job.Facts, work, base string) string {
	fork, err := w.git.Fork(ctx, work, base)
	if err != nil || j.Took != "" && w.git.Within(ctx, fork, j.Took) {
		return j.Root
	}

	return fork
}

// settledBy is the job's Settled once main got its work up to a commit, which it has git keep. It is "" where that work
// took no Source from main, or where main holds one now.
func (w *Way) settledBy(ctx context.Context, j *job.Facts, work string) (string, error) {
	if j.Source == "" {
		return "", nil
	}

	for commit, holds := range map[string]bool{j.Base: true, work: false, git.Main: false} {
		if version, err := w.git.Version(ctx, commit, j.Source); err != nil || (version != "") != holds {
			return "", err
		}
	}

	by, err := w.git.Removal(ctx, git.Main, j.Source)
	if err != nil || by == "" {
		return "", err
	}

	return by, w.git.Keep(ctx, settledRef(j.ID), by)
}

// settledFiles names the files that go from main with a job's work: each report that the session deleted, and the spec
// that it built. from is what the work started from.
func (w *Way) settledFiles(ctx context.Context, j *job.Facts, from, work string) ([]string, error) {
	files, err := w.git.Deleted(ctx, from, work, settings.Reports)
	if j.Spec {
		files = append(files, j.Source)
	}

	return files, err
}

// startOfWork is what a session's work up to a commit started from, as a commit or a tree. All that changed from there
// is what main, or a commit of it, has yet to get. For a job of which nothing landed, that is where its branch left
// main.
//
// A landing leaves the session's branch as it is. So what landed stands there in the session's own commits, and main
// may have lost it again since. It is no part of what is new.
func (w *Way) startOfWork(ctx context.Context, j *job.Facts, work, main string) (string, error) {
	fork, err := w.git.Fork(ctx, work, main)
	if err != nil || j.Took == "" {
		return fork, err
	}

	if !w.git.Within(ctx, j.Took, work) {
		if w.git.Within(ctx, j.Landed, work) {
			return fork, nil // the session put its work on what landed
		}

		if rewrites, err := w.rewrites(ctx, j, work); err != nil || !rewrites {
			return fork, err
		}
	}

	// The session may have merged main since.
	tree, conflicts, err := w.git.Merge(ctx, "", j.Took, fork)
	if err != nil || len(conflicts) > 0 {
		return fork, err
	}

	return tree, nil
}
