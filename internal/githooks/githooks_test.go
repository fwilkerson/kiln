package githooks

import (
	"encoding/json"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	files "github.com/fwilkerson/kiln"
	"github.com/fwilkerson/kiln/plugin"
)

// TestFreshCloneChecksItsCommits checks that all checks pass in a clone and as it commits. The gate then says no more than
// jig's one line, and the commit nothing of them. The shell has mise on its PATH, and neither mise's shims nor any tool that mise pins.
func TestFreshCloneChecksItsCommits(t *testing.T) {
	t.Parallel()

	c := newClone(t)
	if said, err := c.gate(t); err != nil || strings.Count(said, "\n") > 1 {
		t.Errorf("the gate gives %v, want it to pass and say one line at most:\n%s", err, said)
	}

	c.put(t, "plugin/workflows/new.js", workflow("log(args);"))

	if said, err := c.commit(t); err != nil || strings.Contains(said, "types") {
		t.Errorf("the commit gives %v, want it to pass its checks and say nothing of them:\n%s", err, said)
	}
}

// TestJobLacksNoToolOfMain checks that the gate refuses a job that took away a tool which the checks need. The job's
// worktree lies in the checkout of main, whose mise.toml still pins that tool.
func TestJobLacksNoToolOfMain(t *testing.T) {
	t.Parallel()
	main := newClone(t)
	main.run(t, "git", "worktree", "add", "--quiet", "-b", "kiln/one", ".kiln/work/one")
	job := clone{dir: filepath.Join(main.dir, ".kiln/work/one"), env: main.env}
	pinned := regexp.MustCompile(`(?m)^.*oxc/oxfmt" = .*\n`)
	job.put(t, "mise.toml", pinned.ReplaceAllString(job.read(t, "mise.toml"), ""))
	job.gateRefuses(t, "oxfmt")
}

// TestMisspelledOptionIsRefused checks that neither a commit nor the gate takes a workflow with a misspelled option.
func TestMisspelledOptionIsRefused(t *testing.T) {
	t.Parallel()
	newClone(t).refuses(t, "agent(\"Look.\", { shema: {} }).then(log);", "new.js(3,", "shema")
}

// TestNothingComesFromNpm checks that no pinned tool comes from npm, and that no file asks for a package of npm's.
func TestNothingComesFromNpm(t *testing.T) {
	t.Parallel()

	for _, file := range []string{"mise.toml", "mise.lock", ".config/mise/conf.d/jig.toml", ".config/mise/mise.lock"} {
		text, err := files.All.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}

		for l := range strings.Lines(string(text)) {
			if strings.Contains(l, "npm:") || strings.Contains(l, "registry.npmjs.org") {
				t.Errorf("%s takes a tool from npm: %s", file, l)
			}
		}
	}

	if _, err := fs.Stat(files.All, "package.json"); err == nil {
		t.Error("the repository holds package.json")
	}
}

// TestPartOfAFileIsNotFixed checks that a commit changes nothing and names the file where the staged part of one needs a
// fix. What is not staged of it stays where it is.
func TestPartOfAFileIsNotFixed(t *testing.T) {
	t.Parallel()

	long := workflow("log([" + strings.Repeat("\"word\", ", 24) + "]);\n\nlog(args);\n\nlog(args);")

	tidy := "package kiln\n\nfunc Alpha() int {\n\treturn 1\n}\n\nfunc Gamma() int {\n\treturn 3\n}\n"
	zeta := "func Zeta() int {\n\treturn 26\n}\n\n"
	for _, test := range []struct{ name, file, staged, old, unstaged string }{
		{"style", "parts.go", strings.Replace(tidy, "func Alpha", zeta+"func Alpha", 1), "\treturn 3",
			"\t// Not staged.\n\treturn 3"},
		{"format", "plugin/workflows/parts.js", long, "log(args);\n\nlog", "log(args);\n\n// Not staged.\nlog"},
		{"plugin", ".claude/skills/kiln/agents/fixer.md", "one\ntwo\n", "two", "not staged\ntwo"},
		// jig stops this one, and the copy of the plugin has to wait for it.
		{"markdown", "plugin/agents/fixer.md", strings.Repeat("word ", 30) + "end\n\ntwo\n", "two", "not staged\ntwo"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			c := newClone(t)
			c.put(t, test.file, test.staged)
			c.run(t, "git", "add", "--all")

			text := strings.Replace(test.staged, test.old, test.unstaged, 1)
			c.put(t, test.file, text)

			staged := c.run(t, "git", "write-tree")
			said, err := c.try(t, "git", "commit", "-m", "feat: change a part")
			if err == nil || !strings.Contains(said, test.file) {
				t.Errorf("the commit gives %v, want it to stop and name %q:\n%s", err, test.file, said)
			}

			if got := c.read(t, test.file); got != text {
				t.Errorf("the file holds this after the commit:\n%s\nwant:\n%s", got, text)
			}

			if diff := c.run(t, "git", "diff", "--cached", strings.TrimSpace(staged)); diff != "" {
				t.Errorf("the hook changed what was staged:\n%s", diff)
			}
		})
	}
}

// TestPluginNamedByItsPathStops checks that a commit which names a file of the plugin, and not its copy, stops and says
// what to do. The same commit with both then holds both.
func TestPluginNamedByItsPathStops(t *testing.T) {
	t.Parallel()
	c := newClone(t)

	const file, twin = "plugin/agents/fixer.md", ".claude/skills/kiln/agents/fixer.md"
	c.put(t, file, "new\n")

	if said, err := c.try(t, "git", "commit", "-m", "feat: change an agent", file); err == nil ||
		!strings.Contains(said, twin) {
		t.Fatalf("the commit gives %v, want it to stop and name %s:\n%s", err, twin, said)
	}

	c.run(t, "git", "commit", "-m", "feat: change an agent", file, twin)

	if got := c.run(t, "git", "show", "HEAD:"+twin) + c.run(t, "git", "status", "--short"); got != "new\n" {
		t.Errorf("after the commit, the copy and what is left to commit are:\n%s", got)
	}
}

// TestPluginShipsOnlyWorkflows checks that no project gets a file that only the checks of this repository need.
func TestPluginShipsOnlyWorkflows(t *testing.T) {
	t.Parallel()

	files, err := fs.ReadDir(plugin.Files, "workflows")
	if err != nil || len(files) == 0 {
		t.Fatalf("the plugin holds %d workflows (%v)", len(files), err)
	}

	for _, f := range files {
		if filepath.Ext(f.Name()) != ".js" {
			t.Errorf("the plugin ships workflows/%s", f.Name())
		}
	}
}

// TestResultsOfOneCheckoutAreRefused checks that a commit stops where a test ties its result to the checkout, and names
// its package alone. A file that is not staged ties none.
func TestResultsOfOneCheckoutAreRefused(t *testing.T) {
	t.Parallel()
	c := newClone(t)
	test := func(does string) string {
		return "package page\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestPage(*testing.T) { " + does + " }\n"
	}

	c.put(t, "free/page_test.go", test("_ = os.Getpid()"))
	c.put(t, "tied/page_test.go", test("_, _ = os.ReadFile(\"../go.mod\")"))

	if said, err := c.commit(t); err == nil || !strings.Contains(said, "kiln/tied\n") || strings.Contains(said, "kiln/free\n") {
		t.Errorf("the commit gives %v, want it to stop and name the package tied alone:\n%s", err, said)
	}

	c.put(t, "tied/page_test.go", test("_ = os.Getpid()"))
	c.run(t, "git", "add", "--all")
	c.put(t, "free/more_test.go", "package page\n")

	if said, err := c.try(t, "git", "commit", "-m", "feat: add pages"); err != nil {
		t.Errorf("the commit fails: %v\n%s", err, said)
	}
}

// TestStaleLockIsNamed checks that the gate refuses a tool that the lock file lacks. It has to name the command that
// helps, and to leave the lock file alone.
func TestStaleLockIsNamed(t *testing.T) {
	t.Parallel()
	c := newClone(t)
	pinned := regexp.MustCompile(`(?m)^"aqua:oxc-project/oxc/oxlint" = ".*"`)
	c.put(t, "mise.toml", pinned.ReplaceAllString(c.read(t, "mise.toml"), `"aqua:oxc-project/oxc/oxlint" = "1.0.0"`))
	c.gateRefuses(t, "mise run lock")
}

// TestStyleIsRepairedOnCommit checks that a commit holds an untidy workflow in the standard style, in both places. It
// holds no other change of the plugin, though the working tree does.
func TestStyleIsRepairedOnCommit(t *testing.T) {
	t.Parallel()
	c := newClone(t)
	c.put(t, "plugin/workflows/new.js", strings.ReplaceAll(workflow("log(args);"), " = ", "  =   "))
	c.run(t, "git", "add", "--all")
	c.put(t, "plugin/agents/fixer.md", "not staged\n")
	c.put(t, "later/later.go", "package later\n")
	c.run(t, "git", "add", "--intent-to-add", "later")

	if said, err := c.try(t, "git", "commit", "-m", "feat: add a workflow"); err != nil {
		t.Fatalf("the commit fails: %v\n%s", err, said)
	}

	for _, dir := range []string{"plugin", ".claude/skills/kiln"} {
		if got := c.run(t, "git", "show", "HEAD:"+dir+"/workflows/new.js"); got != workflow("log(args);") {
			t.Errorf("the commit holds this in %s, want it in the standard style:\n%s", dir, got)
		}

		if got := c.run(t, "git", "show", "HEAD:"+dir+"/agents/fixer.md"); got == "not staged\n" {
			t.Errorf("the commit holds a change in %s that was not staged", dir)
		}
	}
}

// TestTagWaitsForItsJourneys checks that git pushes no release tag while a journey fails with the kiln of that tag. The
// remote holds the commit already. All else goes out without them.
func TestTagWaitsForItsJourneys(t *testing.T) {
	t.Parallel()
	c := newClone(t)

	real := `run = "go run ./internal/journeys"`
	tasks := c.read(t, "mise.toml")
	if !strings.Contains(tasks, real) {
		t.Fatal("mise.toml holds no task for the journeys, so this test puts nothing in its place")
	}

	c.put(t, "mise.toml", strings.Replace(tasks, real, `run = "sh -c 'echo a bug lands in $1; false' sh"`, 1))
	c.run(t, "git", "init", "--quiet", "--bare", "there.git")
	c.run(t, "git", "remote", "add", "origin", "there.git")
	c.run(t, "git", "tag", "--no-sign", "-m", "a release", "v0.2.0")
	c.run(t, "git", "tag", "--no-sign", "-m", "no release", "notes")
	c.run(t, "git", "push", "--set-upstream", "origin", "main", "notes")

	want := "a bug lands in " + c.run(t, "git", "rev-parse", "v0.2.0")
	if said, err := c.try(t, "git", "push", "origin", "v0.2.0"); err == nil || !strings.Contains(said, want) {
		t.Errorf("the push gives %v, want it to stop and say %q:\n%s", err, want, said)
	}
}

// TestUntidyFilesAreRefused checks that the gate refuses files that a commit would have repaired, and repairs none.
func TestUntidyFilesAreRefused(t *testing.T) {
	t.Parallel()

	for name, text := range map[string]string{
		"plugin/workflows/design.js":          strings.ReplaceAll(workflow("log(args);"), " = ", "  =   "),
		"tidy.go":                             "package checks\n\nvar  untidy = 1\n",
		".claude/skills/kiln/agents/fixer.md": "stale\n",
	} {
		t.Run(filepath.Base(name), func(t *testing.T) {
			t.Parallel()
			c := newClone(t)
			c.put(t, name, text)
			c.gateRefuses(t, filepath.Base(name))
		})
	}
}

// TestUnusedVariableIsRefused checks that neither a commit nor the gate takes a workflow with an unused variable.
func TestUnusedVariableIsRefused(t *testing.T) {
	t.Parallel()
	newClone(t).refuses(t, "const lone = args;", "lone", "new.js:3:")
}

// TestWhatTheSandboxLacksIsRefused checks that the gate refuses each call that would fail only once a session runs it.
func TestWhatTheSandboxLacksIsRefused(t *testing.T) {
	t.Parallel()
	c := newClone(t)

	var words []string

	for name, body := range map[string]string{
		"fetch":  "fetch(\"x\");",
		"global": "globalThis.fetch(\"x\");",
		"clock":  "log(`${Date.now()}`);",
		"random": "log(`${Math.random()}`);",
		"load":   "const name = \"node:fs\";\nimport(name).then(log);",
		"list":   "parallel([agent(\"Look.\")]);",
		"loop":   "const runs = [];\nfor (const x of args) runs.push(agent(x));\nparallel(runs);",
	} {
		c.put(t, "plugin/workflows/"+name+".js", workflow(body))
		words = append(words, name+".js")
	}

	c.run(t, "git", "add", "--all")
	c.run(t, "mise", "run", "--locked", "plugin")
	c.run(t, "git", "add", "--all")

	types, _ := c.try(t, "mise", "run", "--locked", "types")
	lint, _ := c.try(t, "mise", "run", "--locked", "lint")
	if !holds(types+lint, words) {
		t.Errorf("the checks miss one of %q:\n%s\n%s", words, types, lint)
	}
}

// clone is a repository with this one's checks and plugin, and none of its other code.
type clone struct {
	dir string
	env []string
}

func (c clone) commit(t *testing.T) (said string, err error) {
	t.Helper()
	c.run(t, "git", "add", "--all")

	return c.try(t, "git", "commit", "-m", "feat: change something")
}

// gate runs the gate of this repository's kiln.json.
func (c clone) gate(t *testing.T) (said string, err error) {
	t.Helper()

	text, err := files.All.ReadFile(".kiln/kiln.json")
	if err != nil {
		t.Fatal(err)
	}

	var config struct{ Gate []string }
	if err := json.Unmarshal(text, &config); err != nil {
		t.Fatal(err)
	}

	return c.try(t, "sh", "-ec", strings.Join(config.Gate, "\n"))
}

// gateRefuses checks that the gate fails on what the clone holds, says each of the words, and changes no file.
func (c clone) gateRefuses(t *testing.T, words ...string) {
	t.Helper()
	c.run(t, "git", "add", "--all")

	said, err := c.gate(t)
	if err == nil || !holds(said, words) {
		t.Errorf("the gate gives %v, want it to refuse with %q:\n%s", err, words, said)
	}

	if changed := c.run(t, "git", "diff") + c.run(t, "git", "ls-files", "--others"); changed != "" {
		t.Errorf("the gate changed files:\n%s", changed)
	}
}

func (c clone) put(t *testing.T, name, text string) {
	t.Helper()

	path := filepath.Join(c.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func (c clone) read(t *testing.T, name string) string {
	t.Helper()

	text, err := os.ReadFile(filepath.Join(c.dir, name))
	if err != nil {
		t.Fatal(err)
	}

	return string(text)
}

// refuses checks that neither a commit nor the gate takes a workflow with that body, and that both say each word.
func (c clone) refuses(t *testing.T, body string, words ...string) {
	t.Helper()
	c.put(t, "plugin/workflows/new.js", workflow(body))

	if said, err := c.commit(t); err == nil || !holds(said, words) {
		t.Errorf("the commit gives %v, want it refused with %q:\n%s", err, words, said)
	}

	c.gateRefuses(t, words...)
}

func (c clone) run(t *testing.T, name string, args ...string) string {
	t.Helper()

	said, err := c.try(t, name, args...)
	if err != nil {
		t.Fatalf("%s %q: %v\n%s", name, args, err, said)
	}

	return said
}

func (c clone) try(t *testing.T, name string, args ...string) (said string, err error) {
	t.Helper()
	// env looks the program up on the clone's PATH.
	cmd := exec.CommandContext(t.Context(), "/usr/bin/env", append([]string{name}, args...)...)
	cmd.Dir, cmd.Env = c.dir, c.env
	text, err := cmd.CombinedOutput()

	return string(text), err
}

func holds(text string, words []string) bool {
	return !slices.ContainsFunc(words, func(w string) bool { return !strings.Contains(text, w) })
}

func newClone(t *testing.T) clone {
	t.Helper()

	c := clone{dir: t.TempDir()}
	for _, name := range []string{".config", "plugin", ".claude/skills"} {
		dir, err := fs.Sub(files.All, name)
		if err != nil {
			t.Fatal(err)
		}

		if err := os.CopyFS(filepath.Join(c.dir, name), dir); err != nil {
			t.Fatal(err)
		}
	}

	for _, name := range []string{".oxlintrc.json", ".rumdl.toml", "go.mod", "go.sum",
		"internal/githooks/elsewhere/main.go", "internal/githooks/pre-push/journeys.go", "internal/githooks/repair/main.go",
		"internal/githooks/staged/staged.go", "internal/githooks/workflow.d.ts",
		"lefthook.yml", "mise.lock", "mise.toml", "tsconfig.json"} {
		text, err := files.All.ReadFile(name)
		if err != nil {
			t.Fatal(err)
		}

		c.put(t, name, string(text))
	}

	mise, err := exec.LookPath("mise")
	if err != nil {
		t.Fatal(err)
	}

	bin := t.TempDir()
	if err := os.Symlink(mise, filepath.Join(bin, "mise")); err != nil {
		t.Fatal(err)
	}

	// The clone is no part of the commit or the task that may run this test.
	c.env = slices.DeleteFunc(os.Environ(), func(v string) bool {
		return strings.HasPrefix(v, "GIT_") || strings.HasPrefix(v, "LEFTHOOK") || strings.HasPrefix(v, "__MISE") ||
			strings.HasPrefix(v, "MISE_TASK") || strings.HasPrefix(v, "MISE_LOCKED")
	})

	c.env = append(c.env, "PATH="+bin+":/usr/bin:/bin")
	c.run(t, "mise", "exec", "--locked", "--", "go", "mod", "tidy") // it holds little of the code
	c.run(t, "git", "init", "--quiet", "-b", "main")
	c.run(t, "git", "config", "user.name", "Test")
	c.run(t, "git", "config", "user.email", "test@example.com")
	c.run(t, "git", "config", "commit.gpgsign", "false")
	c.run(t, "git", "add", "--all")
	c.run(t, "git", "commit", "--quiet", "-m", "chore: start")
	c.run(t, "mise", "run", "--locked", "hooks")

	return c
}

// workflow is a workflow in the standard style, with body on its third line.
func workflow(body string) string {
	return "export const meta = { name: \"new\", description: \"New\" };\n\n" + body + "\n"
}
