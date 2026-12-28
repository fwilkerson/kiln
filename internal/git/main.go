package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"golang.org/x/sys/unix"
)

// ErrOffMain is why [Repo.CommitFile] commits nothing.
var ErrOffMain = errors.New("the main checkout is not on main")

// Refusal is why git does not move main, such as for a change in its checkout that is not committed.
type Refusal struct {
	// Dir is the checkout that holds main, or Top where none does.
	Dir string
	Why error
}

// CommitFile commits a file to main as the main checkout holds it, unless main holds that. It commits nothing else that
// is staged. Where another branch is checked out, it fails with [ErrOffMain].
//
// A commit hook may fix the file, and refuse the commit for that alone. What it fixed is then committed, in one more
// try: a hook could go on for ever.
func (r *Repo) CommitFile(ctx context.Context, file, message string) error {
	full := filepath.Join(r.Top, file)
	uncommitted := func() (string, error) {
		return gitNow(ctx, r.Top, "status", "--porcelain", "--untracked-files=all", "--", file)
	}

	// commit commits the file. fixed is whether a hook refused that, and changed the file.
	commit := func() (fixed bool, err error) {
		was, err := os.ReadFile(full)
		if err != nil {
			return false, err
		}

		if _, err := gitNow(ctx, r.Top, "add", "--", file); err != nil {
			return false, err
		}

		// The status also told of a file whose staged version alone differed, and a hook may undo the change.
		if change, err := uncommitted(); err != nil || change == "" {
			return false, err
		}

		// The path leaves out what else the developer has staged.
		_, err = gitNow(ctx, r.Top, "commit", "--quiet", "-m", message, "--", file)
		if err != nil {
			is, gone := os.ReadFile(full)
			return gone == nil && !bytes.Equal(is, was), err
		}

		// A fix that the hook staged is in the commit, and not in the index that git goes back to.
		_, err = gitNow(ctx, r.Top, "reset", "--quiet", "--", file)

		return false, err
	}

	// Between two tries, the developer's own git may check out another branch.
	return Patiently(ctx, func() error {
		if change, err := uncommitted(); err != nil || change == "" {
			return err
		}

		if !r.onMain(ctx) {
			return ErrOffMain
		}

		fixed, err := commit()
		if fixed {
			_, err = commit()
		}

		return err
	})
}

// MainFile returns a file at main's tip, without its last line break.
func (r *Repo) MainFile(ctx context.Context, path string) (string, error) {
	_, text, err := r.object(ctx, Main+":"+path)
	return strings.TrimSuffix(string(text), "\n"), err
}

// MainFiles names the files and folders in a folder at main's tip. There are none where main lacks the folder.
func (r *Repo) MainFiles(ctx context.Context, dir string) ([]string, error) {
	id, tree, err := r.object(ctx, Main+":"+dir)
	if errors.Is(err, ErrMissing) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}

	// An entry is a mode, a space, a name, a zero byte, and an ID in half as many bytes as it has digits.
	var files []string

	for len(tree) > 0 {
		entry, rest, _ := bytes.Cut(tree, []byte{0})
		_, name, _ := strings.Cut(string(entry), " ")
		files = append(files, path.Join(dir, name))
		tree = rest[min(len(id)/2, len(rest)):]
	}

	return files, nil
}

// MainHolds is whether main's tip holds a file or a folder.
func (r *Repo) MainHolds(ctx context.Context, path string) (bool, error) {
	_, _, err := r.object(ctx, Main+":"+path)
	if errors.Is(err, ErrMissing) {
		return false, nil
	}

	return err == nil, err
}

// MainLacks names the files at or below some paths that the main checkout changed, where main lacks that change. It may
// be uncommitted, or committed on another branch that is checked out, or in a file that git ignores. It opens only the
// files that count, as others there may not be readable. While nothing changed, the answer is the last one, since a new
// one takes several processes.
func (r *Repo) MainLacks(ctx context.Context, counts func(file string) bool, paths ...string) ([]string, error) {
	last := &r.lacks
	last.Lock()
	defer last.Unlock()

	state, err := r.checkoutState(ctx, paths)
	if err != nil || state == last.state {
		return last.files, err
	}

	files, err := r.findLacking(ctx, counts, paths)
	if err == nil {
		last.state, last.files = state, files
	}

	return files, err
}

// MainTip is the ID of main's last commit.
func (r *Repo) MainTip(ctx context.Context) (string, error) {
	id, _, err := r.object(ctx, Main)
	return id, err
}

// MoveMain has main take the commits up to head, and its checkout too, if it has one. It does not where main holds a
// commit that head lacks. refused says why main cannot move for another reason.
func (r *Repo) MoveMain(ctx context.Context, head string) (moved bool, refused *Refusal, err error) {
	var dir string

	failed := Patiently(ctx, func() (err error) {
		dir, err = r.fastForwardMain(ctx, head)
		return err
	})
	if failed == nil {
		return true, nil, nil
	}

	if behind, err := git(ctx, r.Top, "rev-list", "-1", head+".."+Main); err != nil || behind != "" {
		return false, nil, err
	}

	return false, &Refusal{Dir: dir, Why: failed}, nil
}

// Uncommitted names the files at or below a folder of which [Repo.CommitFile] has something to commit, also those that
// are deleted. [ErrOffMain] beside them is what it would fail with.
func (r *Repo) Uncommitted(ctx context.Context, dir string) ([]string, error) {
	files, err := list(ctx, r.Top, []string{"status", "--porcelain", "--no-renames", "--untracked-files=all"}, dir)
	for i, entry := range files {
		files[i] = entry[len("?? "):]
	}

	if err == nil && !r.onMain(ctx) {
		err = ErrOffMain
	}

	return files, err
}

// lacks holds the last answer of [Repo.MainLacks], and the state of the checkout that it was for.
type lacks struct {
	sync.Mutex

	state string
	files []string
}

// checkoutState returns a text that changes whenever the answer of [Repo.MainLacks] may change. It holds the commits of
// main and of HEAD, and the size and time of git's index and of each file at or below the paths.
func (r *Repo) checkoutState(ctx context.Context, paths []string) (string, error) {
	var at strings.Builder

	fmt.Fprintf(&at, "%q\n", paths)

	for _, name := range []string{Main, "HEAD"} {
		id, _, err := r.object(ctx, name)
		if err != nil && !errors.Is(err, ErrMissing) { // a new branch has no commit yet
			return "", err
		}

		fmt.Fprintln(&at, id)
	}

	add := func(file string, _ fs.DirEntry, _ error) error {
		// A folder changes with what is in it. A file that is gone is no longer among those here.
		if is, err := os.Stat(file); err == nil && !is.IsDir() {
			fmt.Fprintln(&at, file, is.Mode(), is.Size(), is.ModTime().UnixNano())
		}

		return nil
	}

	for _, place := range append([]string{".git/index"}, paths...) {
		_ = filepath.WalkDir(filepath.Join(r.Top, place), add) // which add never ends
	}

	return at.String(), nil
}

// fastForwardMain moves main to the commit head once, in the checkout dir that holds main, or else in none. git refuses
// where main holds a commit that head lacks.
func (r *Repo) fastForwardMain(ctx context.Context, head string) (dir string, err error) {
	list, err := gitNow(ctx, r.Top, "worktree", "list", "--porcelain")
	if err != nil {
		return r.Top, err
	}

	args, dir := []string{"fetch", "--quiet", ".", head + ":" + Main}, r.Top
	for tree := range strings.SplitSeq(list, "\n\n") {
		if lines := strings.Split(tree, "\n"); slices.Contains(lines, "branch "+Main) {
			dir = strings.TrimPrefix(lines[0], "worktree ")
			// By default, git writes over a file that it ignores.
			args = []string{"merge", "--quiet", "--ff-only", "--no-autostash", "--no-overwrite-ignore", head}
		}
	}

	// A merge that is cut off leaves half of its files behind. In a group of its own, it outlives what ends kiln's.
	cmd := command(context.WithoutCancel(ctx), dir, args...)
	cmd.SysProcAttr = &unix.SysProcAttr{Setpgid: true}
	_, err = run(cmd)

	return dir, err
}

// findLacking names the files that the main checkout changed, committed or not, and whose change main does not have. It
// looks at or below the paths, and only at files that count.
func (r *Repo) findLacking(ctx context.Context, counts func(file string) bool, paths []string) ([]string, error) {
	entries, err := list(ctx, r.Top, []string{"status", "--porcelain", "--no-renames", "--untracked-files=all",
		"--ignored"}, paths...)
	if err != nil {
		return nil, err
	}

	var left, ahead []string

	for _, entry := range entries {
		if file := entry[len("?? "):]; counts(file) {
			left = append(left, file)
		}
	}

	// Where this fails, the branch shares nothing with main, or has no commit yet.
	if fork, err := r.Fork(ctx, Main, "HEAD"); err == nil {
		if ahead, err = r.Changed(ctx, fork, "HEAD", paths...); err != nil {
			return nil, err
		}
	}

	ahead = slices.DeleteFunc(ahead, func(file string) bool { return !counts(file) || slices.Contains(left, file) })
	if len(left)+len(ahead) == 0 {
		return nil, nil
	}

	held, err := r.Versions(ctx, Main, paths...)
	if err != nil {
		return nil, err
	}

	here := map[string]string{}
	if len(ahead) > 0 {
		if here, err = r.Versions(ctx, "HEAD", paths...); err != nil {
			return nil, err
		}
	}

	for _, file := range left {
		here[file] = "" // it is deleted, unless it is there
		if is, err := os.Stat(filepath.Join(r.Top, file)); err == nil && is.Mode().IsRegular() {
			if here[file], err = git(ctx, r.Top, "hash-object", "--", file); err != nil {
				return nil, err
			}
		}
	}

	return slices.DeleteFunc(slices.Concat(left, ahead), func(file string) bool {
		return blob(here[file]) == blob(held[file]) // main has the change too
	}), nil
}

// onMain is whether the main checkout is on main.
func (r *Repo) onMain(ctx context.Context) bool {
	on, err := gitNow(ctx, r.Top, "symbolic-ref", "--quiet", "HEAD")
	return err == nil && on == Main
}
