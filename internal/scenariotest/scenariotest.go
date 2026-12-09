// Package scenariotest runs kiln's acceptance tests. Each is a testscript file that runs kiln on a scratch
// repository, with a scripted claude as the model.
//
//	func TestMain(m *testing.M) { scenariotest.Main(m) }
//
//	func TestAT1(t *testing.T) { scenariotest.Run(t, "testdata/at1.txtar") }
//
//	func TestUAT(t *testing.T) { scenariotest.RunAll(t, "testdata") }
//
// Run runs one script, for a spec's test N. RunAll runs each script of each feature, testdata/<feature>/*.txtar. Repo
// makes a script's scratch repository for a test that runs kiln from Go, as internal/crash's does. Main builds kiln
// with the build tags it is given.
//
// This script lands a spec x, with one scripted build session and one audit:
//
//	exec kiln queue x
//	exec kiln fire
//	stdout '^x: landed on main'
//	grep 'Built x' .claude-calls/build/1/1/stream.jsonl
//
//	-- claude.json --
//	{
//	  "build": {"1": {"1": [
//	    {"tool": {"name": "Bash", "input": {"command": "cp -R \"$WORK/_given/x/.\" ."}}},
//	    {"result": {"result": "Built x."}}
//	  ]}},
//	  "audit": {"1": {"1": [{"result": {"audit": {"read": 1}}}]}}
//	}
//	-- .kiln/specs/x.md --
//	### 1. X answers
//
//	- **Given**: nothing.
//	- **When**: X is called.
//	- **Then**: it answers 42.
//	-- _given/x/x.go --
//	package scratch
//
//	func X() int { return 42 }
//
// The script runs in a scratch repository, with the scripted claude in place of the real one:
//
//	$WORK/                       the main checkout, on main; its first commit holds what the script brings
//	  claude.json                the scripted claude's steps, a ClaudeScript, by role, attempt and call
//	  _given/                    the work a session copies in, which that commit and Go's ./... leave out
//	  .claude-calls/<role>/<attempt>/<call>/
//	                             each call's record, in the files that ClaudeCallFile and its kin name
//	$WORK-home/                  HOME, so kiln's worktrees and caches are the script's own; its git config is
//	                             hometest's, with no automatic maintenance
//
//	PATH              kiln, built from cmd/kiln, then claude, the scripted one, await, exits and subreaper
//	KILN_REPO         the checkout of kiln the test runs in, for a script that works on kiln's own repository
//	KILN_CACHE        kiln's directory under the user's cache directory of HOME: Library/Caches/kiln on macOS,
//	                  .cache/kiln on Linux
//	GOCACHE           the developer's, with GOMODCACHE and GOPATH; Go runs offline, as GOPROXY=off,
//	                  GOTOOLCHAIN=local and GOFLAGS=-buildvcs=false say
//	GOFLAGS           -trimpath too, so a gate reuses what another script's gate compiled and vetted, from
//	                  another directory
//	SCENARIOTEST_PID  the test process, whose end ends each await and scripted claude
//
// Each script has a stand-in for Claude's API, so no script asks the network. A Go test built on Repo has it too:
//
//	ANTHROPIC_BASE_URL   a listener of the test process, at http://127.0.0.1:<port>/<the script's $WORK>
//	.tmp/offline         while this file exists under $WORK, the listener closes each request with no reply
//
// The listener replies 404 to each other request. A script takes the connection away with exec touch .tmp/offline,
// and gives it back with rm .tmp/offline.
//
// A script waits for an event with await, never with a count of tries or a sleep. Only the test's deadline bounds the
// wait, so a loaded machine makes a script slow, never wrong:
//
//	exec await .tmp/fixing                 until the file exists
//	exec await .tmp/mon.out '^x: waits'    until a line of the file matches
//
// await is on the PATH of kiln, of its sessions and of its gates too. A scripted step or a gate waits the same way.
// await looks at its file every 20 ms. A scripted claude has no limit of its own. Every await and scripted claude
// ends once the test process ends, so none outlives the run. On Linux, or where kqueue cannot watch the test
// process, each await and scripted claude polls it once a second.
//
// On Linux, a script runs a command under subreaper, which makes itself a subreaper and exits as the command did. An
// orphan that kiln did not adopt then lives on as the child of subreaper, as under systemd. So the script fails for
// a kiln that leaves an orphan:
//
//	[!linux] skip
//	exec subreaper kiln fire
//
// A script expects kiln to fail through exits, which passes when its program ends with the status named:
//
//	exec exits 2 kiln queue                a usage error
//	exec exits 1 kiln fire &fire&          a refusal, or a kiln that kill -INT fire cuts short
//
// A program that a signal ends has the status sh reports, 128 plus the signal's number. exits passes SIGINT and SIGTERM
// on to the program. Run and RunAll refuse a script that runs kiln under ! exec or ? exec, which accept any status.
//
// The scripted claude speaks as claude -p --output-format stream-json --verbose, and reads its prompt on standard
// input. An audit's result names audit, and the scripted claude writes that reply in the form of kiln's
// contract. A call with no -p is an interactive session, as kiln tend starts one. Its last argument is its first
// message, which its record keeps as the prompt. It prints no stream, and its tools run with the settings Claude
// Code reads for the developer.
//
// Main refuses to run any test, exiting 2, when the first claude on the PATH is not the scripted one. A real claude
// would call the model. Main also starts /bin/zsh -l once, under a seeded HOME. It refuses too when that shell's
// first claude is not the scripted one.
//
// Each script runs with SHELL=/bin/zsh and no ZDOTDIR, so a login shell reads only the .zprofile of the script's
// HOME. [hometest.Seed] writes that file, which exports the PATH above. A script adds lines to $HOME/.zprofile for a
// login shell that exports more.
//
// A script brings only what its Given names. One that brings anything under .kiln/ gets the rest of a Go project that
// kiln builds:
//
//   - .kiln/kiln.json gets each of three keys it lacks. They are acceptanceTests, as acceptance/{spec}/, gate, as go
//     vet and go test, and rounds, as 1. With that gate comes go.mod, for the module example.com/scratch.
//   - Each agent's file it lacks: a build agent, a verify agent and an audit, each a line of prompt. The audit has
//     the tools Read, Grep, Glob and Bash.
//   - A spec under .kiln/specs/ that holds only its acceptance tests, from "### 1." on, gets the other sections of
//     /shape's template, empty, and Status Approved. It is spec N, by its name's place among the script's specs.
//   - Each check, gauge and command under .kiln/monitors/ gets the executable bit, as kiln runs each by its path.
//
// A script drives a full-screen program in a pseudo-terminal, such as kiln's terminal UI. Its commands are term, keys,
// click, wheel, screen and color. No sandboxed session can open a pseudo-terminal, so term skips such a script inside
// one. It skips only where SANDBOX_RUNTIME is set, as Claude Code's sandbox sets it. Elsewhere the script fails.
package scenariotest

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/fwilkerson/kiln/internal/hometest"
	"github.com/rogpeppe/go-internal/testscript"
	"github.com/rogpeppe/go-internal/txtar"
)

// Main runs the tests of m, with kiln and the scripted claude first on the PATH. Call it from TestMain. kiln is built
// with tags, such as crash, the tag package crash reads. Main first drops the variables that would aim git at another
// repository, as [hometest.DropGitVars] says.
func Main(m *testing.M, tags ...string) {
	hometest.DropGitVars()
	os.Unsetenv("ZDOTDIR")
	testscript.Main(tests{m, strings.Join(tags, ",")}, map[string]func(){
		"claude": func() { os.Exit(claudeMain()) },
		"await":  func() { os.Exit(awaitMain()) },
		"exits":  func() { os.Exit(exitsMain()) },
		// subreaper runs on Linux alone.
		"subreaper": func() { os.Exit(subreaperMain()) },
	})
}

type tests struct {
	m    *testing.M
	tags string
}

// goEnv holds Go's caches, which each script shares with the developer, since a script's Go runs offline.
var goEnv = map[string]string{}

func (t tests) Run() int {
	// testscript puts its commands first on the PATH. A claude elsewhere would be the real one, which calls the model.
	first := filepath.SplitList(os.Getenv("PATH"))[0]
	if claude, err := exec.LookPath("claude"); err != nil || filepath.Dir(claude) != first {
		fmt.Fprintf(os.Stderr, "scenariotest: the first claude on PATH is %q, not the harness's own: %v\n", claude, err)
		return 2
	}

	bin, err := os.MkdirTemp("", "kiln-bin-")
	if err != nil {
		fmt.Fprintln(os.Stderr, "scenariotest:", err)
		return 2
	}

	defer os.RemoveAll(bin)

	if err := buildKiln(bin, t.tags); err != nil {
		fmt.Fprintln(os.Stderr, "scenariotest:", err)
		return 2
	}

	os.Setenv("PATH", bin+string(filepath.ListSeparator)+os.Getenv("PATH"))
	if err := loginClaude(first); err != nil {
		fmt.Fprintln(os.Stderr, "scenariotest:", err)
		return 2
	}

	if err := readGoEnv(); err != nil {
		fmt.Fprintln(os.Stderr, "scenariotest:", err)
		return 2
	}

	return t.m.Run()
}

// buildKiln builds kiln into bin with tags as build tags, and lists kiln's source files in kilnSource.
func buildKiln(bin, tags string) error {
	build := exec.Command("go", "build", "-tags", tags, "-o", filepath.Join(bin, "kiln"), kilnCommand)
	if out, err := build.CombinedOutput(); err != nil {
		return fmt.Errorf("building kiln: %w\n%s", err, out)
	}

	var err error
	kilnSource, err = sourceOf(kilnCommand, tags)
	return err
}

// readGoEnv sets goEnv to Go's caches, and kilnRepo to the module's directory.
func readGoEnv() error {
	names := []string{"GOCACHE", "GOMODCACHE", "GOPATH"}
	out, err := exec.Command("go", append([]string{"env"}, names...)...).Output()
	if err != nil {
		return fmt.Errorf("go env: %w", err)
	}

	for i, value := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		goEnv[names[i]] = value
	}

	mod, err := exec.Command("go", "env", "GOMOD").Output()
	if err != nil {
		return fmt.Errorf("go env GOMOD: %w", err)
	}

	kilnRepo = filepath.Dir(strings.TrimSpace(string(mod)))
	return nil
}

const kilnCommand = "github.com/fwilkerson/kiln/cmd/kiln"

// kilnRepo is the checkout of kiln the test runs in.
var kilnRepo string

// kilnSource is each file the kiln on the PATH is built from, but Go's own packages.
var kilnSource []string

// sourceOf lists the Go and embedded files that pkg is built from with tags. It lists its dependencies' too, but
// none of Go's own packages.
func sourceOf(pkg, tags string) ([]string, error) {
	format := `{{if not .Standard}}{{range .GoFiles}}{{$.Dir}}/{{.}}
{{end}}{{range .EmbedFiles}}{{$.Dir}}/{{.}}
{{end}}{{end}}`
	out, err := exec.Command("go", "list", "-tags", tags, "-deps", "-f", format, pkg).Output()
	if err != nil {
		return nil, fmt.Errorf("listing the source of %s: %w", pkg, err)
	}

	return strings.Fields(string(out)), nil
}

// readSource reads kilnSource once. go test caches a test by its binary, and by the files it opens while it runs.
// The scripts run a kiln built apart. Since the test reads kiln's source, go test drops the cached result when kiln
// changes.
var readSource = sync.OnceValue(func() error {
	for _, p := range kilnSource {
		if _, err := os.ReadFile(p); err != nil {
			return err
		}
	}

	return nil
})

// Run runs the script in file, beside the other tests that call Run or RunAll.
func Run(t *testing.T, file string) {
	run(t, testscript.Params{Files: []string{file}})
}

// RunAll runs each script at dir/<feature>/<scenario>.txtar as the test <feature>/<scenario>, beside the others.
// As with go, a feature whose name starts with . or _ is skipped, such as the .claude a session's shell leaves.
func RunAll(t *testing.T, dir string) {
	features, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal("scenariotest:", err)
	}

	for _, feature := range features {
		if strings.HasPrefix(feature.Name(), ".") || strings.HasPrefix(feature.Name(), "_") {
			continue
		}

		t.Run(feature.Name(), func(t *testing.T) {
			run(t, testscript.Params{Dir: filepath.Join(dir, feature.Name())})
		})
	}
}

func run(t *testing.T, scripts testscript.Params) {
	t.Parallel()
	if len(goEnv) == 0 {
		t.Fatal("scenariotest: this package's TestMain must call scenariotest.Main(m)")
	}

	if err := readSource(); err != nil {
		t.Fatal("scenariotest:", err)
	}

	refuseUnstated(t, scripts)
	waits := screenWaits(t)
	scripts.Setup = func(env *testscript.Env) error { return setUp(env, waits) }
	scripts.RequireExplicitExec, scripts.Cmds = true, terminalCommands
	testscript.Run(t, scripts)
}

// Repo makes the scratch repository a script would run in, for a test that runs kiln from Go. The txtar archive at
// file holds its files. Repo answers the main checkout, $WORK, and the environment of each command run there. Repo
// runs no line of the archive's comment. t's temporary directory holds the repository.
func Repo(t *testing.T, file string) (work string, env []string) {
	if len(goEnv) == 0 {
		t.Fatal("scenariotest: this package's TestMain must call scenariotest.Main(m)")
	}

	if err := readSource(); err != nil {
		t.Fatal("scenariotest:", err)
	}

	ar, err := txtar.ParseFile(file)
	if err != nil {
		t.Fatal("scenariotest:", err)
	}

	work = filepath.Join(t.TempDir(), "work")
	for _, f := range append(ar.Files, txtar.File{Name: ".tmp/.keep"}) {
		p := filepath.Join(work, f.Name)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal("scenariotest:", err)
		}

		if err := os.WriteFile(p, f.Data, 0o644); err != nil {
			t.Fatal("scenariotest:", err)
		}
	}

	env = []string{"PATH=" + os.Getenv("PATH"), "WORK=" + work, "TMPDIR=" + filepath.Join(work, ".tmp")}
	setenv := func(name, value string) { env = append(env, name+"="+value) }
	if err := ready(work, setenv, func() []string { return env }); err != nil {
		t.Fatal(err)
	}

	return work, env
}

// ready makes the scratch repository at work, whose files the script brought, and sets each variable its commands
// run with. vars answers the variables set so far.
func ready(work string, setenv func(name, value string), vars func() []string) error {
	home := work + "-home"
	if err := os.MkdirAll(home, 0o755); err != nil {
		return err
	}

	if err := hometest.Seed(home); err != nil {
		return err
	}

	setenv("HOME", home)
	setenv("SHELL", "/bin/zsh")
	for name, value := range goEnv {
		setenv(name, value)
	}

	setenv("GOTOOLCHAIN", "local")
	setenv("GOPROXY", "off")
	setenv("GOFLAGS", "-buildvcs=false -trimpath")
	setenv("KILN_REPO", kilnRepo)
	setenv("KILN_CACHE", filepath.Join(userCache(home), "kiln"))
	setenv(testPIDEnv, strconv.Itoa(os.Getpid()))
	api, err := apiURL(work)
	if err != nil {
		return fmt.Errorf("scenariotest: starting the stand-in for Claude's API: %w", err)
	}

	setenv("ANTHROPIC_BASE_URL", api)
	if err := seed(work); err != nil {
		return err
	}

	if err := checkScript(work); err != nil {
		return err
	}

	excluded := strings.Join([]string{"/" + ClaudeScriptFile, "/" + ClaudeCallsDir + "/", "/" + givenDir + "/"}, `\n`)
	script := "git init --quiet -b main && git config user.name kiln-test && " +
		"git config user.email kiln-test@example.com && printf '" + excluded + `\n' >>.git/info/exclude && ` +
		"git add -A && git commit --quiet --allow-empty -m start"
	cmd := exec.Command("/bin/sh", "-c", script)
	cmd.Dir, cmd.Env = work, vars()
	if out, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("scenariotest: making the scratch repository: %w\n%s", err, out)
	}

	return nil
}

// userCache answers the directory that [os.UserCacheDir] answers for home, where XDG_CACHE_HOME is unset.
func userCache(home string) string {
	if runtime.GOOS == "darwin" {
		return filepath.Join(home, "Library", "Caches")
	}

	return filepath.Join(home, ".cache")
}

// loginClaude answers an error unless /bin/zsh -l finds claude first in first, the harness's own directory. The
// shell starts under a HOME that [hometest.Seed] filled, as a script's does.
func loginClaude(first string) error {
	home, err := os.MkdirTemp("", "scenariotest-home-")
	if err != nil {
		return err
	}

	defer os.RemoveAll(home)

	if err := hometest.Seed(home); err != nil {
		return err
	}

	cmd := exec.Command("/bin/zsh", "-l", "-c", "command -v claude")
	cmd.Env = []string{"HOME=" + home, "SHELL=/bin/zsh", "PATH=/usr/bin:/bin:/usr/sbin:/sbin"}
	out, err := cmd.Output()
	if claude := strings.TrimSpace(string(out)); err != nil || filepath.Dir(claude) != first {
		return fmt.Errorf("the first claude on the PATH of a login shell is %q, not the harness's own: %v", claude, err)
	}

	return nil
}

// screenWaits answers the context that ends a script's waits for its screen. It ends as testscript ends a script's
// commands, two grace periods before t's deadline, each 5% of the time left. A wait's failure then shows the screen.
func screenWaits(t *testing.T) context.Context {
	deadline, ok := t.Deadline()
	if !ok {
		return context.Background()
	}

	ctx, cancel := context.WithDeadline(context.Background(), deadline.Add(-time.Until(deadline)/10))
	t.Cleanup(cancel)
	return ctx
}

// givenDir holds the files a scripted session copies in, which the repository leaves out.
const givenDir = "_given"

func setUp(env *testscript.Env, waits context.Context) error {
	if err := ready(env.WorkDir, env.Setenv, func() []string { return env.Vars }); err != nil {
		return err
	}

	t := &terminal{skip: env.T().Skip, waits: waits}
	for _, kv := range env.Vars {
		name, _, _ := strings.Cut(kv, "=")
		t.names = append(t.names, name)
	}

	env.Values[terminalKey{}] = t
	return nil
}
