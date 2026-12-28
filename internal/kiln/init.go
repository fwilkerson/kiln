package kiln

import (
	"context"
	"embed"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime/debug"
	"strings"

	"golang.org/x/mod/semver"

	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/git"
	"github.com/fwilkerson/kiln/internal/settings"
	"github.com/fwilkerson/kiln/plugin"
)

// pluginDir holds kiln's plugin for Claude Code.
const pluginDir = claude.Skills + "/kiln"

// stamp holds the version of the kiln that wrote a plugin. kiln's own repository makes the plugin from its source, and
// so the stamp there is fromSource. A kiln that differs from what main holds there is the older one.
const (
	stamp      = pluginDir + "/.version"
	fromSource = "source"
)

//go:embed monitors/*.md
var shipped embed.FS

// firstConfig is the kiln.json that a project starts with. Its gate fails, since what it means that a project works is
// for the project to say.
const firstConfig = `{
  "gate": ["false # name the commands that must pass before work lands"],
  "review": "/code-review medium"
}
`

// Add copies a monitor that kiln ships into the working tree, for the developer to change and commit.
func (r *Repo) Add(monitor string) (file string, err error) {
	text, err := shipped.ReadFile("monitors/" + monitor + ".md")
	if err != nil {
		return "", fmt.Errorf("kiln ships no monitor named %s. It ships %s", monitor, strings.Join(Shipped(), ", "))
	}

	file = path.Join(settings.Monitors, monitor+".md")
	if err := r.put(file, text); errors.Is(err, fs.ErrExist) {
		return "", fmt.Errorf("%s is there already. To have it as kiln ships it, delete it first", file)
	} else if err != nil {
		return "", err
	}

	return file, nil
}

// Init writes what a repository needs into its working tree, for the developer to commit: a first kiln.json, the
// monitor bugs, and kiln's plugin. A file of theirs stays as it is, and a project that has its kiln.json gets no
// monitor. The plugin is kiln's own, so Init writes it anew each time, but not over that of a newer kiln.
func (r *Repo) Init() (wrote []string, err error) {
	for _, program := range []string{"claude", "rex"} {
		if _, err := exec.LookPath(program); err != nil {
			return nil, fmt.Errorf("kiln needs %s: %w", program, err)
		}
	}

	held, err := os.ReadFile(filepath.Join(r.Top, stamp))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}

	by := strings.TrimSpace(string(held))
	if !r.olderThan(by) {
		if err := r.writePlugin(); err != nil {
			return nil, err
		}

		wrote = append(wrote, pluginDir)
	}

	bugs, err := shipped.ReadFile("monitors/bugs.md")
	if err != nil {
		return nil, err
	}

	for _, first := range []struct{ file, text string }{
		{settings.File, firstConfig},
		{settings.Monitors + "/bugs.md", string(bugs)},
	} {
		err := r.put(first.file, []byte(first.text))
		switch {
		case err == nil:
			wrote = append(wrote, first.file)
		case !errors.Is(err, fs.ErrExist):
			return nil, err
		}

		if err != nil && first.file == settings.File {
			break
		}
	}

	if len(wrote) == 0 {
		return nil, fmt.Errorf("upgrade kiln: %s is of a newer one (%s), and this is %s. To have the plugin of this "+
			"one all the same, delete that folder first", pluginDir, by, r.self)
	}

	return wrote, nil
}

// ToCommit is the command that adds files of kiln's to a commit, from whatever directory. Many projects have git ignore
// .claude/, and git takes a file from there only by force.
func (r *Repo) ToCommit(files ...string) string {
	return "git -C '" + strings.ReplaceAll(r.Top, "'", `'\''`) + "' add --force " + strings.Join(files, " ")
}

// olderThan is whether this kiln is older than the one that wrote a plugin with that stamp.
func (r *Repo) olderThan(by string) bool {
	return by == fromSource || semver.Compare(r.self, by) < 0
}

// outdated says so where main holds another plugin than this kiln writes, and which of the two to upgrade. A project's
// formatter may have changed its spaces, quotes and other signs.
func (r *Repo) outdated(ctx context.Context) error {
	by, err := r.git.MainFile(ctx, stamp)
	if err != nil && !errors.Is(err, git.ErrMissing) {
		return err
	}

	by = strings.TrimSpace(by)
	other := fmt.Errorf("run kiln init: main holds the plugin of an older kiln. Then commit it on main: %s",
		r.ToCommit(pluginDir))
	if r.olderThan(by) {
		other = fmt.Errorf("upgrade kiln: main holds the plugin of a newer one (%s), and this is %s", by, r.self)
	}

	return fs.WalkDir(plugin.Files, ".", func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() {
			held, err := r.git.MainFiles(ctx, path.Join(pluginDir, file))
			for _, h := range held {
				name := path.Base(h)
				_, gone := fs.Stat(plugin.Files, path.Join(file, name))
				if gone != nil && !strings.HasPrefix(name, ".") { // such as .DS_Store
					return other
				}
			}

			return err
		}

		ours, err := plugin.Files.ReadFile(file)
		if err != nil {
			return err
		}

		held, err := r.git.MainFile(ctx, path.Join(pluginDir, file))
		if err != nil && !errors.Is(err, git.ErrMissing) {
			return err
		}

		if worded(held) != worded(string(ours)) {
			return other
		}

		return nil
	})
}

// put writes a new file into the working tree.
func (r *Repo) put(file string, text []byte) error {
	file = filepath.Join(r.Top, file)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}

	f, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}

	_, err = f.Write(text)

	return errors.Join(err, f.Close())
}

// writePlugin puts this kiln's plugin into the working tree, in place of what is there.
func (r *Repo) writePlugin() error {
	if err := os.RemoveAll(filepath.Join(r.Top, pluginDir)); err != nil {
		return err
	}

	err := fs.WalkDir(plugin.Files, ".", func(file string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}

		text, err := plugin.Files.ReadFile(file)
		if err != nil {
			return err
		}

		return r.put(path.Join(pluginDir, file), text)
	})
	if err != nil {
		return err
	}

	return r.put(stamp, []byte(r.self+"\n"))
}

// Shipped names the monitors that kiln ships.
func Shipped() []string {
	files, err := shipped.ReadDir("monitors")
	if err != nil {
		panic(err) // embedded, so it is there
	}

	var names []string
	for _, f := range files {
		names = append(names, strings.TrimSuffix(f.Name(), ".md"))
	}

	return names
}

// Version is the tag or the commit that this kiln was built at, as Go stamps a build with it.
func Version() string {
	if info, ok := debug.ReadBuildInfo(); ok && info.Main.Version != "" {
		return info.Main.Version
	}

	return "of an unknown version"
}

// worded is text without all but its ASCII letters and digits, which a formatter leaves alone.
func worded(text string) string { return unsafe.ReplaceAllString(strings.ToLower(text), "") }
