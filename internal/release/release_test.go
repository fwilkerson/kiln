package main

import (
	"debug/buildinfo"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	files "github.com/fwilkerson/kiln"
)

// TestBuildMakesWhatTheReadmeLinks checks that the README's link and commands get the kiln of the release for each Mac.
// Once a release is out, it is too late to find that a name or a folder differs.
func TestBuildMakesWhatTheReadmeLinks(t *testing.T) {
	t.Parallel()

	folder := t.TempDir()
	if err := build(t.Context(), tagged(t, "v0.2.0"), "v0.2.0", folder); err != nil {
		t.Fatal(err)
	}

	readme := served(t, folder)

	for _, arch := range []string{"amd64", "arm64"} {
		dir := t.TempDir()

		program, err := fetch(t.Context(), readme, arch, dir)
		if err != nil {
			t.Fatal(err)
		}

		if !strings.Contains(readme, "sudo mv "+strings.Replace(rel(t, dir, program), arch, "arm64", 1)+" ") {
			t.Errorf("the README does not move %s, where the archive has kiln", rel(t, dir, program))
		}

		info, err := buildinfo.ReadFile(program)
		if err != nil {
			t.Fatal(err)
		}

		for _, s := range info.Settings {
			if s.Key == "GOARCH" && s.Value != arch {
				t.Errorf("the archive for %s holds a kiln for %s", arch, s.Value)
			}
		}
	}
}

// TestBuildRefusesAnotherVersion checks that no release gets a kiln that names another version than the release does.
func TestBuildRefusesAnotherVersion(t *testing.T) {
	t.Parallel()

	checkout := tagged(t, "v0.2.0")
	if err := os.WriteFile(filepath.Join(checkout, "LICENSE"), []byte("changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	if err := build(t.Context(), checkout, "v0.2.0", t.TempDir()); err == nil || !strings.Contains(err.Error(), "dirty") {
		t.Errorf("a build with a change gives %v, want it to name the version that it built", err)
	}
}

// TestFetchRefusesAnotherSum checks that an archive which is not what checksums.txt says stops the try.
func TestFetchRefusesAnotherSum(t *testing.T) {
	t.Parallel()

	folder := t.TempDir()
	for name, text := range map[string]string{
		"kiln_darwin_arm64.tar.gz": "cut off",
		checksums:                  strings.Repeat("0", 64) + "  kiln_darwin_arm64.tar.gz\n",
	} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	if _, err := fetch(t.Context(), served(t, folder), "arm64", t.TempDir()); err == nil ||
		!strings.Contains(err.Error(), "another sum") {
		t.Errorf("fetch gives %v, want it to refuse the sum", err)
	}
}

// TestWorksFindsABrokenKiln checks that the try passes a kiln that does its work, and none that only ends well.
func TestWorksFindsABrokenKiln(t *testing.T) {
	t.Parallel()

	const (
		help     = "help) echo 'This is kiln v0.2.0.' ;;\n"
		settings = "mkdir .kiln; echo {} >.kiln/kiln.json\n"
		plugin   = "mkdir -p .claude/skills/kiln; echo v0.2.0 >.claude/skills/kiln/.version\n"
	)

	for name, test := range map[string]struct{ cases, want string }{
		"works":           {help + "init) " + settings + plugin + ";;", ""},
		"another version": {"help) echo 'This is kiln v0.1.0.' ;;\ninit) " + settings + plugin + ";;", "v0.1.0"},
		"init fails":      {help + "init) echo no room; exit 1 ;;", "no room"},
		"no settings":     {help + "init) " + plugin + ";;", "no settings"},
		"no plugin":       {help + "init) " + settings + ";;", "no plugin"},
		"starts rex":      {help + "init) rex new || exit 1\n" + settings + plugin + ";;", "init: exit status 1"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			program := filepath.Join(t.TempDir(), "kiln")
			if err := os.WriteFile(program, []byte("#!/bin/sh\ncase $1 in\n"+test.cases+"\nesac\n"), 0o755); err != nil {
				t.Fatal(err)
			}

			err := works(t.Context(), program, "v0.2.0")
			if (err == nil) != (test.want == "") || err != nil && !strings.Contains(err.Error(), test.want) {
				t.Errorf("works gives %v, want %q", err, test.want)
			}
		})
	}
}

func rel(t *testing.T, dir, file string) string {
	t.Helper()

	name, err := filepath.Rel(dir, file)
	if err != nil {
		t.Fatal(err)
	}

	return name
}

// served serves the files of a folder as those of the latest release, and returns the README with links to there.
func served(t *testing.T, folder string) (readme string) {
	t.Helper()

	const latest = "/fwilkerson/kiln/releases/latest/download/"

	server := httptest.NewServer(http.StripPrefix(latest, http.FileServer(http.Dir(folder))))
	t.Cleanup(server.Close)

	text, err := files.All.ReadFile("README.md")
	if err != nil {
		t.Fatal(err)
	}

	return strings.ReplaceAll(string(text), "https://github.com", server.URL)
}

// tagged makes a checkout of a tag, with a small program in the place of kiln.
func tagged(t *testing.T, version string) (dir string) {
	t.Helper()

	dir = t.TempDir()
	for name, text := range map[string]string{
		"go.mod":           "module example.com/kiln\n\ngo 1.27\n",
		"cmd/kiln/main.go": "package main\n\nfunc main() {}\n",
		"LICENSE":          "license\n",
		"README.md":        "readme\n",
	} {
		file := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			t.Fatal(err)
		}

		if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	for _, args := range [][]string{
		{"init", "--quiet"},
		{"add", "--all"},
		{"-c", "user.name=Test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false",
			"commit", "--quiet", "-m", "feat: start"},
		{"tag", "--no-sign", version},
	} {
		if _, err := command(t.Context(), dir, nil, "git", args...); err != nil {
			t.Fatal(err)
		}
	}

	return dir
}
