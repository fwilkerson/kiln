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
	"slices"
	"strings"

	"github.com/fwilkerson/kiln/internal/ask"
	"github.com/fwilkerson/kiln/plugin"
)

// pluginDir is where Claude Code loads a plugin from with nothing to install.
const pluginDir = ".claude/skills/kiln"

//go:embed monitors/*.md
var shipped embed.FS

// gates are the gates that kiln init starts a project with, by a file at its top. The first that fits counts.
var gates = [][2]string{
	{"go.mod", `"go vet ./...", "go test ./..."`},
	{"uv.lock", `"uv run ruff check", "uv run pytest"`},
	{"package.json", `"npm test"`},
	{"Cargo.toml", `"cargo clippy -- -D warnings", "cargo test"`},
	{"Taskfile.yml", `"task test"`},
	{"Makefile", `"make test"`},
}

// Add copies a monitor that kiln ships into the working tree, for the developer to change and commit.
func (r *Repo) Add(monitor string) (file string, err error) {
	text, err := shipped.ReadFile("monitors/" + monitor + ".md")
	if err != nil {
		return "", fmt.Errorf("kiln ships no monitor named %s. It ships %s", monitor, strings.Join(Shipped(), ", "))
	}

	file = path.Join(monitors, monitor+".md")
	if err := r.put(file, text); errors.Is(err, fs.ErrExist) {
		return "", fmt.Errorf("%s is there already. To have it as kiln ships it, delete it first", file)
	} else if err != nil {
		return "", err
	}

	return file, nil
}

// Init writes what a repository needs into its working tree, for the developer to commit: a first kiln.json, the
// monitor bugs, and kiln's plugin. A file of theirs stays as it is, and a project that has its kiln.json gets no
// monitor. The plugin is kiln's own, so Init writes it anew each time.
func (r *Repo) Init() (wrote []string, err error) {
	for _, program := range []string{"claude", "rex"} {
		if _, err := exec.LookPath(program); err != nil {
			return nil, fmt.Errorf("kiln needs %s: %w", program, err)
		}
	}

	if err := os.RemoveAll(filepath.Join(r.Top, pluginDir)); err != nil {
		return nil, err
	}

	err = fs.WalkDir(plugin.Files, ".", func(file string, d fs.DirEntry, err error) error {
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
		return nil, err
	}

	wrote = []string{pluginDir}
	bugs, err := shipped.ReadFile("monitors/bugs.md")
	if err != nil {
		return nil, err
	}

	for _, first := range []struct{ file, text string }{
		{settings, r.firstConfig()},
		{monitors + "/bugs.md", string(bugs)},
	} {
		err := r.put(first.file, []byte(first.text))
		switch {
		case err == nil:
			wrote = append(wrote, first.file)
		case !errors.Is(err, fs.ErrExist):
			return nil, err
		case first.file == settings:
			return wrote, nil
		}
	}

	return wrote, nil
}

// ToCommit is the command that adds files of kiln's to a commit, from whatever directory. Many projects have git ignore
// .claude/, and git takes a file from there only by force.
func (r *Repo) ToCommit(files ...string) string {
	return "git -C '" + strings.ReplaceAll(r.Top, "'", `'\''`) + "' add --force " + strings.Join(files, " ")
}

func (r *Repo) firstConfig() string {
	gate := `"false # name the commands that must pass before work lands"`
	for _, g := range slices.Backward(gates) {
		if _, err := os.Stat(filepath.Join(r.Top, g[0])); err == nil {
			gate = g[1]
		}
	}

	return "{\n  \"gate\": [" + gate + "],\n  \"review\": \"/code-review medium\"\n}\n"
}

// outdated says so where main holds another plugin than this kiln writes, as after an upgrade. A project's
// formatter may have changed its spaces, quotes and other signs.
func (r *Repo) outdated(ctx context.Context) error {
	other := fmt.Errorf("run kiln init after an upgrade: main holds another kiln's plugin. Then commit it on main: %s",
		r.ToCommit(pluginDir))
	return fs.WalkDir(plugin.Files, ".", func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if d.IsDir() {
			held, err := r.list(ctx, path.Join(pluginDir, file))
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

		held, err := r.show(ctx, path.Join(pluginDir, file))
		if err != nil && !errors.Is(err, ask.ErrMissing) {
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

// worded is text without all but its ASCII letters and digits, which a formatter leaves alone.
func worded(text string) string { return unsafe.ReplaceAllString(strings.ToLower(text), "") }
