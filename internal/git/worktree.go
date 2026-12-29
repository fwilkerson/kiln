package git

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Worktree is a checkout of a repository in a folder of its own, which need not be there yet.
type Worktree struct {
	Dir  string
	repo *Repo
}

// HasFolder is whether a folder is in this repository, in whichever worktree. The folder may be gone, or in no
// repository. git names the repository of a folder once, since a folder stays in it.
func (r *Repo) HasFolder(ctx context.Context, dir string) bool {
	if dir == "" {
		return false
	}

	if ours, ok := r.homes.Load(dir); ok {
		return ours.(bool)
	}

	common, err := commonDir(ctx, dir)
	if err != nil {
		return false // for now, since the folder may become a worktree yet
	}

	r.homes.Store(dir, common == r.Dir)

	return common == r.Dir
}

// Worktree is the worktree in a folder, which is named from the top of the repository.
func (r *Repo) Worktree(folder string) Worktree {
	return Worktree{Dir: filepath.Join(r.Top, folder), repo: r}
}

// Branch is the branch that is checked out, or "" for none.
func (w Worktree) Branch(ctx context.Context) string {
	on, _ := git(ctx, w.Dir, "symbolic-ref", "--quiet", "HEAD")
	return on
}

// CheckOut makes the worktree on a branch, unless it is there. The branch starts at main's tip, unless it is there.
func (w Worktree) CheckOut(ctx context.Context, branch string) error {
	if w.Exists() {
		return nil
	}

	at := Main
	if _, err := git(ctx, w.repo.Top, "rev-parse", "--verify", "--quiet", branch); err == nil {
		at = branch // the worktree was deleted, and its branch was not
	}

	return w.make(ctx, at, "-B", strings.TrimPrefix(branch, branches))
}

// DeleteFile deletes a file, and commits that. why is the commit's message, to which it adds the command that prints
// what the file held. It returns the commit. Where that fails, the file is put back.
func (w Worktree) DeleteFile(ctx context.Context, file, why string) (string, error) {
	tip, err := w.Head(ctx)
	if err != nil {
		return "", err
	}

	if _, err = git(ctx, w.Dir, "--literal-pathspecs", "rm", "--quiet", "--", file); err != nil {
		return "", err
	}

	why += fmt.Sprintf("\n\nTo print what it held:\n\ngit show %.12s:%s", tip, file)
	// --no-verify, since the project's hooks check code, and this only deletes a file.
	if _, err = git(ctx, w.Dir, "commit", "--quiet", "--no-verify", "-m", why); err != nil {
		_, back := git(context.WithoutCancel(ctx), w.Dir,
			"--literal-pathspecs", "checkout", "--quiet", "HEAD", "--", file)

		return "", errors.Join(err, back)
	}

	return w.Head(ctx)
}

// Exists is whether the worktree is there. A folder without .git is none: git would take the checkout around it for
// one, which is the developer's.
func (w Worktree) Exists() bool {
	_, err := os.Stat(filepath.Join(w.Dir, ".git"))
	return err == nil
}

// Head is the ID of the commit that is checked out, on whatever branch.
func (w Worktree) Head(ctx context.Context) (string, error) {
	return git(ctx, w.Dir, "rev-parse", "HEAD")
}

// Heads are the commits that were checked out in the worktree, the last one first, as far as git still knows.
func (w Worktree) Heads(ctx context.Context) ([]string, error) {
	// The log of the worktree, and not of its branch, which may have another name by now.
	out, err := git(ctx, w.Dir, "log", "--walk-reflogs", "--format=%H", "HEAD")
	return strings.Fields(out), err
}

// Rebasing is whether a rebase is under way.
func (w Worktree) Rebasing(ctx context.Context) (bool, error) {
	for _, state := range []string{"rebase-merge", "rebase-apply"} {
		dir, err := git(ctx, w.Dir, "rev-parse", "--path-format=absolute", "--git-path", state)
		if err != nil {
			return false, err
		}

		if _, err := os.Stat(dir); err == nil {
			return true, nil
		}
	}

	return false, nil
}

// Remove deletes the worktree, or what is left of it, and has git forget it. It does not wait for another git.
func (w Worktree) Remove(ctx context.Context) error {
	if err := removeAll(w.Dir); err != nil {
		return err
	}

	list, err := gitNow(ctx, w.repo.Top, "worktree", "list", "--porcelain")
	if err != nil {
		return err
	}

	// git worktree prune would forget the developer's own worktrees too, where one is on a disk that is not there now.
	if slices.Contains(strings.Split(list, "\n"), "worktree "+w.Dir) {
		_, err = gitNow(ctx, w.repo.Top, "worktree", "remove", "--force", "--force", w.Dir)
	}

	return err
}

// Reset has the worktree hold what a commit does, on no branch, and makes it if need be. Files that git ignores stay,
// such as installed packages. A git that was killed may have left it so that git no longer works there. It then is made
// anew. Nobody else may be at work there.
func (w Worktree) Reset(ctx context.Context, commit string) error {
	if w.Exists() {
		// Nobody else works there, so a lock is one that a killed git left. Without the first command, the second
		// writes a file anew that only looks changed, and tools then take it for new.
		_, _ = gitNow(ctx, w.Dir, "update-index", "-q", "--refresh")

		_, err := gitNow(ctx, w.Dir, "checkout", "--quiet", "--force", "--detach", commit)
		if err == nil {
			_, err = gitNow(ctx, w.Dir, "clean", "-ffdq")
		}

		if err == nil || ctx.Err() != nil {
			return err
		}
	}

	return w.make(ctx, commit, "--detach")
}

// Uncommitted lists what is not committed there, as git status does, or is "". It leaves out what git ignores.
func (w Worktree) Uncommitted(ctx context.Context) (string, error) {
	// The developer's git may be set to hide new files.
	return git(ctx, w.Dir, "status", "--porcelain", "--untracked-files=normal")
}

// make makes the worktree at a commit, in place of what is left of it. Its parent folder is for worktrees alone: git is
// to ignore all that is in there, with no change to the project's own .gitignore.
func (w Worktree) make(ctx context.Context, at string, how ...string) error {
	if err := w.Remove(ctx); err != nil {
		return err
	}

	parent := filepath.Dir(w.Dir)
	if err := os.MkdirAll(parent, 0o755); err != nil {
		return err
	}

	if err := os.WriteFile(filepath.Join(parent, ".gitignore"), []byte("*\n"), 0o644); err != nil {
		return err
	}

	_, err := git(ctx, w.repo.Top, slices.Concat([]string{"worktree", "add", "--force"}, how, []string{w.Dir, at})...)

	return err
}

// removeAll deletes a folder, also where a program left one in it that cannot be written, such as Go's module cache.
func removeAll(dir string) error {
	if os.RemoveAll(dir) == nil {
		return nil
	}

	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, _ error) error {
		if d != nil && d.IsDir() {
			_ = os.Chmod(path, 0o700)
		}

		return nil
	})

	return os.RemoveAll(dir)
}
