// Package git is all that kiln does with git. It speaks of commits, files, worktrees and main, and knows nothing of
// what kiln wants with them. How git is started, what it prints, and how it waits for another git stay in here.
//
// [Find] returns the repository of a folder. Its methods, by what one looks for:
//
//	main        MainTip, MainFile, MainFiles, MainHolds and MainLacks read it. CommitFile commits to it what its
//	            checkout holds, and Uncommitted names what that would be. MoveMain has it take commits that
//	            stand on it.
//	merges      Merge merges two commits, and Rebase puts commits on a newer main. Neither takes a checkout.
//	commits     Commits, CountAfter, Fork, Within, BranchTip, Authorship, Removal, GoneSince, Subject and Describe
//	            tell of them. Keep has git keep one, and Forget lets go of it, or of a branch. [ValidateName] is
//	            for the name of a new branch.
//	files       Version and Versions name what a commit holds of files, and Text returns that. Changed, Deleted,
//	            Stat, SameFiles, Diff and Fingerprint compare two commits, and DiffOf tells what some commits
//	            changed that need not stand on each other. Symlinks tells where links lead. Untracked names what
//	            the main checkout holds beside them.
//	worktrees   HasFolder is whether a folder is in one, and [Repo.Worktree] has the methods to make, read, change and
//	            remove one. [Clone] makes a repository of its own, for what must leave no trace in this one.
//
// A commit may be given by its ID or by a name such as [Main], and a branch by its full name, which no tag can stand in
// for. Where only files count, the tree that Merge returns does for a commit. Files are named from the top of the
// repository.
//
// [Repo.ToCommit] is a command for a person to run, and [Repo.Config] reads how they set up git.
//
// The board looks each second. So the methods for main that only read, and Subject, start no process, but for MainLacks
// after a change. All that may meet the lock of another git, such as a commit of the developer's, waits for that one,
// but for what says that it does not. [Patiently] is for a caller of those.
package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"

	"github.com/fwilkerson/kiln/internal/coprocess"
)

// Main names the last commit of main.
const Main = branches + "main"

// ErrMissing is the error for a file or a commit that is not there.
var ErrMissing = errors.New("missing")

// Repo is a git repository.
type Repo struct {
	// Top is the top folder of the main checkout, and Dir its .git, which all worktrees share.
	Top, Dir string

	// objects is a git that keeps running, and answers what an object holds.
	objects *coprocess.Program
	// homes holds for each folder in a repository whether it is in this one.
	homes sync.Map
	lacks lacks
}

// Authorship tells who wrote each commit up to one that another lacks, and when. git keeps that as it amends a commit
// or puts it elsewhere.
func (r *Repo) Authorship(ctx context.Context, lacks, to string) ([]string, error) {
	out, err := git(ctx, r.Top, "log", "--format=%at %ae", lacks+".."+to)
	if err != nil || out == "" {
		return nil, err
	}

	return strings.Split(out, "\n"), nil
}

// BranchTip is the ID of a branch's last commit.
func (r *Repo) BranchTip(ctx context.Context, branch string) (string, error) {
	return git(ctx, r.Top, "rev-parse", branch)
}

// Commits names the commits up to one that another lacks, the oldest first.
func (r *Repo) Commits(ctx context.Context, lacks, to string) ([]string, error) {
	out, err := git(ctx, r.Top, "rev-list", "--reverse", to, "^"+lacks)
	return strings.Fields(out), err
}

// Config returns those settings of git that are there, by their names in small letters. dir is the checkout that they
// are for.
func (r *Repo) Config(ctx context.Context, dir string, names ...string) (map[string]string, error) {
	out, err := git(ctx, dir, "config", "--null", "--list")
	if err != nil {
		return nil, err
	}

	is := map[string]string{}

	for entry := range strings.SplitSeq(out, "\x00") {
		name, value, ok := strings.Cut(entry, "\n")
		if !ok {
			value = "true" // as git takes a name that stands alone
		}

		if slices.Contains(names, name) {
			is[name] = value // the last one counts
		}
	}

	return is, nil
}

// CountAfter counts the commits in to that came after commit, and that base lacks. One that was only rebased since does
// not count. Merges count only where nothing else came after.
func (r *Repo) CountAfter(ctx context.Context, commit, to, base string) (int, error) {
	count := func(args ...string) (int, error) {
		out, err := git(ctx, r.Top, append([]string{"rev-list", "--count"}, args...)...)
		if err != nil {
			return 0, err
		}

		return strconv.Atoi(out)
	}

	n, err := count("--no-merges", "--cherry-pick", "--right-only", commit+"..."+to, "^"+base)
	if err != nil || n > 0 {
		return n, err
	}

	return count("--merges", commit+".."+to, "^"+base)
}

// Describe describes commits: the message of each, and the files it changed.
func (r *Repo) Describe(ctx context.Context, commits []string) (string, error) {
	return git(ctx, r.Top, append([]string{"show", "--stat", wholeModules, "--format=%h %s%n%n%b"}, commits...)...)
}

// Forget deletes branches, and names that [Repo.Keep] gave. One that is gone already is no error. It does not wait for
// another git.
func (r *Repo) Forget(ctx context.Context, names ...string) error {
	for _, name := range names {
		if _, err := gitNow(ctx, r.Top, "update-ref", "-d", name); err != nil {
			return err
		}
	}

	return nil
}

// Fork is the last commit that two others both came from.
func (r *Repo) Fork(ctx context.Context, a, b string) (string, error) {
	return git(ctx, r.Top, "merge-base", a, b)
}

// GoneSince is whether a file stayed away after the commit that deleted it, up to another commit. It is false where a
// commit in between brought the file back, even if it was deleted again, and where the history there lacks the
// deletion. A rebase gives a commit another ID, so the first one there with the same author, time and subject
// then counts.
func (r *Repo) GoneSince(ctx context.Context, deletion, commit, file string) (bool, error) {
	if deletion == "" {
		return false, nil
	}

	if !r.Within(ctx, deletion, commit) {
		var err error
		if deletion, err = r.findRebased(ctx, deletion, commit, file); err != nil || deletion == "" {
			return false, err
		}
	}

	// Only what stands on the deletion counts: a branch from before it still holds the file. -m compares a merge with
	// each of its parents, so that one which kept the file shows too.
	back, err := git(ctx, r.Top, "--literal-pathspecs", "log", "-m", "--full-history", "--ancestry-path",
		"--no-follow", "--no-renames", "--diff-filter=A", "--format=%H", deletion+".."+commit, "--", file)

	return err == nil && back == "", err
}

// HasCheckout is whether Top is a checkout that holds its .git. It is not in a submodule, or beside a bare repository.
func (r *Repo) HasCheckout(ctx context.Context) bool {
	about, err := git(ctx, r.Top, "rev-parse", "--path-format=absolute", "--git-common-dir", "--is-inside-work-tree")
	return err == nil && about == r.Dir+"\ntrue"
}

// Keep gives a commit a name under refs/. git deletes a commit that nothing leads to.
func (r *Repo) Keep(ctx context.Context, name, commit string) error {
	_, err := git(ctx, r.Top, "update-ref", name, commit)
	return err
}

// Removal is the ID of the commit which deleted a file, in the history up to a commit that lacks it. It is "" where the
// history there does not tell of the file. See [Repo.GoneSince].
func (r *Repo) Removal(ctx context.Context, commit, file string) (string, error) {
	return git(ctx, r.Top, "--literal-pathspecs", "rev-list", "-1", commit, "--", file)
}

// Subject is the first paragraph of a commit's message, on one line.
func (r *Repo) Subject(ctx context.Context, commit string) (string, error) {
	_, body, err := r.object(ctx, commit)
	// An empty line ends what git holds before the message.
	_, message, _ := strings.Cut(string(body), "\n\n")
	first, _, _ := strings.Cut(strings.TrimSpace(message), "\n\n")

	return strings.ReplaceAll(first, "\n", " "), err
}

// ToCommit is the command by which a person adds files to a commit, from whatever directory. It adds those too that the
// project has git ignore, as many do with .claude/.
func (r *Repo) ToCommit(files ...string) string {
	return "git -C '" + strings.ReplaceAll(r.Top, "'", `'\''`) + "' add --force " + strings.Join(files, " ")
}

// Within is whether a commit is another, or one before it. It is not where git knows no such commit.
func (r *Repo) Within(ctx context.Context, commit, of string) bool {
	if commit == "" {
		return false
	}

	_, err := git(ctx, r.Top, "merge-base", "--is-ancestor", commit, of)

	return err == nil
}

// Clone clones the repository that holds the folder from into a new temporary folder, and checks out the commit there
// that from has checked out. remove deletes the clone. The clone reads its objects from the original, so it needs that
// to stay, and writes nothing to it.
func Clone(ctx context.Context, from string) (dir string, remove func() error, err error) {
	commit, err := git(ctx, from, "rev-parse", "HEAD")
	if err != nil {
		return "", nil, err
	}

	source, err := commonDir(ctx, from)
	if err != nil {
		return "", nil, err
	}

	dir, err = os.MkdirTemp("", "kiln-clone-")
	if err != nil {
		return "", nil, err
	}

	// A folder for temporary files may be behind a symlink, as on macOS, and some tools know a folder only by its
	// own path.
	if real, err := filepath.EvalSymlinks(dir); err == nil {
		dir = real
	}

	remove = func() error { return removeAll(dir) }

	if _, err = git(ctx, dir, "clone", "--quiet", "--shared", "--no-checkout", source, "."); err == nil {
		_, err = git(ctx, dir, "checkout", "--quiet", "--detach", commit)
	}

	if err != nil {
		return "", nil, errors.Join(err, remove())
	}

	return dir, remove, nil
}

// Find finds the repository that holds a folder, which may be in one of its worktrees.
func Find(ctx context.Context, dir string) (*Repo, error) {
	common, err := commonDir(ctx, dir)
	if err != nil {
		return nil, err
	}

	r := &Repo{Top: filepath.Dir(common), Dir: common}
	r.objects = coprocess.New(func() *exec.Cmd {
		cmd := exec.Command("git", "cat-file", "--batch", "--follow-symlinks")
		cmd.Dir, cmd.Env = r.Top, environ()

		return cmd
	})

	return r, nil
}

// ValidateName says what is wrong with a name that is to end a branch's, as cart does in work/cart, or returns nil. git
// takes each name that passes there.
func ValidateName(name string) error {
	if !nameable.MatchString(name) || strings.HasSuffix(name, ".lock") {
		return errors.New("its name may hold only letters, digits, -, _ and single dots between them, " +
			"and not end in .lock")
	}

	return nil
}

// branches starts the full name of each branch.
const branches = "refs/heads/"

// nameable is stricter than git, whose rules for a branch have more exceptions than anyone recalls.
var nameable = regexp.MustCompile(`^[\pL\pM\pN_-]+(\.[\pL\pM\pN_-]+)*$`)

// findRebased returns the ID that a commit which changed a file has in the history up to another commit, where a rebase
// put it there. It is "" where that holds no such commit, or git no longer knows the old one.
func (r *Repo) findRebased(ctx context.Context, was, commit, file string) (string, error) {
	const authorship = "%at %ae %s"

	same, err := git(ctx, r.Top, "rev-list", "--no-walk", "--ignore-missing", "--no-commit-header",
		"--format="+authorship, was)
	if err != nil || same == "" {
		return "", err
	}

	out, err := git(ctx, r.Top, "--literal-pathspecs", "rev-list", "--reverse", "--full-history", "--no-commit-header",
		"--format=%H "+authorship, commit, "--", file)

	for line := range strings.SplitSeq(out, "\n") {
		if id, is, _ := strings.Cut(line, " "); is == same {
			return id, err
		}
	}

	return "", err
}

// object returns the ID of an object that git knows by a name, and what it holds. A path in a commit goes through the
// symlinks there. One that leads out of the repository, or nowhere, is missing.
func (r *Repo) object(ctx context.Context, name string) (id string, body []byte, err error) {
	head, body, err := r.objects.Ask(ctx, name)
	if errors.Is(err, coprocess.ErrMissing) {
		return "", nil, fmt.Errorf("%s: %w", name, ErrMissing)
	}

	id, _, found := strings.Cut(head, " ")
	if err == nil && !found { // git says in one word where the path leads instead
		return "", nil, fmt.Errorf("a symlink there leads out of the repository, or nowhere: %w", ErrMissing)
	}

	return id, body, err
}

// commonDir is the .git directory of the repository that holds dir. All worktrees of a repository share it.
func commonDir(ctx context.Context, dir string) (string, error) {
	return git(ctx, dir, "rev-parse", "--path-format=absolute", "--git-common-dir")
}
