package kiln

import (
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
	return file, r.put(file, text)
}

// Init writes what a repository needs into its working tree, for the developer to commit: a first kiln.json, the
// monitor bugs, and kiln's plugin. A file of theirs stays as it is. The plugin is kiln's own, so Init writes it anew
// each time.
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

	config := ".kiln/kiln.json"
	switch err := r.put(config, []byte(r.firstConfig())); {
	case errors.Is(err, fs.ErrExist):
		return []string{pluginDir}, nil
	case err != nil:
		return nil, err
	}

	file, err := r.Add("bugs")
	return []string{pluginDir, config, file}, err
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
