package git

import (
	"context"
	"crypto/sha256"
	"fmt"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Lines counts the lines of a file that changed.
type Lines struct{ Added, Deleted int }

// Changed names the files that differ between two commits, at or below some paths, or all. One that has another name by
// now counts as two.
func (r *Repo) Changed(ctx context.Context, from, to string, paths ...string) ([]string, error) {
	return list(ctx, r.Top, diffArgs(from, to, "--name-only", "--no-renames"), paths...)
}

// Deleted names the files at or below some paths that one commit holds, and a later one does not.
func (r *Repo) Deleted(ctx context.Context, from, to string, paths ...string) ([]string, error) {
	return list(ctx, r.Top, diffArgs(from, to, "--name-only", "--no-renames", "--diff-filter=D"), paths...)
}

// Diff is what changed from one commit to another, for a person to read. Some files may come first.
func (r *Repo) Diff(ctx context.Context, from, to string, first ...string) (string, error) {
	var these, rest []string
	for _, file := range first {
		these, rest = append(these, ":(top,literal)"+file), append(rest, ":(top,literal,exclude)"+file)
	}

	diff := append(diffArgs(from, to, "-p", "-M"), "--")

	text, err := git(ctx, r.Top, slices.Concat(diff, rest)...)
	if err != nil {
		return "", err
	}

	if len(these) > 0 {
		head, err := git(ctx, r.Top, slices.Concat(diff, these)...)
		if err != nil {
			return "", err
		}

		text = strings.TrimSpace(head + "\n" + text)
	}

	return withoutBinaries(text), nil
}

// Fingerprint stands for what changed from one commit to another in some files, or in all. Two changes with the same
// fingerprint differ at most in where their lines stand.
func (r *Repo) Fingerprint(ctx context.Context, from, to string, files ...string) (string, error) {
	diff := append([]string{"--literal-pathspecs"}, diffArgs(from, to, "-p", "-U3", "--no-renames")...)

	text, err := git(ctx, r.Top, slices.Concat(diff, []string{"--"}, files)...)
	if err != nil {
		return "", err
	}

	// The IDs of a file's versions tell of all its lines, and a hunk's head of where it stands. Each line of the files
	// themselves has a sign before it.
	sum := sha256.New()

	for line := range strings.Lines(text) {
		if strings.HasPrefix(line, "@@ ") {
			line = "@@\n"
		}

		if !strings.HasPrefix(line, "index ") {
			sum.Write([]byte(line))
		}
	}

	return fmt.Sprintf("%x", sum.Sum(nil)), nil
}

// SameFiles is whether two commits hold the same.
func (r *Repo) SameFiles(ctx context.Context, a, b string) (bool, error) {
	trees, err := git(ctx, r.Top, "rev-parse", a+"^{tree}", b+"^{tree}")
	one, other, _ := strings.Cut(trees, "\n")

	return err == nil && one == other, err
}

// Stat counts the lines that changed from one commit to another, in each file. A binary file counts none.
func (r *Repo) Stat(ctx context.Context, from, to string) (map[string]Lines, error) {
	files, err := list(ctx, r.Top, []string{"diff-tree", "-r", wholeModules, "--numstat", "--no-renames", from, to})
	stat := map[string]Lines{}

	for _, entry := range files {
		if parts := strings.SplitN(entry, "\t", 3); len(parts) == 3 {
			added, _ := strconv.Atoi(parts[0]) // which is "-" for a binary file
			deleted, _ := strconv.Atoi(parts[1])
			stat[parts[2]] = Lines{Added: added, Deleted: deleted}
		}
	}

	return stat, err
}

// Symlinks tells where each symlink in a commit leads, as it is written there.
func (r *Repo) Symlinks(ctx context.Context, commit string) (map[string]string, error) {
	held, err := r.Versions(ctx, commit)
	if err != nil {
		return nil, err
	}

	links := map[string]string{}

	for file, version := range held {
		if id, link := strings.CutPrefix(version, "120000 blob "); link {
			_, target, err := r.object(ctx, id)
			if err != nil {
				return nil, err
			}

			links[file] = string(target)
		}
	}

	return links, nil
}

// Text is what a file held in a version that [Repo.Versions] named, without its last line break.
func (r *Repo) Text(ctx context.Context, version string) (string, error) {
	return git(ctx, r.Top, "cat-file", "blob", blob(version))
}

// Untracked names the files in the main checkout that git does not track, also those that it ignores.
func (r *Repo) Untracked(ctx context.Context) ([]string, error) {
	return list(ctx, r.Top, []string{"ls-files", "--others"})
}

// Version names what a commit holds of a file, or is "" where it holds none.
func (r *Repo) Version(ctx context.Context, commit, file string) (string, error) {
	is, err := r.Versions(ctx, commit, file)
	return is[file], err
}

// Versions names what a commit holds of each file at or below some paths, or of all. The same content has the same
// name in each commit.
func (r *Repo) Versions(ctx context.Context, commit string, paths ...string) (map[string]string, error) {
	entries, err := list(ctx, r.Top, []string{"ls-tree", "-r", commit}, paths...)
	is := map[string]string{}

	for _, entry := range entries {
		if version, file, ok := strings.Cut(entry, "\t"); ok {
			is[file] = version
		}
	}

	return is, err
}

// wholeModules has git tell of each submodule that moved, also where .gitmodules has it ignore that.
const wholeModules = "--ignore-submodules=none"

// blob is the ID in a version, which is a mode, a kind and that. It is "" where the version is "".
func blob(version string) string { return version[strings.LastIndex(version, " ")+1:] }

// diffArgs are the arguments for git to tell what changed from one commit to another. It uses diff-tree, since the
// project's files and the developer's settings can have other commands leave out lines or whole submodules.
func diffArgs(from, to string, how ...string) []string {
	return slices.Concat([]string{"diff-tree", "-r", "--text", wholeModules}, how, []string{from, to})
}

// withoutBinaries leaves out of a diff what a binary file holds, since [diffArgs] has git print that too. A zero byte
// alone makes no file binary, or one in a comment would hide the rest of the file from the developer.
func withoutBinaries(diff string) string {
	const start = "\ndiff --git " // each line that a file holds has a sign before it

	files := strings.Split("\n"+diff, start)
	for i, file := range files {
		if strings.Contains(file, "\x00") && !utf8.ValidString(file) {
			head, _, _ := strings.Cut(file, "\n--- ")
			files[i] = head + "\nBinary files differ"
		}
	}

	return strings.TrimPrefix(strings.Join(files, start), "\n")
}
