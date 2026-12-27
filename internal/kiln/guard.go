package kiln

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"path"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/fwilkerson/kiln/internal/ask"
)

// rulesDirs hold the gate and what sessions are told. So a change there waits for the developer in each project.
var rulesDirs = []string{".kiln", ".claude"}

// indexLine finds the versions of a file that a diff compares.
var indexLine = regexp.MustCompile(`(?m)^index ([0-9a-f]+)\.\.([0-9a-f]+)`)

// wholeModules has git tell of each submodule that moved, also where .gitmodules has it ignore that.
const wholeModules = "--ignore-submodules=none"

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

	var first, rest []string
	for _, file := range g.named {
		first, rest = append(first, ":(top,literal)"+file), append(rest, ":(top,literal,exclude)"+file)
	}

	diff := append(changes(j.Base, j.Work, "-p", "-M"), "--")
	text, err := git(ctx, r.Top, slices.Concat(diff, rest)...)
	if err != nil {
		return "", err
	}

	if len(first) > 0 {
		head, err := git(ctx, r.Top, slices.Concat(diff, first)...)
		if err != nil {
			return "", err
		}

		text = strings.TrimSpace(head + "\n" + text)
	}

	text, err = r.legible(ctx, text)
	return printable(text), err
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
	files, err := gitList(ctx, r.Top, changes(j.Base, j.Work, "--name-only", "--no-renames"))
	if err != nil || len(files) == 0 {
		return g, err
	}

	for _, file := range files {
		in := func(name string) bool { return under(file, name) }
		if !(j.Spec && file == j.Source()) && slices.ContainsFunc(slices.Concat(rulesDirs, c.Ask), in) {
			g.named = append(g.named, file)
		}
	}

	if len(g.named) == 0 && !m.Ask {
		return g, nil
	}

	diff := append([]string{"--literal-pathspecs"}, changes(j.Base, j.Work, "-p", "-U3", "--no-renames")...)
	diff = append(diff, "--")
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

// legible leaves out of a diff what a binary file holds. The diff has the lines of each file, since [changes] has git
// take none for binary. This goes by the content alone, as git does where no setting tells it otherwise.
func (r *Repo) legible(ctx context.Context, diff string) (string, error) {
	const start = "\ndiff --git " // each line that a file holds has a sign before it
	files := strings.Split("\n"+diff, start)
	for i, file := range files {
		head, _, _ := strings.Cut(file, "\n--- ")
		index := indexLine.FindStringSubmatch(head)
		if index == nil || !strings.Contains(file, "\x00") {
			continue
		}

		for _, id := range index[1:] {
			_, body, err := r.object(ctx, id)
			if err != nil && !errors.Is(err, ask.ErrMissing) { // a new file has no old version
				return "", err
			}

			if bytes.IndexByte(body[:min(len(body), 8000)], 0) >= 0 {
				files[i] = head + "\nBinary files differ"
			}
		}
	}

	return strings.TrimPrefix(strings.Join(files, start), "\n"), nil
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

// changes is the git command that tells what changed from one commit to another. It is the one way to ask that, since
// the project's files and the developer's settings can have git leave out lines or whole submodules.
func changes(from, to string, how ...string) []string {
	return slices.Concat([]string{"diff-tree", "-r", "--text", wholeModules}, how, []string{from, to})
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
