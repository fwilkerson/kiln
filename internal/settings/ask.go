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

		dir, _ := path.Split(file)
		dir = strings.TrimSuffix(dir, "/")

		there, err := main.MainFiles(ctx, dir)
		if err != nil {
			return err
		}

		if !slices.Contains(there, dir+"/"+path.Base(file)) {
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
		passed, end := at.follow(todo[i])
		all = append(all, passed...)

		folder, inside := at.relative(end)
		if !inside {
			continue
		}

		all = append(all, folder)

		for link := range at.links {
			if Under(link, folder) && !slices.Contains(todo, link) {
				todo = append(todo, link)
			}
		}
	}

	return all, nil
}

// Under is whether a file is the one with that name, or lies in the folder with that name. A Mac's disk does not tell
// .Claude from .claude, so neither does this.
func Under(file, name string) bool {
	file, name = strings.ToLower(file), strings.ToLower(gitPath(name))
	return name == "" || file == name || strings.HasPrefix(file, name+"/")
}

// rulesDirs hold the gate and what sessions are told. So a change there waits for the developer in each project.
var rulesDirs = []string{".kiln", claude.Folder}

// checkout is the main checkout as it is with a commit in it. The commit tells what is at each path that it holds, and
// the disk tells of all others: those outside the repository, and those that git does not track.
type checkout struct {
	top     string
	topInfo fs.FileInfo // to know the top by whatever path a symlink takes there

	// Both have their paths in lower case, as [Under] has them.
	holds map[string]bool   // each file, symlink and folder in the commit
	links map[string]string // where each symlink leads that is in the commit, or that git does not track
}

// follow goes along a path in the repository as the system does. It returns the symlinks in the repository that it
// passed, and the place on the disk where it ended, which is "" where symlinks lead in a circle.
func (c checkout) follow(name string) (passed []string, end string) {
	const most = 40 // as Linux has it, and macOS stops before that

	end = c.top
	links := 0

	for left := strings.Split(name, "/"); len(left) > 0; {
		next := filepath.Join(end, left[0])
		left = left[1:]

		target := c.readlink(next)
		if target == "" {
			end = next
			// The disk may know the repository by other paths too, such as one in another case. Where it has a symlink
			// here, the commit has none, so this must not follow it.
			if is, err := os.Lstat(next); err == nil && os.SameFile(is, c.topInfo) {
				end = c.top
			}

			continue
		}

		if file, inside := c.relative(next); inside {
			passed = append(passed, file)
		}

		if links++; links > most {
			return passed, ""
		}

		if filepath.IsAbs(target) {
			end = "/"
		}

		left = slices.Concat(strings.Split(target, "/"), left)
	}

	return passed, end
}

// readlink is where the symlink at a place leads, or "" where there is none.
func (c checkout) readlink(place string) string {
	file, inside := c.relative(place)
	if key := strings.ToLower(file); inside && c.holds[key] {
		return c.links[key] // the disk may have another commit there
	}

	target, _ := os.Readlink(place) // which fails where no symlink is

	return target
}

// relative is the path in the repository of a place on the disk, and whether the place is in there.
func (c checkout) relative(place string) (string, bool) {
	if place == c.top {
		return "", true
	}

	return strings.CutPrefix(place, c.top+"/")
}

// gitPath writes a name from the setting "ask" as git writes a path. It is "" for the whole repository.
func gitPath(name string) string { return path.Clean("/" + name)[1:] }

// newCheckout reads what a checkout of the commit would hold, for its paths to be followed. It changes nothing on the
// disk.
func newCheckout(ctx context.Context, repo *git.Repo, commit string) (checkout, error) {
	c := checkout{top: repo.Top, holds: map[string]bool{}, links: map[string]string{}}

	files, err := repo.Versions(ctx, commit)
	if err != nil {
		return c, err
	}

	for file := range files {
		for at := strings.ToLower(file); at != "." && !c.holds[at]; at = path.Dir(at) {
			c.holds[at] = true
		}
	}

	links, err := repo.Symlinks(ctx, commit)
	if err != nil {
		return c, err
	}

	for link, target := range links {
		c.links[strings.ToLower(link)] = target
	}

	untracked, err := repo.Untracked(ctx)
	if err != nil {
		return c, err
	}

	for _, file := range untracked {
		key := strings.ToLower(file)
		if target, err := os.Readlink(filepath.Join(repo.Top, file)); err == nil && !c.holds[key] {
			c.links[key] = target
		}
	}

	c.topInfo, err = os.Stat(repo.Top)

	return c, err
}
