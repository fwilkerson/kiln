package settings

import (
	"context"
	"errors"
	"fmt"
	"path"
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
// paths that these lead to are among them too, and so is each symlink on the way. The paths are in lower case, as
// [Under] takes them, and those outside the repository are left out.
func (c Config) Sensitive(ctx context.Context, repo *git.Repo, commit string) ([]string, error) {
	held, err := repo.Symlinks(ctx, commit)
	if err != nil {
		return nil, err
	}

	top := strings.ToLower(repo.Top)
	links := map[string]string{} // where each leads, in lower case as in [Under]

	for link, target := range held {
		links[path.Join(top, strings.ToLower(link))] = strings.ToLower(target)
	}

	inside := func(place string) bool { return place == top || strings.HasPrefix(place, top+"/") }

	var todo, all []string
	for _, name := range slices.Concat(rulesDirs, c.Ask) {
		todo = append(todo, path.Join(top, strings.ToLower(gitPath(name))))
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

// Under is whether a file is the one with that name, or lies in the folder with that name. A Mac's disk does not tell
// .Claude from .claude, so neither does this.
func Under(file, name string) bool {
	file, name = strings.ToLower(file), strings.ToLower(gitPath(name))
	return name == "" || file == name || strings.HasPrefix(file, name+"/")
}

// rulesDirs hold the gate and what sessions are told. So a change there waits for the developer in each project.
var rulesDirs = []string{".kiln", claude.Folder}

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

// gitPath writes a name from the setting "ask" as git writes a path. It is "" for the whole repository.
func gitPath(name string) string { return path.Clean("/" + name)[1:] }
