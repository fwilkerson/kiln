package git

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"
)

// FileDiff is what became of a file from one commit to another.
type FileDiff struct {
	// Name is what the file is called now, or was before it was deleted. Was is its name before git found it renamed,
	// or "".
	Name, Was string
	// OldMode and NewMode are git's modes, such as 100755. Either is "" where the file was not there.
	OldMode, NewMode string
	Lines

	// Binary is whether it holds what is no text. Then it has neither Lines nor Hunks.
	Binary bool
	// Hunks are the changed lines as git prints them, from the first @@ on, or "" where none changed.
	Hunks string
}

// Diff is what changed from one commit to another, in each file.
func (r *Repo) Diff(ctx context.Context, from, to string) ([]FileDiff, error) {
	entries, err := list(ctx, r.Top, diffArgs(from, to, "--raw", "-M"))
	if err != nil {
		return nil, err
	}

	patch, err := git(ctx, r.Top, append(diffArgs(from, to, "-p", "-M"), "--")...)
	if err != nil {
		return nil, err
	}

	// Each line that a file holds has a sign before it.
	patches := strings.Split("\n"+patch, "\ndiff --git ")[1:]

	var files []FileDiff

	for len(entries) > 1 {
		// Such as ":100644 100755 <id> <id> R100", where the names follow.
		about := strings.Fields(strings.TrimPrefix(entries[0], ":"))
		if len(about) != 5 {
			return nil, fmt.Errorf("git tells of a changed file as %q", entries[0])
		}

		f := FileDiff{Name: entries[1], OldMode: mode(about[0]), NewMode: mode(about[1])}
		entries = entries[2:]

		if about[4][0] == 'R' && len(entries) > 0 {
			f.Was, f.Name = f.Name, entries[0]
			entries = entries[1:]
		}

		parts := 1
		if about[4] == "T" { // git shows a file that became a symlink as one deleted and one added
			parts = 2
		}

		if len(patches) < parts {
			return nil, fmt.Errorf("git does not show what changed in %q", f.Name)
		}

		f.read(patches[:parts])
		patches = patches[parts:]
		files = append(files, f)
	}

	if len(patches) > 0 {
		return nil, errors.New("git shows changes in more files than it names")
	}

	return files, nil
}

// DiffOf is what some commits changed together. Others may have come between them, and nothing of those is in it. Where
// git cannot put the later commits on the earlier ones without those others, a file that both changed is in it twice.
func (r *Repo) DiffOf(ctx context.Context, commits []string) ([]FileDiff, error) {
	all, err := r.stretches(ctx, commits)
	if err != nil || len(all) == 0 {
		return nil, err
	}

	var files []FileDiff

	from, to := all[0].from, all[0].to
	for _, next := range all[1:] {
		both, conflicts, err := r.Merge(ctx, next.from, to, next.to)
		if err != nil {
			return nil, err
		}

		if len(conflicts) == 0 {
			to = both
			continue
		}

		part, err := r.Diff(ctx, from, to)
		if err != nil {
			return nil, err
		}

		files = append(files, part...)
		from, to = next.from, next.to
	}

	last, err := r.Diff(ctx, from, to)

	return append(files, last...), err
}

// stretch is commits of which each stands on another, from the commit that they all stand on to the last one.
type stretch struct{ from, to string }

// read takes what git prints of the file, from its name on.
func (f *FileDiff) read(patches []string) {
	var hunks []string

	for _, patch := range patches {
		// A zero byte alone makes no file binary, or one in a comment would hide the rest of the file.
		if strings.Contains(patch, "\x00") && !utf8.ValidString(patch) {
			f.Binary, f.Lines = true, Lines{}
			return
		}

		_, lines, found := strings.Cut(patch, "\n@@ ")
		if !found {
			continue
		}

		lines = "@@ " + lines
		hunks = append(hunks, lines)

		for line := range strings.SplitSeq(lines, "\n") {
			switch {
			case strings.HasPrefix(line, "+"):
				f.Added++
			case strings.HasPrefix(line, "-"):
				f.Deleted++
			}
		}
	}

	f.Hunks = strings.Join(hunks, "\n")
}

// newest is the commit that holds all the others, or the first one where none does.
func (r *Repo) newest(ctx context.Context, commits []string) string {
	for _, commit := range commits {
		if !slices.ContainsFunc(commits, func(other string) bool {
			return other != commit && !r.Within(ctx, other, commit)
		}) {
			return commit
		}
	}

	return commits[0]
}

// parents names the commits that a commit stands on.
func (r *Repo) parents(ctx context.Context, commit string) ([]string, error) {
	_, body, err := r.object(ctx, commit)
	if err != nil {
		return nil, err
	}

	var all []string

	// An empty line ends what git holds before the message.
	head, _, _ := strings.Cut(string(body), "\n\n")
	for line := range strings.SplitSeq(head, "\n") {
		if id, ok := strings.CutPrefix(line, "parent "); ok {
			all = append(all, id)
		}
	}

	return all, nil
}

// stretches groups commits that stand on each other with no commit of others between, so that one diff can show each
// group. commits come with the oldest first, and so do the groups.
func (r *Repo) stretches(ctx context.Context, commits []string) ([]stretch, error) {
	parents := map[string][]string{}
	in := map[string]int{} // which stretch a commit is in

	for i, commit := range commits {
		of, err := r.parents(ctx, commit)
		if err != nil {
			return nil, err
		}

		parents[commit], in[commit] = of, i
	}

	for _, commit := range commits {
		for _, parent := range parents[commit] {
			if was, ok := in[parent]; ok {
				for other, is := range in {
					if is == was {
						in[other] = in[commit]
					}
				}
			}
		}
	}

	var all []stretch

	for next := len(commits); len(commits) > 0; next++ {
		id := in[commits[0]]

		var before, inner []string // the commits that the stretch stands on, and those in it that another stands on

		for _, commit := range commits {
			for _, parent := range parents[commit] {
				if in[commit] != id {
					continue
				}

				if is, ok := in[parent]; ok && is == id {
					inner = append(inner, parent)
				} else if !slices.Contains(before, parent) {
					before = append(before, parent)
				}
			}
		}

		if len(before) == 0 {
			return nil, fmt.Errorf("nothing came before the commit %s", commits[0])
		}

		s := stretch{from: r.newest(ctx, before)}
		if _, _, err := r.object(ctx, s.from); err != nil { // as in a clone that lacks what is old
			return nil, err
		}

		// A merge may bring commits of others that stand on some of these, which landed before. Those are a stretch of
		// their own.
		landed := false

		for _, commit := range commits {
			if len(before) > 1 && in[commit] == id && r.Within(ctx, commit, s.from) {
				in[commit], landed = next, true
			}
		}

		if landed {
			continue
		}

		commits = slices.DeleteFunc(slices.Clone(commits), func(commit string) bool {
			if in[commit] == id && !slices.Contains(inner, commit) {
				s.to = commit
			}

			return in[commit] == id
		})
		all = append(all, s)
	}

	return all, nil
}

// mode is a file's mode as git tells it, or "" where there is no file.
func mode(is string) string {
	if is == "000000" {
		return ""
	}

	return is
}
