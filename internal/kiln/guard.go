package kiln

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"unicode"
)

// rulesDirs hold the gate and what sessions are told. So a change there waits for the developer in each project.
var rulesDirs = []string{".kiln", ".claude"}

// guarded is the part of a job's work that the developer wants to see before it lands.
type guarded struct {
	// named are the files that the project names, or that lie in rulesDirs.
	named []string
	// sum stands for the change to those files, or to all where the monitor asks for that. It is "" for none. Two
	// changes with the same sum differ at most in where their lines stand.
	sum string
}

// Diff is what the work of a job that is [Ready] changes, with the files first that it waits for. It holds what the
// session did, and not what kiln deletes as it lands.
func (r *Repo) Diff(ctx context.Context, j Job) (string, error) {
	c, m, err := r.rules(ctx, &j)
	if err != nil {
		return "", err
	}

	g, err := r.guard(ctx, c, m, &j)
	if err != nil {
		return "", err
	}

	diff := []string{"-c", "core.quotePath=false", "diff-tree", "-r", "-p", "-M", j.Base, j.Work, "--"}
	if len(g.named) == 0 {
		all, err := git(ctx, r.Top, diff...)
		return printable(all), err
	}

	first, rest := slices.Clone(diff), slices.Clone(diff)
	for _, file := range g.named {
		first, rest = append(first, ":(top,literal)"+file), append(rest, ":(top,literal,exclude)"+file)
	}

	head, err := git(ctx, r.Top, first...)
	if err != nil {
		return "", err
	}

	tail, err := git(ctx, r.Top, rest...)
	return printable(strings.TrimSpace(head + "\n" + tail)), err
}

// Source returns the spec or the bug's report that a job is for, as main held it when the job's work passed.
func (r *Repo) Source(ctx context.Context, j Job) (string, error) {
	return git(ctx, r.Top, "show", j.Base+":"+j.Source())
}

// covered is whether the developer accepted a job's work as it stands in its worktree. Then it lands once it passes,
// also where kiln has to rebase it, and the lines around the change become others by that.
func (r *Repo) covered(ctx context.Context, c Config, m Monitor, j *Job) (bool, error) {
	if j.Accepted == "" {
		return false, nil
	}

	if on, err := git(ctx, r.Tree(j.ID), "rev-parse", "HEAD"); err != nil || on != j.Work {
		return false, err
	}

	g, err := r.guard(ctx, c, m, j)
	return g.sum == j.Accepted, err
}

// guard finds what waits for the developer in the work of a job that last passed. A build may change its own spec.
func (r *Repo) guard(ctx context.Context, c Config, m Monitor, j *Job) (g guarded, err error) {
	files, err := git(ctx, r.Top, "diff-tree", "-r", "-z", "--name-only", "--no-renames", j.Base, j.Work)
	if err != nil || files == "" {
		return g, err
	}

	for file := range strings.SplitSeq(files, "\x00") {
		in := func(name string) bool { return under(file, name) }
		if file != "" && !(j.Spec && file == j.Source()) && slices.ContainsFunc(slices.Concat(rulesDirs, c.Ask), in) {
			g.named = append(g.named, file)
		}
	}

	if len(g.named) == 0 && !m.Ask {
		return g, nil
	}

	diff := []string{"--literal-pathspecs", "diff-tree", "-r", "-p", "-U3", "--binary", "--no-renames", j.Base,
		j.Work, "--"}
	if !m.Ask {
		diff = append(diff, g.named...)
	}

	text, err := git(ctx, r.Top, diff...)
	if err != nil {
		return g, err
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

	g.sum = fmt.Sprintf("%x", sum.Sum(nil))
	return g, nil
}

// idle says which names in the setting "ask" are of nothing that main holds, such as a misspelled one. The board asks
// at each look, so this starts no process.
func (r *Repo) idle(ctx context.Context, c Config) error {
	var idle []error
	for _, name := range c.Ask {
		in := inTop(name)
		if in == "" {
			continue // the whole repository
		}

		dir, _ := path.Split(in)
		dir = strings.TrimSuffix(dir, "/")
		there, err := r.list(ctx, dir)
		if err != nil {
			return err
		}

		if !slices.Contains(there, dir+"/"+path.Base(in)) {
			idle = append(idle, fmt.Errorf("%s in \"ask\" matches nothing on main", name))
		}
	}

	return errors.Join(idle...)
}

// why says what a job's work waits for.
func (g guarded) why(accepted bool) string {
	var files []string
	for _, file := range g.named {
		files = append(files, span(file))
	}

	list := strings.Join(files, ", ")
	switch {
	case accepted && list != "":
		return "Changes " + list + ", and this change is another by now than the one you accepted."
	case accepted:
		return "This change is another by now than the one you accepted."
	case list != "":
		return "Changes " + list + ", which you want to see first."
	}

	return "Its monitor has you see all of its work first."
}

// inTop writes a name from the setting "ask" as git writes a path. It is "" for the whole repository.
func inTop(name string) string { return path.Clean("/" + name)[1:] }

// printable shows each character that a terminal would act on, or not show, as a sign. A file could otherwise hide from
// the developer what it holds.
func printable(text string) string {
	return strings.Map(func(c rune) rune {
		switch {
		case c == '\n' || c == '\t':
			return c
		case c < ' ':
			return '␀' + c
		case c >= 0x7f && c < 0xa0:
			return '␡'
		case unicode.Is(unicode.Cf, c): // such as one that turns the direction of the text
			return '◌'
		}

		return c
	}, text)
}

// under is whether a file is the one with that name, or lies in the folder with that name. A Mac's disk does not tell
// .Claude from .claude, so neither does this.
func under(file, name string) bool {
	file, name = strings.ToLower(file), strings.ToLower(inTop(name))
	return name == "" || file == name || strings.HasPrefix(file, name+"/")
}
