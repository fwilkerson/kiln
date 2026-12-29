// Package landingtest makes a small project for tests, with a job at work in it whose work is to land.
package landingtest

import (
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/fixture"
	"github.com/fwilkerson/kiln/internal/git"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/job/jobtest"
	"github.com/fwilkerson/kiln/internal/settings"
)

// Job is the ID of the job in a [Project]. Its monitor is bugs, and it is for the report bugs/gone.md.
const Job = "bugs-gone"

// Fixed holds the files that a session commits to fix the bug, for [Commit]: it adds page.go and deletes the report.
var Fixed = map[string]string{"page.go": "package shop\n", "bugs/gone.md": ""}

// AssignSpec makes the job of a [Project] one that builds a spec of main, instead of one that fixes its report. The job
// keeps its ID. Its branch is rebased on main, and its session has read the specs and reports that main holds now.
func AssignSpec(t *testing.T, top, spec string) {
	t.Helper()
	MustGit(t, filepath.Join(top, job.Worktree(Job)), "rebase", "--quiet", "main")

	repo, err := git.Find(t.Context(), top)
	if err != nil {
		t.Fatal(err)
	}

	read, err := repo.Versions(t.Context(), git.Main, settings.Specs, settings.Reports)
	if err != nil {
		t.Fatal(err)
	}

	err = Book(t, top).Update(t.Context(), func(b *book.Book) error {
		jobtest.Set(t, JobIn(t, b, Job), func(j *job.Facts) {
			j.From, j.Item, j.Spec, j.Source, j.Read = strings.TrimSuffix(path.Base(spec), ".md"), "", true, spec, read
		})

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// Book is the book of a project, where kiln keeps it.
func Book(t *testing.T, top string) *book.Store {
	t.Helper()
	return book.New(filepath.Join(top, ".git", "kiln"), nil)
}

// Commit writes files in a checkout and commits them. It deletes those with no text.
func Commit(t *testing.T, dir string, files map[string]string) {
	t.Helper()

	for name, text := range files {
		if text == "" {
			MustGit(t, dir, "rm", "--quiet", name)
			continue
		}

		Put(t, dir, name, text)
		MustGit(t, dir, "add", name)
	}

	MustGit(t, dir, "commit", "--quiet", "-m", "chore: change files")
}

// CommitConfig commits c to main as kiln.json. Rounds is 1 if c does not set it. It does not add kiln's plugin, which a
// test of package kiln has to do itself.
func CommitConfig(t *testing.T, top string, c settings.Config) {
	t.Helper()

	c.Rounds = max(c.Rounds, 1)

	text, err := json.Marshal(c)
	if err != nil {
		t.Fatal(err)
	}

	Commit(t, top, map[string]string{settings.File: string(text)})
}

// ConfiguredProject makes a repository with a job at work on a bug report, as [Project] does. It then commits
// kiln.json, the monitor bugs and more files to main, so the job's branch is behind main. monitorKeys are more lines
// for the front matter of that monitor.
func ConfiguredProject(t *testing.T, c settings.Config, monitorKeys string, more map[string]string) (top string) {
	t.Helper()
	top = t.TempDir()

	fixture.Copy(t, top, fmt.Sprintf("%+v %q %q", c, monitorKeys, more), func(t *testing.T, top string) {
		t.Helper()
		copyProject(t, top)
		CommitConfig(t, top, c)

		monitorKeys := "---\ncheck: git ls-files 'bugs/*.md'\neach: line\n" + monitorKeys
		files := map[string]string{settings.Monitors + "/bugs.md": monitorKeys + "---\nFix {{found}}.\n"}
		maps.Copy(files, more)
		Commit(t, top, files)
	})

	return top
}

// Git runs git as the developer or a session does.
func Git(ctx context.Context, dir string, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	// A commit hook runs the tests with GIT_DIR set, and git would then change the repository of the commit.
	cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "GIT_") })

	var failed strings.Builder

	cmd.Stderr = &failed

	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %q: %w: %s%s", args, err, failed.String(), out)
	}

	return strings.TrimSuffix(string(out), "\n"), nil
}

// JobIn returns a job of the book, for a test to change.
func JobIn(t *testing.T, b *book.Book, id string) *job.Job {
	t.Helper()

	j, err := b.Job(id)
	if err != nil {
		t.Fatal(err)
	}

	return j
}

// MustGit runs [Git], and fails the test if git fails.
func MustGit(t *testing.T, dir string, args ...string) {
	t.Helper()

	if _, err := Git(t.Context(), dir, args...); err != nil {
		t.Fatal(err)
	}
}

// Project makes a repository with one bug report, and a job of the monitor bugs at work on it. It returns the top
// folder.
func Project(t *testing.T) (top string) {
	t.Helper()
	top = t.TempDir()
	copyProject(t, top)

	return top
}

// Put writes a file.
func Put(t *testing.T, dir, name, text string) {
	t.Helper()

	path := filepath.Join(dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// copyProject puts a [Project] in top.
func copyProject(t *testing.T, top string) {
	t.Helper()
	fixture.Copy(t, top, "project", makeProject)
}

func makeProject(t *testing.T, top string) {
	t.Helper()
	MustGit(t, top, "init", "--quiet", "--template=", "-b", "main")

	for key, value := range map[string]string{"user.name": "Test", "user.email": "test@example.com",
		"commit.gpgsign": "false", "maintenance.auto": "false"} {
		MustGit(t, top, "config", key, value)
	}

	Commit(t, top, map[string]string{"bugs/gone.md": "# Gone\n"})
	MustGit(t, top, "worktree", "add", "--quiet", "-b", "kiln/"+Job, job.Worktree(Job), "main")

	repo, err := git.Find(t.Context(), top)
	if err != nil {
		t.Fatal(err)
	}

	read, err := repo.Versions(t.Context(), git.Main, settings.Reports)
	if err != nil {
		t.Fatal(err)
	}

	jobs := Book(t, top)
	if err := jobs.MakeDir(); err != nil {
		t.Fatal(err)
	}

	err = jobs.Update(t.Context(), func(b *book.Book) error {
		b.Add(jobtest.New(t, job.Facts{ID: Job, From: "bugs", Item: "bugs/gone.md", Source: "bugs/gone.md",
			State: job.Working, Read: read}))

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
