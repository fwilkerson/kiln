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
	"unicode/utf8"

	"github.com/fwilkerson/kiln/internal/claude"
)

// rulesDirs hold the gate and what sessions are told. So a change there waits for the developer in each project.
var rulesDirs = []string{".kiln", claude.Folder}

// wholeModules has git tell of each submodule that moved, also where .gitmodules has it ignore that.
const wholeModules = "--ignore-submodules=none"

// guarded is the part of a job's work that the developer wants to see before it lands. It is the zero value for none.
type guarded struct {
	// Files are those that the project names, or that lie in rulesDirs, also through a symlink.
	Files []string `json:"files,omitempty"`
	// All is whether the developer wants to see the other files too, since the job's monitor asks for that.
	All bool `json:"all,omitempty"`
	// Gone are the files that the work changed as the developer accepted it, and changes no longer. Only another accept
	// settles that, whatever they say to the session.
	Gone []string `json:"gone,omitempty"`
	// Withdrawn is the spec or the report that the job is for, where main lacks it, and not by work of the job.
	Withdrawn string `json:"withdrawn,omitempty"`
	// Sum stands for the change to all that they want to see. It is "" for none. Two changes with the same sum differ
	// at most in where their lines stand.
	Sum string `json:"sum,omitempty"`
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
	for _, file := range g.Files {
		first, rest = append(first, ":(top,literal)"+file), append(rest, ":(top,literal,exclude)"+file)
	}

	diff := append(changes(j.Base, j.Moved, "-p", "-M"), "--")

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

	return printable(legible(text)), nil
}

// Source returns the spec or the bug's report that a job is for, as its session last read it.
func (r *Repo) Source(ctx context.Context, j Job) (string, error) {
	fields := strings.Fields(j.Read[j.Source()]) // its mode, "blob" and its ID
	if len(fields) != 3 {
		return "", fmt.Errorf("main did not hold %s as the session of %s began", j.Source(), j.ID)
	}

	return git(ctx, r.Top, "cat-file", "blob", fields[2])
}

// guard finds what waits for the developer in the work of a job that last passed. A build may change its own spec. What
// they accepted stays in it, also where the project or the monitor no longer asks for that.
func (r *Repo) guard(ctx context.Context, c Config, m Monitor, j *Job) (g guarded, err error) {
	files, err := gitList(ctx, r.Top, changes(j.Base, j.Moved, "--name-only", "--no-renames"))
	if err != nil {
		return g, err
	}

	var sensitive []string

	for _, commit := range []string{j.Base, j.Moved} { // the work may lay a symlink, and change what is behind it
		names, err := r.resolveSymlinks(ctx, commit, slices.Concat(rulesDirs, c.Ask))
		if err != nil {
			return g, err
		}

		sensitive = append(sensitive, names...)
	}

	var (
		was   guarded
		known []string
	)

	if j.accepted() {
		was = *j.Accepted
		known = slices.Concat(was.Files, was.Gone)
	} else if j.Held != nil {
		known = j.Held.Gone
	}

	for _, file := range files {
		// A name can also lie below what changed, such as in a submodule.
		in := func(name string) bool { return under(file, name) || under(name, file) }
		if !(j.Spec && file == j.Source()) && slices.ContainsFunc(sensitive, in) || slices.Contains(known, file) {
			g.Files = append(g.Files, file)
		}
	}

	g.All, g.Gone = m.Ask || was.All, without(known, g.Files)
	if len(files) == 0 {
		return g, nil
	}

	if g.Withdrawn, err = r.withdrawn(ctx, j, j.Base); err != nil || len(g.Files) == 0 && !g.All {
		return g, err
	}

	diff := append([]string{"--literal-pathspecs"}, changes(j.Base, j.Moved, "-p", "-U3", "--no-renames")...)
	diff = append(diff, "--")
	if !g.All {
		diff = append(diff, g.Files...)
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

	g.Sum = fmt.Sprintf("%x", sum.Sum(nil))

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

// removal marks the commit that took a file from main, up to a commit of main that lacks it. It is "" where the history
// there does not tell of the file. A merge counts for all that it brought. The mark stays the same where the developer
// rebases main, which gives the commit another ID.
func (r *Repo) removal(ctx context.Context, commit, file string) (string, error) {
	return git(ctx, r.Top, "--literal-pathspecs", "rev-list", "-1", "--first-parent", "--no-commit-header",
		"--format=%at %ae %s", commit, "--", file)
}

// resolveSymlinks returns all that some names stand for in a commit: where each leads, where the symlinks in there
// lead, and each symlink on the way. What is outside the repository is not among them.
func (r *Repo) resolveSymlinks(ctx context.Context, commit string, names []string) ([]string, error) {
	held, err := r.versions(ctx, commit)
	if err != nil {
		return nil, err
	}

	top := strings.ToLower(r.Top)
	links := map[string]string{} // where each leads, in lower case as in [under]

	for file, version := range held {
		if id, link := strings.CutPrefix(version, "120000 blob "); link {
			_, target, err := r.object(ctx, id)
			if err != nil {
				return nil, err
			}

			links[path.Join(top, strings.ToLower(file))] = strings.ToLower(string(target))
		}
	}

	inside := func(place string) bool { return place == top || strings.HasPrefix(place, top+"/") }

	var todo, all []string
	for _, name := range names {
		todo = append(todo, path.Join(top, strings.ToLower(inTop(name))))
	}

	// A name may lead to a folder that holds more symlinks. Each goes on the list too, so the list grows on the way.
	for i := 0; i < len(todo); i++ {
		passed, end := follow(links, todo[i])
		for _, place := range append(passed, end) {
			if inside(place) {
				all = append(all, strings.TrimPrefix(place[len(top):], "/"))
			}
		}

		if !inside(end) {
			continue
		}

		for link := range links {
			if strings.HasPrefix(link, end+"/") && !slices.Contains(todo, link) {
				todo = append(todo, link)
			}
		}
	}

	return all, nil
}

// withdrawn names the spec or the report that a job is for, where a commit of main lacks it, and neither kiln nor work
// of the job took it from there. Else it is "".
func (r *Repo) withdrawn(ctx context.Context, j *Job, commit string) (string, error) {
	if j.Source() == "" {
		return "", nil
	}

	if there, err := r.version(ctx, commit, j.Source()); err != nil || there != "" {
		return "", err
	}

	by, err := r.removal(ctx, commit, j.Source())
	if err != nil || by != "" && by == j.Settled {
		return "", err
	}

	return j.Source(), nil
}

// workAccepted is whether the developer accepted the very work that is on its way to main. Then it lands once it
// passes, and need not look the same: on a newer main, other lines may stand around the change.
func (r *Repo) workAccepted(ctx context.Context, c Config, m Monitor, j *Job) (bool, error) {
	if !j.accepted() || !j.lands(j.Work) {
		return false, nil
	}

	g, err := r.guard(ctx, c, m, j)

	return j.acceptedExactly(g), err
}

// same is whether two changes are the same to the developer. It leaves out Withdrawn, which says nothing of the change:
// main can lose the spec while the work stays as it is. [Job.mayLand] looks at that first, before work lands by this.
func (g guarded) same(other guarded) bool {
	return g.Sum == other.Sum && slices.Equal(g.Gone, other.Gone)
}

// why says what a job's work waits for. accepted is whether the developer accepted it as it was before.
func (g guarded) why(accepted bool) string {
	list, gone := spans(g.Files), spans(g.Gone)
	if g.Withdrawn != "" {
		note := "Main no longer holds " + span(g.Withdrawn) + ", which this work is for. Drop the job, or accept the " +
			"work as it is."
		if list+gone != "" {
			// Also where they accepted the work, it waits for the lost file. The change may be the very one they
			// accepted, so the note must not call it another.
			note += " " + guarded{Files: g.Files, Gone: g.Gone}.why(false)
		}

		return note
	}

	switch {
	case gone != "" && list != "":
		return "No longer changes " + gone + ", as the work that you accepted did. It changes " + list + "."
	case gone != "":
		return "No longer changes " + gone + ", as the work that you accepted did."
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

// follow goes along an absolute path as the system does. It returns the symlinks that it passed, and where it ended,
// which is "" where symlinks lead in a circle.
func follow(links map[string]string, name string) (passed []string, end string) {
	const most = 40 // as Linux has it, and macOS stops before that

	end = "/"

	for left := strings.Split(name, "/"); len(left) > 0; {
		next := path.Join(end, left[0])
		left = left[1:]

		target, link := links[next]
		if !link {
			end = next
			continue
		}

		if passed = append(passed, next); len(passed) > most {
			return passed, ""
		}

		if path.IsAbs(target) {
			end = "/"
		}

		left = slices.Concat(strings.Split(target, "/"), left)
	}

	return passed, end
}

// inTop writes a name from the setting "ask" as git writes a path. It is "" for the whole repository.
func inTop(name string) string { return path.Clean("/" + name)[1:] }

// legible leaves out of a diff what a binary file holds, since [changes] has git print that too. A zero byte alone
// makes no file binary, or one in a comment would hide the rest of the file from the developer.
func legible(diff string) string {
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

// spans lists files in a note.
func spans(files []string) string {
	var list []string
	for _, file := range files {
		list = append(list, span(file))
	}

	return strings.Join(list, ", ")
}

// under is whether a file is the one with that name, or lies in the folder with that name. A Mac's disk does not tell
// .Claude from .claude, so neither does this.
func under(file, name string) bool {
	file, name = strings.ToLower(file), strings.ToLower(inTop(name))
	return name == "" || file == name || strings.HasPrefix(file, name+"/")
}

// without are the files that are not among others.
func without(files, others []string) []string {
	return slices.DeleteFunc(slices.Clone(files), func(file string) bool { return slices.Contains(others, file) })
}
