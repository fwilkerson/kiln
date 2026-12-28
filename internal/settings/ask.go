package settings

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/text/cases"
	"golang.org/x/text/unicode/norm"

	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/git"
)

// CheckAsk says which names in Ask are of nothing that main holds, such as a misspelled one. The board asks at each
// look, so this starts no process.
func (c Config) CheckAsk(ctx context.Context, main *git.Repo) error {
	var idle []error

	for _, name := range c.Ask {
		file := gitPath(name)
		if file == "" {
			continue // the whole repository
		}

		found, err := onMain(ctx, main, file)
		if err != nil {
			return err
		}

		if !found {
			idle = append(idle, fmt.Errorf("%s in \"ask\" matches nothing on main", name))
		}
	}

	return errors.Join(idle...)
}

// Sensitive returns the paths whose change waits for the developer, as they are at a commit. They are the names in Ask,
// and the folders that hold the gate and what sessions are told. Where one of them is a symlink or holds some, the
// paths that these lead to are among them too, and so is each symlink on the way. Those outside the repository are left
// out, and kiln does not search a folder there for symlinks that lead back.
func (c Config) Sensitive(ctx context.Context, repo *git.Repo, commit string) ([]string, error) {
	at, err := newCheckout(ctx, repo, commit)
	if err != nil {
		return nil, err
	}

	var todo, all []string
	for _, name := range slices.Concat(rulesDirs, c.Ask) {
		todo = append(todo, gitPath(name))
	}

	// A name may lead to a folder that holds more symlinks. Each goes on the list too, so the list grows on the way.
	for i := 0; i < len(todo); i++ {
		passed, ends := at.follow(todo[i])
		all = append(all, passed...)

		for _, end := range ends {
			folder, inside := at.relative(end)
			if !inside {
				continue
			}

			all = append(all, folder)

			for link := range at.links {
				if link := string(link); Under(link, folder) && !slices.Contains(todo, link) {
					todo = append(todo, link)
				}
			}
		}
	}

	return all, nil
}

// Under is whether a file is the one with that name, or lies in the folder with that name. A Mac's disk does not tell
// .Claude from .claude, nor one form of é from the other, so neither does this.
func Under(file, name string) bool {
	at, top := fold(file), fold(gitPath(name))
	return top == "" || at == top || strings.HasPrefix(string(at), string(top)+"/")
}

// rulesDirs hold the gate and what sessions are told. So a change there waits for the developer in each project.
var rulesDirs = []string{".kiln", claude.Folder}

// checkout is the main checkout as it is with a commit in it. The commit tells what is at each path that it holds, and
// the disk tells of all others: those outside the repository, and those that git does not track.
type checkout struct {
	top     string
	topInfo fs.FileInfo // to know the top by whatever path a symlink takes there

	holds map[foldedPath]bool     // each file, symlink and folder in the commit
	links map[foldedPath][]string // where the symlinks lead that are in the commit, or that git does not track
}

// foldedPath is a path in the one spelling that stands for all those which a Mac's disk takes for the same: in any
// case, and with an accent as a character of its own or not. All that compares paths here compares these. Where a disk
// tells some apart, more work waits for the developer than has to.
type foldedPath string

// follow goes along a path in the repository as the system does. It returns the symlinks in the repository that it
// passed, and the places on the disk where it ended. Those are several where the commit holds symlinks in several
// spellings of a path, and none where symlinks lead in a circle.
func (c checkout) follow(name string) (passed, ends []string) {
	const most = 40 // as Linux has it, and macOS stops before that

	type way struct {
		end  string   // how far it went
		left []string // what is still to go
	}

	ways := []way{{c.top, strings.Split(name, "/")}}

	for links := 0; len(ways) > 0; {
		w := ways[0]
		ways = ways[1:]

		if len(w.left) == 0 {
			ends = append(ends, w.end)
			continue
		}

		next := filepath.Join(w.end, w.left[0])
		left := w.left[1:]

		targets := c.readlinks(next)
		if len(targets) == 0 {
			// The disk may know the repository by other paths too, such as one in another case. Where it has a symlink
			// here, the commit has none, so this must not follow it.
			if is, err := os.Lstat(next); err == nil && os.SameFile(is, c.topInfo) {
				next = c.top
			}

			ways = append(ways, way{next, left})

			continue
		}

		if file, inside := c.relative(next); inside {
			passed = append(passed, file)
		}

		if links++; links > most {
			break
		}

		for _, target := range targets {
			from := w.end
			if filepath.IsAbs(target) {
				from = "/"
			}

			ways = append(ways, way{from, slices.Concat(strings.Split(target, "/"), left)})
		}
	}

	return passed, ends
}

// readlinks is where the symlinks at a place lead. There is more than one only where the commit holds several spellings
// of it.
func (c checkout) readlinks(place string) []string {
	file, inside := c.relative(place)
	if at := fold(file); inside && (c.holds[at] || len(c.links[at]) > 0) {
		return c.links[at] // the disk may have another commit there, or know the link in one spelling alone
	}

	if target, err := os.Readlink(place); err == nil {
		return []string{target}
	}

	return nil
}

// relative is the path in the repository of a place on the disk, and whether the place is in there.
func (c checkout) relative(place string) (string, bool) {
	if place == c.top {
		return "", true
	}

	return strings.CutPrefix(place, c.top+"/")
}

// fold returns a path with its letters in one case and its accents taken apart, so that all the spellings which a Mac's
// disk takes for the same come out the same.
func fold(file string) foldedPath {
	// This is what Unicode calls a canonical caseless match. A letter in another case can have other accents, and the
	// order of accents can depend on their case, so they are taken apart both before and after.
	// Fold alone swaps the two cases of a Cherokee letter, so it gets them all in lower case.
	return foldedPath(norm.NFD.String(cases.Fold().String(strings.ToLower(norm.NFD.String(file)))))
}

// gitPath writes a name from the setting "ask" as git writes a path. It is "" for the whole repository.
func gitPath(name string) string { return path.Clean("/" + name)[1:] }

// newCheckout reads what a checkout of the commit would hold, for its paths to be followed. It changes nothing on the
// disk.
func newCheckout(ctx context.Context, repo *git.Repo, commit string) (checkout, error) {
	c := checkout{top: repo.Top, holds: map[foldedPath]bool{}, links: map[foldedPath][]string{}}

	files, err := repo.Versions(ctx, commit)
	if err != nil {
		return c, err
	}

	for file := range files {
		for at := file; at != "." && !c.holds[fold(at)]; at = path.Dir(at) {
			c.holds[fold(at)] = true
		}
	}

	links, err := repo.Symlinks(ctx, commit)
	if err != nil {
		return c, err
	}

	for link, target := range links {
		c.links[fold(link)] = append(c.links[fold(link)], target)
	}

	untracked, err := repo.Untracked(ctx)
	if err != nil {
		return c, err
	}

	for _, file := range untracked {
		at := fold(file)
		if target, err := os.Readlink(filepath.Join(repo.Top, file)); err == nil && !c.holds[at] {
			c.links[at] = append(c.links[at], target)
		}
	}

	c.topInfo, err = os.Stat(repo.Top)

	return c, err
}

// onMain is whether main holds a path, in any spelling. Main can hold a folder in several.
func onMain(ctx context.Context, main *git.Repo, file string) (bool, error) {
	at := []string{""}

	for part := range strings.SplitSeq(file, "/") {
		var next []string

		for _, dir := range at {
			there, err := main.MainFiles(ctx, dir)
			if err != nil {
				return false, err
			}

			for _, entry := range there {
				if fold(path.Base(entry)) == fold(part) {
					next = append(next, entry)
				}
			}
		}

		at = next
	}

	return len(at) > 0, nil
}
