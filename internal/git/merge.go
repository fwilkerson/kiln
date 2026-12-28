package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
	"strings"
)

// Merge is what git makes of two commits, with no checkout. from is what both came from, or "" where git is to find
// that. It returns the files that come of it as a tree. Where some of them conflict, it names those, and the tree holds
// git's marks in them.
func (r *Repo) Merge(ctx context.Context, from, ours, theirs string) (tree string, conflicts []string, err error) {
	args := []string{"merge-tree", "--write-tree", "-z", "--name-only", "--no-messages"}
	if from != "" {
		args = append(args, "--merge-base="+from)
	}

	var out, failed bytes.Buffer

	cmd := command(ctx, r.Top, append(args, ours, theirs)...)
	cmd.Stdout, cmd.Stderr = &out, &failed
	err = cmd.Run()
	tree, files, _ := strings.Cut(out.String(), "\x00")

	exit := new(exec.ExitError)
	switch {
	case errors.As(err, &exit) && exit.ExitCode() == 1:
		return tree, strings.FieldsFunc(files, func(c rune) bool { return c == 0 }), nil
	case errors.As(err, &exit) && exit.ExitCode() == 129: // it does not know an option
		return "", nil, errors.New("kiln needs git 2.45 or newer. This one is too old to merge without a checkout")
	case err != nil:
		return "", nil, fmt.Errorf("git merge-tree: %w: %s", err, strings.TrimSpace(failed.String()))
	}

	return tree, nil, nil
}

// Rebase puts on base what the commits up to one changed since from, which may be a tree. It returns the last commit
// there, or the files in which the two conflict. Work that stands on base already stays as it is.
//
// base may have got a part of the work before, in commits of its own. without is the last commit of that part, or "".
// It and those before it do not go to base again.
//
// Each other commit is made anew there, where they come to the same as one merge of all of the work. They do not where
// the work changed a commit of that part, or merged base and resolved a conflict there. Then all goes in one commit,
// with the last author and all the messages of those commits. Where there are none, its message is why.
func (r *Repo) Rebase(ctx context.Context, base, from, to, without, why string) (
	head string, conflicts []string, err error,
) {
	want, conflicts, err := r.Merge(ctx, from, base, to)
	if err != nil || len(conflicts) > 0 {
		return "", conflicts, err
	}

	if there, err := r.straight(ctx, base, to); err != nil {
		return "", nil, err
	} else if there {
		if same, err := r.SameFiles(ctx, to, want); err != nil || same {
			return to, nil, err
		}
	}

	commits, err := r.own(ctx, base, to, without)
	if err != nil {
		return "", nil, err
	}

	head, err = r.pick(ctx, base, commits)
	if err != nil {
		return "", nil, err
	}

	if head != "" {
		if same, err := r.SameFiles(ctx, head, want); err != nil || same {
			return head, nil, err
		}
	}

	head, err = r.commit(ctx, want, base, why, commits...)

	return head, nil, err
}

// commit makes a commit of a tree on a parent, with no checkout. It takes its author and its message from others, the
// oldest first, or has the message why where there are none.
func (r *Repo) commit(ctx context.Context, tree, parent, why string, of ...string) (string, error) {
	var (
		author   []string
		messages []string
	)

	for _, commit := range of {
		about, err := git(ctx, r.Top, "show", "--no-patch", "--no-show-signature", "--date=raw",
			"--format=%an%n%ae%n%ad%n%B", commit)
		if err != nil {
			return "", err
		}

		lines := strings.SplitN(about, "\n", 4)
		if len(lines) < 4 {
			return "", fmt.Errorf("git shows the commit %s as %q", commit, about)
		}

		author = []string{"GIT_AUTHOR_NAME=" + lines[0], "GIT_AUTHOR_EMAIL=" + lines[1], "GIT_AUTHOR_DATE=" + lines[2]}
		messages = append(messages, strings.TrimSpace(lines[3]))
	}

	if len(messages) > 0 {
		why = strings.Join(messages, "\n\n")
	}

	args := []string{"commit-tree", tree, "-p", parent, "-F", "-"}
	// Unlike git commit, this command goes by no setting.
	if sign, err := git(ctx, r.Top, "config", "--type=bool", "--get", "commit.gpgsign"); err == nil && sign == "true" {
		args = append(args, "-S")
	}

	cmd := command(ctx, r.Top, args...)
	cmd.Env, cmd.Stdin = append(cmd.Env, author...), strings.NewReader(why+"\n")

	return run(cmd)
}

// own names the commits up to one that neither base nor without holds, the oldest first, and no merge. without may be
// "".
func (r *Repo) own(ctx context.Context, base, to, without string) ([]string, error) {
	args := []string{"rev-list", "--reverse", "--topo-order", "--no-merges", to, "^" + base}
	if without != "" {
		args = append(args, "^"+without)
	}

	list, err := git(ctx, r.Top, args...)

	return strings.Fields(list), err
}

// pick makes commits anew on base, one on the other, but for those that change nothing there. It returns the last one,
// or "" where one of them conflicts.
func (r *Repo) pick(ctx context.Context, base string, commits []string) (head string, err error) {
	tree, err := git(ctx, r.Top, "rev-parse", base+"^{tree}")
	if err != nil {
		return "", err
	}

	head = base
	for _, commit := range commits {
		next, conflicts, err := r.Merge(ctx, commit+"^", head, commit)
		if err != nil || len(conflicts) > 0 {
			return "", err
		}

		if next == tree {
			continue
		}

		if head, err = r.commit(ctx, next, head, "", commit); err != nil {
			return "", err
		}

		tree = next
	}

	return head, nil
}

// straight is whether the commits up to one stand on base, with no merge among them.
func (r *Repo) straight(ctx context.Context, base, to string) (bool, error) {
	merges, err := git(ctx, r.Top, "rev-list", "-1", "--merges", to, "^"+base)
	return err == nil && merges == "" && r.Within(ctx, base, to), err
}
