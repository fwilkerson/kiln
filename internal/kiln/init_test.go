package kiln

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fwilkerson/kiln/plugin"
)

// TestInitAgain checks what kiln init writes where a part of it is there. It brings back no monitor that the developer
// deleted.
func TestInitAgain(t *testing.T) {
	bin := t.TempDir()
	for _, program := range []string{"claude", "rex"} {
		if err := os.WriteFile(filepath.Join(bin, program), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	const bugs = monitors + "/bugs.md"
	for _, c := range []struct {
		gone string
		want []string
	}{
		{settings, []string{pluginDir, settings}},
		{bugs, []string{pluginDir}},
	} {
		r, _ := repoWithJob(t)
		if wrote, err := r.Init(); err != nil || !slices.Equal(wrote, []string{pluginDir, settings, bugs}) {
			t.Fatalf("the first kiln init wrote %q (%v)", wrote, err)
		}

		if err := os.Remove(filepath.Join(r.Top, c.gone)); err != nil {
			t.Fatal(err)
		}

		if wrote, err := r.Init(); err != nil || !slices.Equal(wrote, c.want) {
			t.Errorf("without %s, kiln init wrote %q (%v), want %q", c.gone, wrote, err, c.want)
		}
	}
}

// TestMainLacksThePlugin checks that kiln starts nothing where no session would have its plugin, and says why. It also
// tells the plugin of another version, but not one that a formatter changed.
func TestMainLacksThePlugin(t *testing.T) {
	t.Parallel()
	r, _ := shop(t, Config{Gate: []string{"true"}}, "")
	if err := os.CopyFS(filepath.Join(r.Top, pluginDir), plugin.Files); err != nil {
		t.Fatal(err)
	}

	text, err := plugin.Files.ReadFile("agents/fixer.md")
	if err != nil {
		t.Fatal(err)
	}

	const fixer = pluginDir + "/agents/fixer.md"
	run(t, r.Top, "add", pluginDir)
	commit(t, r.Top, map[string]string{fixer: strings.ReplaceAll(string(text), " ", "\n*"), pluginDir + "/a": ""})
	if err := r.outdated(t.Context()); err != nil {
		t.Errorf("a plugin that a formatter changed gives %v", err)
	}

	commit(t, r.Top, map[string]string{fixer: "old\n"})
	if err := r.outdated(t.Context()); err == nil || !strings.Contains(err.Error(), "run kiln init") {
		t.Errorf("the plugin of another kiln gives %v, want to hear of kiln init", err)
	}

	commit(t, r.Top, map[string]string{fixer: string(text), pluginDir + "/skills/gone/SKILL.md": "old\n"})
	if err := r.outdated(t.Context()); err == nil {
		t.Error("a skill that kiln no longer ships goes unseen")
	}

	run(t, r.Top, "rm", "--quiet", "-r", pluginDir)
	run(t, r.Top, "commit", "--quiet", "-m", "chore: drop the plugin")
	_, err = r.Run(t.Context(), "bugs")
	if err == nil || !strings.Contains(err.Error(), r.ToCommit(pluginDir)) {
		t.Errorf("without the plugin on main, kiln run gives %v, want the command that adds it", err)
	}
}

// TestOpenRefuses checks that kiln says what is missing in a repository where it cannot work, and writes nothing there.
func TestOpenRefuses(t *testing.T) {
	t.Parallel()
	const noMain, noCheckout = "no commit there", "a checkout of its own"
	for _, c := range []struct{ name, script, at, want string }{
		{"no repository", "mkdir shop", "shop", "found none"},
		{"no commit", "git init -q -b main shop", "shop", noMain},
		{"another main branch", "git init -q -b master shop; cd shop; $commit", "shop", noMain},
		{"a submodule", "git init -q -b main one; (cd one; $commit); git init -q -b main shop; cd shop; $commit; " +
			"git -c protocol.file.allow=always submodule --quiet add ../one", "shop/one", noCheckout},
		{"a bare repository", "git init -q -b main one; (cd one; $commit); git clone -q --bare one one.git; " +
			"git -C one.git worktree add -q ../shop main", "shop", noCheckout},
		{"a bare repository in another", "git init -q -b main .; $commit; git clone -q --bare . one.git; " +
			"git -C one.git worktree add -q ../shop main", "shop", noCheckout},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			script := strings.ReplaceAll(c.script, "$commit",
				"git -c user.name=a -c user.email=a@b -c commit.gpgsign=false commit -q --allow-empty -m first")
			if err := scriptIn(t, dir, script); err != nil {
				t.Fatal(err)
			}

			_, err := Open(t.Context(), filepath.Join(dir, c.at))
			if err == nil || !strings.Contains(err.Error(), c.want) {
				t.Errorf("got %v, want %q in it", err, c.want)
			}

			_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, _ error) error {
				if d != nil && d.Name() == "kiln" {
					t.Errorf("kiln wrote %s", path)
				}

				return nil
			})
		})
	}
}

func scriptIn(t *testing.T, dir, text string) error {
	t.Helper()
	var said strings.Builder
	err := script(t.Context(), dir, "set -e; "+text, &said, &said)
	t.Log(said.String())
	return err
}
