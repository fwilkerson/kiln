package main

import (
	"context"
	"crypto/sha256"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	files "github.com/fwilkerson/kiln"
)

// The README names these two ways to install kiln.
var (
	archiveURL = regexp.MustCompile(`https?://\S+/kiln_darwin_arm64\.tar\.gz`)
	goPackage  = regexp.MustCompile(`go install (\S+)@latest`)
)

// fetch gets the archive for a Mac with that processor from where the README says, checks its sum, and unpacks it in
// dir. It returns the path of the kiln in it.
func fetch(ctx context.Context, readme, arch, dir string) (program string, err error) {
	url := strings.ReplaceAll(archiveURL.FindString(readme), "arm64", arch)
	if url == "" {
		return "", fmt.Errorf("the README links no archive as %s does", archiveURL)
	}

	base, name := path.Split(url)

	packed, err := get(ctx, url)
	if err != nil {
		return "", err
	}

	sums, err := get(ctx, base+checksums)
	if err != nil {
		return "", err
	}

	if line := fmt.Sprintf("%x  %s\n", sha256.Sum256(packed), name); !strings.Contains(string(sums), line) {
		return "", fmt.Errorf("%s has another sum than %s says, which holds\n%s\nwant\n%s", url, checksums, sums, line)
	}

	archive := filepath.Join(dir, name)
	if err := os.WriteFile(archive, packed, 0o644); err != nil {
		return "", err
	}

	if _, err := command(ctx, dir, nil, "tar", "-xzf", archive); err != nil {
		return "", err
	}

	return exec.LookPath(filepath.Join(dir, strings.TrimSuffix(name, ".tar.gz"), "kiln"))
}

func get(ctx context.Context, url string) ([]byte, error) {
	ask, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}

	answer, err := http.DefaultClient.Do(ask)
	if err != nil {
		return nil, err
	}

	defer answer.Body.Close()

	if answer.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("%s: %s", url, answer.Status)
	}

	return io.ReadAll(answer.Body)
}

// install has Go install that version of kiln in dir, and returns its path. The README says @latest, which Go's proxy
// may take some minutes to know of. Go checks the sum itself.
func install(ctx context.Context, readme, version, dir string) (program string, err error) {
	found := goPackage.FindStringSubmatch(readme)
	if found == nil {
		return "", fmt.Errorf("the README has no command as %s", goPackage)
	}

	_, err = command(ctx, dir, []string{"GOBIN=" + dir}, "go", "install", found[1]+"@"+version)

	return filepath.Join(dir, "kiln"), err
}

// try gets a published kiln in both ways that the README has, and checks that each one works.
func try(ctx context.Context, version string) error {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	temp, err := os.MkdirTemp("", "kiln-try-")
	if err != nil {
		return err
	}

	defer os.RemoveAll(temp)

	readme, err := files.All.ReadFile("README.md")
	if err != nil {
		return err
	}

	program, err := fetch(ctx, string(readme), runtime.GOARCH, temp)
	if err == nil {
		err = works(ctx, program, version)
	}

	if err != nil {
		return fmt.Errorf("the built kiln of the latest release: %w", err)
	}

	program, err = install(ctx, string(readme), version, temp)
	if err == nil {
		err = works(ctx, program, version)
	}

	if err != nil {
		return fmt.Errorf("the kiln that Go installs: %w", err)
	}

	fmt.Printf("kiln %s names its version and sets up a new project, both as built and from go install\n", version)

	return nil
}

// works checks that a kiln names this version, and sets up a new project with its plugin. kiln init only looks whether
// Rex and Claude Code are installed, so stand-ins that fail take their place.
func works(ctx context.Context, program, version string) error {
	said, err := command(ctx, "", nil, program, "help")
	if err != nil {
		return err
	}

	if want := "This is kiln " + version + "."; !strings.Contains(said, want) {
		lines := strings.Split(strings.TrimSpace(said), "\n")
		return fmt.Errorf("its help ends with %q, want %q", lines[len(lines)-1], want)
	}

	dir, err := os.MkdirTemp("", "kiln-try-")
	if err != nil {
		return err
	}

	defer os.RemoveAll(dir)

	project, bin := filepath.Join(dir, "shop"), filepath.Join(dir, "bin")
	if err := os.Mkdir(bin, 0o755); err != nil {
		return err
	}

	for _, name := range []string{"claude", "rex"} {
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\nexit 1\n"), 0o755); err != nil {
			return err
		}
	}

	for _, args := range [][]string{
		{"init", "--quiet", "-b", "main", project},
		{"-C", project, "-c", "user.name=Try", "-c", "user.email=try@example.com", "-c", "commit.gpgsign=false",
			"commit", "--quiet", "--allow-empty", "-m", "chore: start"},
	} {
		if _, err := command(ctx, dir, nil, "git", args...); err != nil {
			return err
		}
	}

	env := []string{"PATH=" + bin + string(filepath.ListSeparator) + os.Getenv("PATH")}
	if _, err := command(ctx, project, env, program, "init"); err != nil {
		return err
	}

	for _, left := range []string{".kiln/kiln.json", ".claude/skills/kiln/.version"} {
		if _, err := os.Stat(filepath.Join(project, left)); err != nil {
			return fmt.Errorf("kiln init ends well, and leaves a file out: %w", err)
		}
	}

	return nil
}
