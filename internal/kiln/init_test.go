package kiln

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fwilkerson/kiln/internal/settings"
	"github.com/fwilkerson/kiln/internal/shell"
	"github.com/fwilkerson/kiln/plugin"
)

// TestAnotherKilnsPlugin checks that a developer hears which is older, their kiln or the plugin on main. kiln init
// leaves a newer plugin alone.
func TestAnotherKilnsPlugin(t *testing.T) {
	onPath(t, "claude", "rex")

	const (
		before = "v0.0.0-20261227204421-bf22bf9aaaaa"
		after  = "v0.0.0-20261227205936-ee798a5aaaaa+dirty"
		fixer  = pluginDir + "/agents/fixer.md"
	)

	r, _ := shop(t, settings.Config{Gate: []string{"true"}}, "")
	for _, c := range []struct{ mine, by, want string }{
		{after, before, "run kiln init"},
		{before, after, "upgrade kiln"},
		{after, "", "run kiln init"},
		{after, fromSource, "upgrade kiln"},
	} {
		commit(t, r.Top, map[string]string{fixer: "another\n", stamp: c.by + "\n"})

		r.self = c.mine
		if err := r.outdated(t.Context()); err == nil || !strings.HasPrefix(err.Error(), c.want) {
			t.Errorf("kiln %s says %v of the plugin of kiln %s, want %q", c.mine, err, c.by, c.want)
		}

		_, err := r.Init()
		text, _ := os.ReadFile(filepath.Join(r.Top, fixer))
		if newer := c.want == "upgrade kiln"; newer != (err != nil) || newer != (string(text) == "another\n") {
			t.Errorf("kiln init of %s over the plugin of %s gives %v, and leaves %.20q", c.mine, c.by, err, text)
		}
	}

	mustGit(t, r.Top, "rm", "--quiet", settings.File)

	if wrote, err := r.Init(); err != nil || !slices.Equal(wrote, []string{settings.File}) {
		t.Errorf("beside a newer plugin, and without settings, kiln init wrote %q (%v)", wrote, err)
	}

	r.self = before
	mustGit(t, r.Top, "rm", "--quiet", "-r", "--force", pluginDir)

	if _, err := r.Init(); err != nil {
		t.Fatal(err)
	}

	if by, err := os.ReadFile(filepath.Join(r.Top, stamp)); string(by) != before+"\n" {
		t.Errorf("kiln init of %s stamps the plugin with %q (%v)", before, by, err)
	}
}

// TestInitAgain checks what kiln init writes where a part of it is there. It brings back no monitor that the developer
// deleted.
func TestInitAgain(t *testing.T) {
	onPath(t, "claude", "rex")

	const bugs = settings.Monitors + "/bugs.md"
	for _, c := range []struct {
		gone string
		want []string
	}{
		{settings.File, []string{pluginDir, settings.File}},
		{bugs, []string{pluginDir}},
	} {
		r, _ := repoWithJob(t)
		if wrote, err := r.Init(); err != nil || !slices.Equal(wrote, []string{pluginDir, settings.File, bugs}) {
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

	r, _ := shop(t, settings.Config{Gate: []string{"true"}}, "")
	if err := os.CopyFS(filepath.Join(r.Top, pluginDir), plugin.Files); err != nil {
		t.Fatal(err)
	}

	text, err := plugin.Files.ReadFile("agents/fixer.md")
	if err != nil {
		t.Fatal(err)
	}

	const fixer = pluginDir + "/agents/fixer.md"
	mustGit(t, r.Top, "add", pluginDir)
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

	mustGit(t, r.Top, "rm", "--quiet", "-r", pluginDir)
	mustGit(t, r.Top, "commit", "--quiet", "-m", "chore: drop the plugin")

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

// onPath puts programs that do nothing on the PATH.
func onPath(t *testing.T, programs ...string) {
	t.Helper()

	bin := t.TempDir()
	for _, program := range programs {
		if err := os.WriteFile(filepath.Join(bin, program), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func scriptIn(t *testing.T, dir, text string) error {
	t.Helper()

	var said strings.Builder

	err := shell.Run(t.Context(), dir, "set -e; "+text, &said, &said)
	t.Log(said.String())

	return err
}
