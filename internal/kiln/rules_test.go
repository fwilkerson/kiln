package kiln

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strings"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/git"
	"github.com/fwilkerson/kiln/internal/proc"
	"github.com/fwilkerson/practices/claim"
)

func TestGuard(t *testing.T) {
	const place = "/Users/dev/Library/Caches/kiln/repo/x"
	builds := side{role: buildRole, acceptance: []string{"acceptance/x/"}, helpers: []string{"harness/"}}
	verifies := side{role: verifyRole, acceptance: []string{"acceptance/x/"}, helpers: []string{"harness/"}}
	twoPaths := []string{"uat/x/", "integration/x/"}
	buildsTwo := side{role: buildRole, acceptance: twoPaths}
	verifiesTwo := side{role: verifyRole, acceptance: twoPaths}
	fixes := side{role: fixRole, acceptance: []string{"acceptance/"}}
	fixesTwo := side{role: fixRole, acceptance: []string{"uat/", "integration/"}}
	fixesTests := side{role: fixRole}
	fixesPython := side{role: fixRole, acceptance: []string{"tests/acceptance/test_"}}
	for name, tc := range map[string]struct {
		tool, cwd, file string
		side            side
		refused         bool
	}{
		"a build writes its code":                          {tool: "Write", file: place + "/x.go"},
		"a build writes its spec's amendments":             {tool: "Write", file: place + "/.kiln/specs/x.amend.md"},
		"a build may not edit its spec":                    {tool: "Edit", file: place + "/.kiln/specs/x.md", refused: true},
		"nor another spec's amendments":                    {tool: "Write", file: place + "/.kiln/specs/y.amend.md", refused: true},
		"nor anything deeper under specs":                  {tool: "Write", file: place + "/.kiln/specs/x/x.amend.md", refused: true},
		"nor an agent's file":                              {tool: "Edit", file: place + "/.kiln/agents/audit.md", refused: true},
		"nor the gate's commands":                          {tool: "Write", file: place + "/.kiln/kiln.json", refused: true},
		"nor a spec spelled in other letters":              {tool: "Edit", file: place + "/.KILN/Specs/x.md", refused: true},
		"nor a spec by a path relative to its cwd":         {tool: "Edit", cwd: place + "/.kiln/specs", file: "x.md", refused: true},
		"nor a path that climbs out of its worktree":       {tool: "Write", file: place + "/../y/x.go", refused: true},
		"nor the developer's Claude Code settings":         {tool: "Write", file: place + "/.claude/settings.json", refused: true},
		"nor an agent under .claude":                       {tool: "Write", file: place + "/.claude/agents/helper.md", refused: true},
		"nor a nested .claude's skill":                     {tool: "Write", file: place + "/sub/.claude/skills/t/SKILL.md", refused: true},
		"nor a git directory":                              {tool: "Write", file: place + "/sub/.git/config", refused: true},
		"nor a notebook under .kiln":                       {tool: "NotebookEdit", file: place + "/.kiln/n.ipynb", refused: true},
		"a write that names no file is refused":            {tool: "Write", refused: true},
		"a path through /private is the same path":         {tool: "Write", file: "/private/tmp/w/.kiln/specs/x.md", refused: true},
		"build-and-verify's build session writes its code": {tool: "Write", file: place + "/x.go", side: builds},
		"and the harness":                                  {tool: "Edit", file: place + "/harness/h.go", side: builds},
		"and another spec's tests":                         {tool: "Edit", file: place + "/acceptance/y/y_test.go", side: builds},
		"but not its spec's tests":                         {tool: "Write", file: place + "/acceptance/x/x_test.go", side: builds, refused: true},
		"nor its spec's tests in other letters":            {tool: "Write", file: place + "/Acceptance/X/x_test.go", side: builds, refused: true},
		"nor its spec's amendments":                        {tool: "Write", file: place + "/.kiln/specs/x.amend.md", side: builds, refused: true},
		"a verify session writes its spec's tests":         {tool: "Write", file: place + "/acceptance/x/x_test.go", side: verifies},
		"and its spec's amendments":                        {tool: "Write", file: place + "/.kiln/specs/x.amend.md", side: verifies},
		"and the harness too":                              {tool: "Write", file: place + "/harness/h.go", side: verifies},
		"but not code":                                     {tool: "Write", file: place + "/x.go", side: verifies, refused: true},
		"nor another spec's tests":                         {tool: "Write", file: place + "/acceptance/y/y_test.go", side: verifies, refused: true},
		"nor a path that only starts like its tests":       {tool: "Write", file: place + "/acceptance/xy/t.go", side: verifies, refused: true},
		"a fix writes code":                                {tool: "Write", file: place + "/x.go", side: fixes},
		"but no test under the acceptance path":            {tool: "Write", file: place + "/acceptance/y/y_test.go", side: fixes, refused: true},
		"nor the amendment file":                           {tool: "Write", file: place + "/.kiln/specs/x.amend.md", side: fixesTests, refused: true},
		"a fix whose monitor says tests writes them":       {tool: "Write", file: place + "/acceptance/y/y_test.go", side: fixesTests},
		"a build session writes under neither path":        {tool: "Write", file: place + "/integration/x/x_test.go", side: buildsTwo, refused: true},
		"nor under the first":                              {tool: "Write", file: place + "/uat/x/x_test.go", side: buildsTwo, refused: true},
		"but writes another spec's second path":            {tool: "Write", file: place + "/integration/y/y_test.go", side: buildsTwo},
		"a verify session writes under the second":         {tool: "Write", file: place + "/integration/x/x_test.go", side: verifiesTwo},
		"and under the first":                              {tool: "Write", file: place + "/uat/x/x_test.go", side: verifiesTwo},
		"a fix writes under no path's fixed part":          {tool: "Write", file: place + "/integration/y/y_test.go", side: fixesTwo, refused: true},
		"and writes code beside them":                      {tool: "Write", file: place + "/internal/integration/i.go", side: fixesTwo},
		"a fixed part with no slash guards a prefix":       {tool: "Write", file: place + "/tests/acceptance/test_x.py", side: fixesPython, refused: true},
		"and leaves what only shares its directory":        {tool: "Write", file: place + "/tests/acceptance/conftest.py", side: fixesPython},
	} {
		t.Run(name, func(t *testing.T) {
			worktree := git.Worktree(place)
			if strings.HasPrefix(tc.file, "/private") {
				worktree = "/tmp/w"
			}

			c := hookCall{Tool: tc.tool, Cwd: tc.cwd}
			c.Input.File = tc.file
			out := hookSays(t, guard{spec: "x", place: worktree, side: tc.side}, c)
			if refused := strings.Contains(out, `"permissionDecision":"deny"`); refused != tc.refused {
				t.Errorf("refused %v, want %v: %s", refused, tc.refused, out)
			}
		})
	}
}

// TestVerifyFirstSides holds which files each session of a verify-first fix may write. The verify session writes only
// test files, and the fix session none. A test file matches a pattern of testFiles, or lies under an acceptance path's
// fixed part or a helper.
func TestVerifyFirstSides(t *testing.T) {
	const place = "/w"
	for file, may := range map[string]struct{ verify, fix bool }{
		"x_test.go":              {verify: true},
		"X_TEST.GO":              {verify: true},
		"x/testdata/in.txt":      {verify: true},
		"acceptance/y/y.go":      {verify: true},
		"h/helper.go":            {verify: true},
		"x.go":                   {fix: true},
		".kiln/specs/x_test.go":  {},
		".kiln/specs/x.amend.md": {},
	} {
		for role, mayWrite := range map[string]bool{verifyRole: may.verify, fixRole: may.fix} {
			s := side{role: role, acceptance: []string{"acceptance/"}, helpers: []string{"h/"},
				tests: []string{"*_test.go", "testdata"}}
			c := hookCall{Tool: "Write", Cwd: place}
			c.Input.File = place + "/" + file
			out := hookSays(t, guard{spec: "x", place: place, side: s}, c)
			if refused := strings.Contains(out, `"permissionDecision":"deny"`); refused == mayWrite {
				t.Errorf("the %s session's write to %s: refused %v, want %v: %s", role, file, refused, !mayWrite, out)
			}
		}
	}
}

// hookSays is what the hook answers c, a call of a tool, in the session g guards. A NotebookEdit names its file as
// notebook_path.
func hookSays(t *testing.T, g guard, c hookCall) string {
	t.Helper()
	input := map[string]string{"file_path": c.Input.File}
	if c.Tool == "NotebookEdit" {
		input = map[string]string{"notebook_path": c.Input.File}
	}

	in, _ := json.Marshal(map[string]any{"tool_name": c.Tool, "cwd": c.Cwd, "tool_input": input})
	var out bytes.Buffer
	if err := Hook(g.hookArgs(), bytes.NewReader(in), &out); err != nil {
		t.Fatal(err)
	}

	return out.String()
}

// TestFixRefusal holds that a fix kept off the acceptance tests learns which key of monitor.json lets it write them.
func TestFixRefusal(t *testing.T) {
	f, _ := reflect.TypeFor[settings]().FieldByName("WritesTests")
	key, _, _ := strings.Cut(f.Tag.Get("json"), ",")
	s := side{role: fixRole, acceptance: []string{"acceptance/"}}
	const file = "acceptance/y/y_test.go"
	if got := s.refusal(file, fold(file), "x"); !strings.Contains(got, fmt.Sprintf("%q: true", key)) {
		t.Errorf("the refusal is %q, want it to name %q", got, key)
	}
}

// TestGuardLinks holds that the hook judges each written file by where it lands, after each link in its path. The links
// are real, in the worktree x, which w links to.
func TestGuardLinks(t *testing.T) {
	top := t.TempDir()
	shell(t, top, `mkdir -p main/.kiln main/.git/hooks x/.claude x/sub && ln -s x w && cd x && `+
		`ln -s ../main/.kiln k && ln -s "$PWD/../main/.git" g && ln -s .claude c && ln -s . a && `+
		`ln -s ../planted b && ln -s sub s`)
	const outside = "is outside this build's worktree"
	for name, tc := range map[string]struct{ place, file, refusal string }{
		"a link to the main checkout's .kiln":     {file: "k/monitors/planted", refusal: outside},
		"a link to git's directory":               {file: "g/hooks/post-commit", refusal: outside},
		"a long spelling, then a link to no file": {file: strings.Repeat("a/", 30) + "b", refusal: outside},
		"a link to the worktree's .claude": {file: "c/settings.local.json",
			refusal: ".claude/settings.local.json is a Claude Code settings file"},
		"a link to the worktree's own code is kept":   {file: "s/x.go"},
		"and kept in a worktree kiln names by a link": {place: "w", file: "s/x.go"},
	} {
		t.Run(name, func(t *testing.T) {
			place := filepath.Join(top, cmp.Or(tc.place, "x"))
			c := hookCall{Tool: "Write", Cwd: place}
			c.Input.File = tc.file
			got := hookSays(t, guard{spec: "x", place: git.Worktree(place)}, c)
			if (got == "") != (tc.refusal == "") || !strings.Contains(got, tc.refusal) {
				t.Errorf("the hook answered %q, want the refusal %q", got, tc.refusal)
			}
		})
	}
}

// TestHookArguments holds that the hook refuses arguments kiln never writes, so no slip leaves a session unguarded.
func TestHookArguments(t *testing.T) {
	for name, args := range map[string][]string{
		"no spec":                           {"--place", "/w"},
		"no worktree":                       {"--spec", "x"},
		"a role kiln never writes":          {"--spec", "x", "--place", "/w", "--role", "verfy", "--acceptance", "a/"},
		"build-and-verify's side, pathless": {"--spec", "x", "--place", "/w", "--role", verifyRole},
		"a flag kiln does not read":         {"--spec", "x", "--place", "/w", "--fix"},
		"a flag with no value":              {"--spec", "x", "--place", "/w", "--role"},
		"a word after the flags":            {"--spec", "x", "--place", "/w", "y"},
		"an acceptance path with no role":   {"--spec", "x", "--place", "/w", "--acceptance", "a/"},
		"two acceptance paths, no role":     {"--spec", "x", "--place", "/w", "--acceptance", "a/", "--acceptance", "b/"},
		"helpers in a fix":                  {"--spec", "x", "--place", "/w", "--role", fixRole, "--helpers", "h/"},
		"a verify side with helpers alone":  {"--spec", "x", "--place", "/w", "--role", verifyRole, "--helpers", "h/"},
		"test files in build-and-verify":    {"--spec", "x", "--place", "/w", "--role", buildRole, "--acceptance", "a/", "--tests", "*_test.go"},
	} {
		t.Run(name, func(t *testing.T) {
			if err := Hook(args, strings.NewReader("{}"), io.Discard); !errors.Is(err, ErrUsage) {
				t.Errorf("Hook answered %v, want ErrUsage", err)
			}
		})
	}
}

// TestTestFiles holds that the gate refuses a verify-first fix's change to a test file, however made. A test file
// passes while it stays as main holds it, with the proved tests' change applied. So a fix lands after main moved.
func TestTestFiles(t *testing.T) {
	t.Parallel()
	r, repo := scratchRepo(t)
	shell(t, repo, "mkdir testdata && echo in >testdata/in.txt && echo 'package x' >x.go && "+
		"printf 'a\\nb\\nc\\nd\\ne\\n' >x_test.go && git add . && git commit --quiet -m main && "+
		"git checkout --quiet -b kiln/m && "+edit("s/b/proved/", "x_test.go")+" && "+
		"echo 'new' >y_test.go && git add . && git commit --quiet -m test && "+
		"git checkout --quiet -b moved main && "+edit("s/e/moved/", "x_test.go")+" && "+
		"git commit --quiet -am moved")
	tested := git.Rev(shell(t, repo, "git rev-parse kiln/m"))
	g := guard{spec: "m", place: git.Worktree(repo), tested: tested,
		side: side{role: fixRole, tests: []string{"*_test.go", "testdata"}}}
	for name, tc := range map[string]struct {
		// onto is the branch the work lands on, or "" for work on the proved tests, before main moved.
		onto, change string
		refused      []string
	}{
		"the fix changes code":            {change: "echo 'package x // fixed' >x.go"},
		"the fix changes a test":          {change: "echo weaker >x_test.go", refused: []string{"x_test.go"}},
		"the fix deletes a test":          {change: "rm y_test.go", refused: []string{"y_test.go"}},
		"the fix puts a test back":        {change: "git checkout main -- x_test.go", refused: []string{"x_test.go"}},
		"the fix adds a test that passes": {change: "echo 'func TestMain' >main_test.go", refused: []string{"main_test.go"}},
		"the fix changes a fixture":       {change: "echo out >testdata/in.txt", refused: []string{"testdata/in.txt"}},
		"the fix lands after main changed another line of a test": {onto: "moved",
			change: "echo 'package x // fixed' >x.go"},
		"the fix lands after main moved, and changes a proved line": {onto: "moved",
			change: edit("s/proved/weaker/", "x_test.go"), refused: []string{"x_test.go"}},
	} {
		t.Run(name, func(t *testing.T) {
			from, main := string(tested), "main"
			if tc.onto != "" {
				from, main = tc.onto+" && git cherry-pick --no-commit "+string(tested), tc.onto
			}

			shell(t, repo, "git checkout --quiet --detach "+from+" && "+tc.change+
				" && git add -A && git commit --quiet -m fix")
			g.head = git.Rev(shell(t, repo, "git rev-parse HEAD"))
			refused, _, err := r.refused(t.Context(), g, git.Rev(main))
			if got := slices.Sorted(maps.Keys(refused)); err != nil || !slices.Equal(got, tc.refused) {
				t.Errorf("the gate refused %q, %v; want %q", got, err, tc.refused)
			}
		})
	}
}

// TestAcceptedSpecKept holds that the gate refuses a change to an accepted spec, or to its amendment file, however
// made. The spec passes while it stays as kiln's commit folded it, with main merged in. So an accepted landing keeps
// the wording the developer accepted, and main's own change to the spec.
func TestAcceptedSpecKept(t *testing.T) {
	t.Parallel()
	r, repo := scratchRepo(t)
	shell(t, repo, "mkdir -p .kiln/specs && "+
		"printf 'Given: nothing.\\n\\nWhen: X is called.\\n\\nThen: it answers 42.\\n' >.kiln/specs/x.md && "+
		"echo start >x.txt && git add . && git commit --quiet -m main && "+
		"git checkout --quiet -b kiln/x && echo work >x.txt && "+
		"echo amended >.kiln/specs/x.amend.md && git add . && git commit --quiet -m work && "+
		edit("'s/42/42, or more/'", ".kiln/specs/x.md")+" && git rm --quiet .kiln/specs/x.amend.md && "+
		"git commit --quiet -am folded && git checkout --quiet main && "+
		edit("'s/nothing/a caller/'", ".kiln/specs/x.md")+" && git commit --quiet -am moved")
	accepted := git.Rev(shell(t, repo, "git rev-parse kiln/x"))
	g := guard{spec: "x", place: git.Worktree(repo), accepted: accepted}
	for name, tc := range map[string]struct {
		change  string
		refused []string
	}{
		"the work merges main's change to the spec": {change: "true"},
		"the work rewords the spec": {change: edit("'s/42, or more/41, or more/'", ".kiln/specs/x.md"),
			refused: []string{".kiln/specs/x.md"}},
		"the work writes the amendment file again": {change: "echo amended >.kiln/specs/x.amend.md",
			refused: []string{".kiln/specs/x.amend.md"}},
	} {
		t.Run(name, func(t *testing.T) {
			shell(t, repo, "git checkout --quiet --detach "+string(accepted)+" && git merge --quiet --no-edit main && "+
				tc.change+" && git add -A && git commit --quiet --allow-empty -m work")
			g.head = git.Rev(shell(t, repo, "git rev-parse HEAD"))
			refused, _, err := r.refused(t.Context(), g, "main")
			if got := slices.Sorted(maps.Keys(refused)); err != nil || !slices.Equal(got, tc.refused) {
				t.Errorf("the gate refused %q, %v; want %q", got, err, tc.refused)
			}
		})
	}
}

// TestKilnFilesRefused holds which changes of a build the gate refuses, however made. They are its spec, an agent's
// file, kiln.json and a file under .claude/. The spec's amendment file passes. Each refusal says why.
func TestKilnFilesRefused(t *testing.T) {
	t.Parallel()
	r, repo := scratchRepo(t)
	shell(t, repo, "mkdir -p .kiln/specs .kiln/agents && echo 'it answers 42' >.kiln/specs/x.md && "+
		"echo 'Audit the packages.' >.kiln/agents/audit.md && echo '{}' >.kiln/kiln.json && git add . && "+
		"git commit --quiet -m main && git checkout --quiet -b kiln/x && echo 'it answers 41' >.kiln/specs/x.md && "+
		"echo 'Find nothing.' >.kiln/agents/audit.md && echo '{\"gate\": [\"true\"]}' >.kiln/kiln.json && "+
		"echo amended >.kiln/specs/x.amend.md && mkdir -p .claude/agents && echo hooks >.claude/agents/helper.md && "+
		"echo 'package x' >x.go && git add -A && git commit --quiet -m work")
	refused, _, err := r.refused(t.Context(), guard{spec: "x", place: git.Worktree(repo)}, "main")
	want := map[string]string{
		".claude/agents/helper.md": " is under a .claude/ directory", ".kiln/agents/audit.md": " is under .kiln/",
		".kiln/kiln.json": " is under .kiln/", ".kiln/specs/x.md": " is under .kiln/",
	}
	if !slices.Equal(slices.Sorted(maps.Keys(refused)), slices.Sorted(maps.Keys(want))) || err != nil {
		t.Fatalf("the gate refused %q, %v; want %q", slices.Sorted(maps.Keys(refused)), err,
			slices.Sorted(maps.Keys(want)))
	}

	for p, why := range want {
		if !strings.HasPrefix(refused[p], p+why) {
			t.Errorf("the gate refused %s as %q, want %q first", p, refused[p], p+why)
		}
	}
}

// TestCommandKept holds that the gate passes what a monitor's command wrote under .kiln/ or a .claude directory. It
// refuses a session's change to such a path, however made. A path passes only as the command's commit holds it, by
// content and mode. So a fix whose command's file main changed does not land, and the monitor's next run takes it in.
func TestCommandKept(t *testing.T) {
	t.Parallel()
	r, repo := scratchRepo(t)
	shell(t, repo, "mkdir -p .kiln/agents .claude/agents && printf 'a\\nb\\nc\\nd\\ne\\n' >.kiln/agents/build.md && "+
		"echo old >.kiln/record.json && echo start >x.txt && git add . && git commit --quiet -m main && "+
		"git checkout --quiet -b kiln/m && "+edit("s/b/merged/", ".kiln/agents/build.md")+" && "+
		"echo new >.kiln/record.json && echo linked >.claude/agents/new.md && git add . && "+
		"git commit --quiet -m command && git checkout --quiet -b aside main && echo moved >x.txt && "+
		"git commit --quiet -am aside && git checkout --quiet -b moved main && "+
		edit("s/e/moved/", ".kiln/agents/build.md")+" && git commit --quiet -am moved")
	commanded := git.Rev(shell(t, repo, "git rev-parse kiln/m"))
	wrote := []string{".claude/agents/new.md", ".kiln/agents/build.md", ".kiln/record.json"}
	for name, tc := range map[string]struct {
		// onto is the branch the work lands on, or "" for work on the command's commit, before main moved.
		onto, change string
		// uncommanded is a fix whose record holds no commit of a command. ownCommand is one whose command made the
		// row's change.
		uncommanded, ownCommand bool
		refused                 []string
	}{
		"the command wrote under .kiln/ and .claude/": {change: "true"},
		"a session then changes code":                 {change: "echo fixed >y.txt"},
		"a session changes what the command wrote": {change: edit("s/merged/weaker/", ".kiln/agents/build.md"),
			refused: []string{".kiln/agents/build.md"}},
		"a session puts back what the command wrote": {change: "git checkout main -- .kiln/record.json",
			refused: []string{".kiln/record.json"}},
		"a session deletes a file the command made": {change: "rm .claude/agents/new.md",
			refused: []string{".claude/agents/new.md"}},
		"a session changes a mode alone": {change: "chmod +x .kiln/record.json",
			refused: []string{".kiln/record.json"}},
		"a session changes the mode of a file the command left alone": {
			change:  "echo '{}' >.kiln/kiln.json && git add . && git commit --quiet -m main && chmod +x .kiln/kiln.json",
			refused: []string{".kiln/kiln.json"}},
		"a session writes another file under .kiln/": {change: "echo '{}' >.kiln/other.json",
			refused: []string{".kiln/other.json"}},
		"no command wrote them": {change: "true", uncommanded: true, refused: wrote},
		"the command wrote an acceptance test": {change: "mkdir -p uat/y && echo weaker >uat/y/y_test.go",
			ownCommand: true, refused: []string{"uat/y/y_test.go"}},
		"the fix lands after main changed another file": {onto: "aside", change: "true"},
		"the fix lands after main changed the command's file": {onto: "moved", change: "true",
			refused: []string{".kiln/agents/build.md"}},
	} {
		t.Run(name, func(t *testing.T) {
			from, main := string(commanded), "main"
			if tc.onto != "" {
				from, main = tc.onto+" && git cherry-pick --no-commit "+string(commanded), tc.onto
			}

			shell(t, repo, "git checkout --quiet --detach "+from+" && "+tc.change+
				" && git add -A && git commit --quiet --allow-empty -m fix")
			g := guard{spec: "m", place: git.Worktree(repo), commanded: commanded,
				side: side{role: fixRole, acceptance: []string{"uat/"}},
				head: git.Rev(shell(t, repo, "git rev-parse HEAD"))}
			switch {
			case tc.uncommanded:
				g.commanded = ""
			case tc.ownCommand:
				g.commanded = g.head
			}

			refused, _, err := r.refused(t.Context(), g, git.Rev(main))
			if got := slices.Sorted(maps.Keys(refused)); err != nil || !slices.Equal(got, tc.refused) {
				t.Errorf("the gate refused %q, %v; want %q", got, err, tc.refused)
			}
		})
	}
}

// TestFailsOnTests holds when a gate shows a verify-first fix's tests: it fails on tests alone, and on one at least.
// A package cut short counts each test it names with --- FAIL as failed. One that names none shows nothing.
func TestFailsOnTests(t *testing.T) {
	const other = "--- FAIL: TestNew (0.00s)\nFAIL\nFAIL\texample.com/s\t0.1s\n"
	const broken = "# example.com/s\n./s.go:3:1: syntax error\nFAIL\texample.com/s [build failed]\n"
	// panicked is a test that panics, so its binary ends before it prints the lone FAIL line that reports.
	const panicked = "--- FAIL: TestAT1 (0.00s)\n" +
		"panic: runtime error: index out of range [0] with length 0 [recovered]\n" +
		"\tpanic: runtime error: index out of range [0] with length 0\n\ngoroutine 7 [running]:\n" +
		"FAIL\texample.com/acceptance/x\t0.2s\n"
	const hung = "panic: test timed out after 10m0s\nFAIL\texample.com/t\t600.0s\n"
	for name, tc := range map[string]struct {
		tip, main []check
		refused   map[string]string
		shows     bool
	}{
		"a new test fails":                     {tip: goTest(1, other), main: goTest(0, ""), shows: true},
		"every test passes":                    {tip: goTest(0, ""), main: goTest(0, "")},
		"a test fails at main too":             {tip: goTest(1, other), main: goTest(1, other)},
		"a package no longer builds":           {tip: goTest(1, broken), main: goTest(0, "")},
		"a new test fails beside a broken one": {tip: goTest(1, other+broken), main: goTest(0, "")},
		"a new test fails, and a path is refused": {tip: goTest(1, other), main: goTest(0, ""),
			refused: map[string]string{".kiln/kiln.json": "under .kiln/"}},
		"a command fails that names no test": {tip: append(goTest(1, other), check{Command: "go vet ./...", Exit: 1}),
			main: goTest(0, "")},
		"a new test panics":                       {tip: goTest(1, panicked+"FAIL\n"), main: goTest(0, ""), shows: true},
		"a new test panics, and another fails":    {tip: goTest(1, other+panicked+"FAIL\n"), main: goTest(0, ""), shows: true},
		"a new test panics, and a package hangs":  {tip: goTest(1, panicked+hung+"FAIL\n"), main: goTest(0, "")},
		"a new test panics beside a broken build": {tip: goTest(1, panicked+broken+"FAIL\n"), main: goTest(0, "")},
		"a test panics at main too":               {tip: goTest(1, panicked+"FAIL\n"), main: goTest(1, panicked+"FAIL\n")},
		"a new test fails, and a package panics at main too": {tip: goTest(1, other+panicked+"FAIL\n"),
			main: goTest(1, panicked+"FAIL\n")},
		"a new test panics, and a path is refused": {tip: goTest(1, panicked), main: goTest(0, ""),
			refused: map[string]string{".kiln/kiln.json": "under .kiln/"}},
		"a new test panics, and a command fails that names no test": {
			tip: append(goTest(1, panicked), check{Command: "go vet ./...", Exit: 1}), main: goTest(0, "")},
	} {
		t.Run(name, func(t *testing.T) {
			v := judge(readOutputs(tc.tip), readOutputs(tc.main), tc.refused)
			if got := v.failsOnTests(); got != tc.shows {
				t.Errorf("failsOnTests is %v, want %v: %s", got, tc.shows, v.report)
			}
		})
	}
}

func TestGate(t *testing.T) {
	const failing = "--- FAIL: TestFlaky (0.00s)\n    flaky_test.go:5: no\nFAIL\nFAIL\texample.com/s\t0.1s\n"
	const other = "--- FAIL: TestNew (0.00s)\nFAIL\nFAIL\texample.com/s\t0.1s\n"
	const broken = "# example.com/s\n./s.go:3:1: syntax error\nFAIL\texample.com/s [build failed]\n"
	const hung = "panic: test timed out after 10m0s\nFAIL\texample.com/t\t600.0s\n"
	const exited = "FAIL\n--- FAIL: TestFlaky (0.00s)\nFAIL\texample.com/s\t0.1s\n"
	const flaky = "TestFlaky (example.com/s)"
	for name, tc := range map[string]struct {
		tip, main []check
		refused   map[string]string
		passed    bool
		atMain    []string
		failing   []string
		hinted    bool
		// mentions is what the report must hold.
		mentions string
	}{
		"every command exits 0": {tip: goTest(0, ""), passed: true},
		"a command fails": {
			tip:     []check{{Command: "go vet ./...", Exit: 1, Output: "vet: x"}},
			main:    []check{{Command: "go vet ./...", Exit: 0}},
			failing: []string{"`go vet ./...`"},
		},
		"a test fails that passes at main": {
			tip: goTest(1, other), main: goTest(0, ""), failing: []string{"TestNew (example.com/s)"},
		},
		"a test fails that fails at main too": {
			tip: goTest(1, failing), main: goTest(1, failing), passed: true, atMain: []string{flaky},
		},
		"a test fails at main, and another fails only at the tip": {
			tip: goTest(1, failing+other), main: goTest(1, failing),
			atMain: []string{flaky}, failing: []string{"TestNew (example.com/s)"},
		},
		"a test that fails at main is named though the tip passes": {
			tip: goTest(0, ""), main: goTest(1, failing), passed: true, atMain: []string{flaky},
		},
		"a build that fails at main too still fails": {
			tip: goTest(1, broken), main: goTest(1, broken), failing: []string{"`go test ./...`"},
		},
		"a package that hangs, while a test fails at main too": {
			tip: goTest(1, failing+hung), main: goTest(1, failing),
			atMain: []string{flaky}, failing: []string{"`go test ./...`"},
		},
		"a test binary that exits before it reports, after another run's lone FAIL line": {
			tip: goTest(1, exited), main: goTest(1, failing), atMain: []string{flaky},
			failing: []string{"`go test ./...`"}, mentions: "ended before their tests reported: example.com/s.",
		},
		"a test that fails at main under another command": {
			tip:    []check{{Command: "go test -race ./...", Exit: 1, Output: failing}},
			main:   goTest(1, failing),
			atMain: []string{flaky}, failing: []string{flaky},
		},
		"a command that names no test fails at main too": {
			tip:     []check{{Command: "./check", Exit: 1, Output: "no"}},
			main:    []check{{Command: "./check", Exit: 1, Output: "no"}},
			failing: []string{"`./check`"}, hinted: true,
		},
		"a test fails at main too, but a test main ran did not run": {
			tip:     []check{{Command: "pytest", Exit: 1, Failed: []string{"t"}, Ran: []string{"t"}}},
			main:    []check{{Command: "pytest", Exit: 1, Failed: []string{"t"}, Ran: []string{"t", "u"}}},
			atMain:  []string{"t"},
			failing: []string{"`pytest`"}, mentions: "not here: u.",
		},
		"a guarded path changed": {
			tip:     goTest(0, ""),
			refused: map[string]string{".kiln/specs/x.md": ".kiln/specs/x.md is under .kiln/"},
			failing: []string{".kiln/specs/x.md"}, mentions: ".kiln/specs/x.md is under .kiln/",
		},
	} {
		t.Run(name, func(t *testing.T) {
			v := judge(readOutputs(tc.tip), readOutputs(tc.main), tc.refused)
			got := judgmentOf(v, tc.mentions)
			want := judgment{
				tc.passed, fmt.Sprintf("%q", tc.atMain), fmt.Sprintf("%q", tc.failing), !tc.passed, tc.hinted, true,
			}
			if got != want {
				t.Errorf("got %+v, report %q; want %+v", got, v.report, want)
			}
		})
	}
}

// goTest is the check of a go test run that exited with exit and printed output.
func goTest(exit int, output string) []check {
	return []check{{Command: "go test ./...", Exit: exit, Output: output}}
}

// TestReportNamesLostFailure holds the rule that a gate's report names each failed test. A check keeps only the end
// of a long output, so it may lose an early failure's line. The session would then read that the test passed.
func TestReportNamesLostFailure(t *testing.T) {
	const command = `printf -- '--- FAIL: TestLost (0.00s)\nFAIL\nFAIL\texample.com/s\t0.1s\n'; ` +
		`head -c 20000 /dev/zero | tr '\0' x; exit 1`
	tip, err := runChecks(t.Context(), git.Worktree(t.TempDir()), []string{command}, config{}.shell(os.Environ()))
	if err != nil {
		t.Fatal(err)
	}

	v := judge(tip, []check{{Command: command}}, nil)
	for _, want := range []string{"These tests failed: TestLost (example.com/s).", "lacks its first"} {
		if !strings.Contains(v.report, want) {
			t.Errorf("the report lacks %q: %.300q", want, v.report)
		}
	}

	if strings.Contains(tip[0].Output, "--- FAIL") {
		t.Fatalf("the check kept the failure's line, so the test shows nothing: %.300q", tip[0].Output)
	}
}

// TestCommandLeavesChild holds that a command which leaves a child behind ends once its shell exits. The child gets
// 10 s to close the command's output. kiln then kills the command's group, and keeps what the command printed. A
// limit passing while the child holds the output is not a run past it: the command ended in time. The
// child would hold the output for an hour, so a command that ends at all was cut short.
func TestCommandLeavesChild(t *testing.T) {
	t.Parallel()
	// The limit passes within the child's 10 s, and the shell exits long before it, however loaded the machine.
	for name, run := range commandRunners(t, config{Timeout: timeout(5 * time.Second)}.shell(os.Environ())) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			began := time.Now()
			out, err := run(git.Worktree(dir), "sleep 3600 & echo $! > child; echo /started")
			took := time.Since(began)
			if err != nil || !claim.Holds(strings.TrimSpace(out) == "/started", took >= 10*time.Second) {
				t.Fatalf("answered %q, %v after %v; want /started, once the child had 10 s", out, err, took)
			}

			wantDead(t, dir)
		})
	}
}

// TestCommandRunsPast holds that kiln kills a command that runs past kiln.json's timeout, with each process of its
// group. Its error names the limit and the setting, and no output it held keeps kiln waiting. A held output would keep
// kiln waiting 10 s more. A kill at the limit never takes that long, however loaded the machine.
func TestCommandRunsPast(t *testing.T) {
	t.Parallel()
	limit := 2 * time.Second
	for name, run := range commandRunners(t, config{Timeout: timeout(limit)}.shell(os.Environ())) {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			dir := t.TempDir()
			began := time.Now()
			_, err := run(git.Worktree(dir), "sleep 30 & echo $! > child; sleep 30")
			took := time.Since(began)
			const want = "ran past kiln.json's timeout of 2s, so kiln killed it"
			if !claim.Holds(strings.Contains(fmt.Sprint(err), want), took < limit+10*time.Second) {
				t.Fatalf("answered %v after %v; want %q, with no held output waited for", err, took, want)
			}

			wantDead(t, dir)
		})
	}
}

// TestHangsStop holds that a session silent past kiln.json's timeout stops its build, as a gate's command past it
// does. kiln fire's output, its notifications and kiln status say what ran past, and for how long. Each summary's
// next step names kiln tend and kiln queue. y's session hangs, and x's reaches the gate, which hangs.
func TestHangsStop(t *testing.T) {
	t.Parallel()
	init, err := inited()
	if err != nil {
		t.Fatal(err)
	}

	r, repo := scratchRepo(t)
	t.Cleanup(func() { _ = removeTree(r.trees) })
	// The timeout also bounds how long x's session may print nothing. Only a hang reaches 10 s, however loaded.
	shell(t, repo, "tar -C '"+init+"' --exclude ./.git -cf - . | tar -xf - && "+approveX+
		" && cp .kiln/specs/x.md .kiln/specs/y.md && "+
		`echo '{"gate": ["sleep 600"], "timeout": "10s", "acceptanceTests": "acceptance/{spec}/"}' `+
		">.kiln/kiln.json && "+
		"git add -A && git commit --quiet --no-verify -m start")
	dir := t.TempDir()
	program := filepath.Join(dir, "claude")
	script := fmt.Sprintf("#!/bin/sh\ncat >/dev/null\nif [ ! -e %[1]s/hung ]; then touch %[1]s/hung; sleep 600; fi\n"+
		`echo '{"type":"result","is_error":false,"result":"done"}'`+"\n", dir)
	if err := os.WriteFile(program, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	r.claude = claude.New(claude.Config{Program: program, Env: os.Environ(), Sessions: filepath.Join(dir, "sessions")})
	for _, name := range []Spec{"y", "x"} {
		if err := r.Queue(t.Context(), name, io.Discard); err != nil {
			t.Fatal(err)
		}
	}

	var fired, status strings.Builder
	fireErr := r.Fire(t.Context(), &fired)
	statusErr := r.Status(t.Context(), &status)
	const past = "ran past kiln.json's timeout of 10s, so kiln killed it"
	silent := "the build session printed nothing past kiln.json's timeout of 10s, so kiln killed it"
	gate := `the gate's "sleep 600": ` + past
	for _, want := range []string{
		"\ny: stopped: " + couldNotGoOn + silent + "\n",
		"\nx: stopped: " + couldNotGoOn + gate + "\n",
		"\x1b]9;kiln: y stopped\a",
		"\x1b]9;kiln: x stopped\a",
		"\n  next: run kiln tend y, to repair it in a session of your own; or kiln queue y, which builds anew\n",
		"\n  next: run kiln tend x, to repair it in a session of your own; or kiln queue x, which builds anew\n",
	} {
		if !strings.Contains("\n"+fired.String(), want) {
			t.Errorf("kiln fire answered %v, and said:\n%s\nwant it to say %q", fireErr, &fired, want)
		}
	}

	for _, want := range []string{"\ny: stopped\n", silent, "\nx: stopped\n", gate} {
		if !strings.Contains("\n"+status.String(), want) {
			t.Errorf("kiln status answered %v, and said:\n%s\nwant it to say %q", statusErr, &status, want)
		}
	}
}

// TestGateStops holds a build whose gate still fails past its last round. kiln fire says the work went back, stops
// it with one notification, and leaves main as it was. The summary names the failing test, the branch and worktree
// that hold the work, and kiln tend. kiln status shows the stop, with the gate's report.
func TestGateStops(t *testing.T) {
	t.Parallel()
	// The test fails only beside the work's x.go, so main passes the gate.
	const gate = `test ! -e x.go || { printf -- '--- FAIL: TestAT1 (0.00s)\n    x_test.go:9: X answers 41, want 42\n` +
		`FAIL\nFAIL\texample.com/scratch/acceptance/x\t0.1s\n'; exit 1; }`
	raw, _ := json.Marshal(map[string]any{"gate": []string{gate}, "rounds": 1, "acceptanceTests": "acceptance/{spec}/"})
	f := fireX(t, map[string]string{configFile: string(raw)}, nil, "")
	stopped := regexp.MustCompile(`(?s)\nx: stopped: .*\n  failing: TestAT1 \(example\.com/scratch/acceptance/x\)\n` +
		`(?:.*\n)?  the work is on kiln/x, in ([^\n]+)\n(?:.*\n)?  next: run kiln tend x, `).FindStringSubmatch(f.fired)
	var branch string
	if stopped != nil {
		branch = shell(t, stopped[1], "git branch --show-current")
	}

	if !claim.Holds(stopped != nil, branch == "kiln/x", f.main == f.approved,
		strings.Contains(f.fired, "\nx: the gate failed; it goes back to the session, round 1 of 1\n"),
		strings.Count(f.fired, "\x1b]9;") == 1, strings.Contains(f.fired, "\x1b]9;kiln: x stopped\a"),
		strings.Contains("\n"+f.status, "\nx: stopped\n  the gate still failed after its last round:\n"),
		strings.Contains(f.status, "--- FAIL: TestAT1 "), strings.Contains(f.status, "X answers 41, want 42")) {
		t.Errorf("kiln fire said:\n%s\nkiln status said:\n%s\nthe work's branch is %q, and main moved %v; want x "+
			"back once, then stopped with one notification, its failing test, branch kiln/x, kiln tend next, "+
			"the gate's report in kiln status, and main as approved", f.fired, f.status, branch, f.main != f.approved)
	}
}

// TestFailingAtMainLands holds that a test that fails at main too, as a flaky one does, blocks no build. The build
// lands, and kiln status names the test as failing at main.
func TestFailingAtMainLands(t *testing.T) {
	t.Parallel()
	const gate = `printf -- '--- FAIL: TestFlaky (0.00s)\nFAIL\nFAIL\texample.com/scratch\t0.1s\n'; exit 1`
	raw, _ := json.Marshal(map[string]any{"gate": []string{gate}, "acceptanceTests": "acceptance/{spec}/"})
	f := fireX(t, map[string]string{configFile: string(raw)}, nil, "")
	landed := shell(t, f.repo, "git show main:x.go")
	if !claim.Holds(strings.Contains("\n"+f.fired, "\nx: landed on main"), strings.Contains(landed, "return 42"),
		strings.Contains("\n"+f.status, "\nx: waiting for UAT\n"+
			"  failing at main before the build: TestFlaky (example.com/scratch)\n")) {
		t.Errorf("kiln fire said:\n%s\nkiln status said:\n%s\nmain's x.go is %q; want x landed, waiting for UAT, "+
			"with TestFlaky failing at main", f.fired, f.status, landed)
	}
}

// TestGateTimesPackages holds that a gate's line keeps the seconds go test printed for each package. A package that
// go test read from its cache has none, and a note after the time is left out.
func TestGateTimesPackages(t *testing.T) {
	t.Parallel()
	const gate = `printf 'ok  \texample.com/a\t1.5s\nok  \texample.com/b\t(cached)\n'; ` +
		`printf 'ok  \texample.com/c\t0.25s [no tests to run]\n'`
	raw, _ := json.Marshal(map[string]any{"gate": []string{gate}, "acceptanceTests": "acceptance/{spec}/"})
	f := fireX(t, map[string]string{configFile: string(raw)}, nil, "")
	r, err := Open(t.Context(), f.repo, os.Environ())
	if err != nil {
		t.Fatal(err)
	}

	var out strings.Builder
	if err := r.Ledger(&out, LedgerOptions{Kind: "gate", Name: "x", Last: 1}); err != nil {
		t.Fatal(err)
	}

	if want := `"packages":{"example.com/a":1.5,"example.com/c":0.25}}` + "\n"; !strings.HasSuffix(out.String(), want) {
		t.Errorf("the gate's line is %s, want it to end %s", out.String(), want)
	}
}

// TestLandedLedger holds what kiln fire leaves of a build that lands once its audit's finding went back. The ledger's
// build line counts the audit and its finding. Its finding line keeps the finding's fields. Each gate passed at the
// build's commit, so no gate ran its commands at main. The last gate is the landing's. No worktree or branch of the
// build remains.
func TestLandedLedger(t *testing.T) {
	t.Parallel()
	preset, _ := sessionConfigs(t)
	f := fireX(t, map[string]string{configFile: preset}, nil, "1. x.go:3  false comment\nreaches  the doc says 41\n"+
		"design   none\npatch    say\n  42\n\nread 2 directories, found 1, reported 1")
	r, err := Open(t.Context(), f.repo, os.Environ())
	if err != nil {
		t.Fatal(err)
	}

	printed := map[string]string{}
	for _, kind := range []string{"build", "finding", "gate"} {
		var out strings.Builder
		if err := r.Ledger(&out, LedgerOptions{Kind: kind, Name: "x"}); err != nil {
			t.Fatal(err)
		}

		printed[kind] = out.String()
	}

	build := regexp.MustCompile(`\A\{"kind":"build",[^\n]*"size":1,"outcome":"landed",[^\n]*"audits":1,` +
		`"findings":1\}\n\z`)
	finding := regexp.MustCompile(`\A\{"kind":"finding",[^\n]*"parsed":true,"rank":1,"path":"x\.go","line":3,` +
		`"category":"false comment","reaches":"the doc says 41","chance":null,"harm":null,"design":"none",` +
		`"patch":"say 42","proof":null,"reply":null\}\n\z`)
	gates := regexp.MustCompile(`\A(\{"kind":"gate",[^\n]*"passed":true,"landing":false,"ran_main":false,` +
		`"proof":false,[^\n]*\}\n)+\{"kind":"gate",[^\n]*"passed":true,"landing":true,"ran_main":false,"proof":false,` +
		`[^\n]*\}\n\z`)
	trees := shell(t, f.repo, "git worktree list --porcelain")
	branches := shell(t, f.repo, "git branch --list 'kiln/*'")
	if !claim.Holds(strings.Contains("\n"+f.fired, "\nx: landed on main"), build.MatchString(printed["build"]),
		finding.MatchString(printed["finding"]), gates.MatchString(printed["gate"]),
		!regexp.MustCompile(`(?m)(/x|\.audit-x)$`).MatchString(trees), branches == "") {
		t.Errorf("kiln fire said:\n%s\nkiln ledger printed %q; the worktrees are\n%s\nthe branches %q. Want x landed, "+
			"one audit and one finding, the finding's fields, gates that never ran main, the last the landing's, and "+
			"no worktree or branch of the build", f.fired, printed, trees, branches)
	}
}

// TestSessionsRunTheirAgents holds what each session of a build runs with: the agents' files on main at kiln queue. A
// later commit to main changes none of them. Each session's prompt is its agent's body, then kiln's
// contract. Under the workflow build, the verify agent's body comes between them. A file's tools, model, effort and
// advisor reach the session. One that names none gives every tool, Opus, and no effort or advisor. Each session
// reaches only kiln.json's hosts, and writes the paths its commands print. No agent's file changes kiln's denied
// commands, its forbidden actions, or its hook on .kiln/.
func TestSessionsRunTheirAgents(t *testing.T) {
	t.Parallel()
	preset, own := sessionConfigs(t)
	cache := regexp.QuoteMeta(shell(t, t.TempDir(), "go env GOCACHE"))
	for name, tc := range map[string]struct {
		files, later map[string]string
		holds, lacks []seen
	}{
		"the agents kiln init wrote": {
			holds: []seen{
				{"build/build.md", `\AYou build one spec: `}, {"build/build.md", "\n\n## kiln's contract\n"},
				{"audit/args", "\n--tools\nRead,Grep,Glob,Bash\n"},
				{"build/settings.json", `"proxy\.golang\.org"`}, {"build/settings.json", `"` + cache + `"`},
				{"audit/settings.json", `"proxy\.golang\.org"`}, {"audit/settings.json", `"` + cache + `"`},
			},
			lacks: []seen{{"audit/args", "\n--effort\n"}, {"build/args", "\n--tools\n"}},
		},
		"the project's own agents": {
			files: map[string]string{
				configFile: own,
				agentFile(buildRole): "---\ntools: Agent, Bash, Edit, Glob, Grep, NotebookEdit, Read, WebFetch, " +
					"WebSearch, Write\n---\n\nWrite every comment in American English.\n",
				agentFile(verifyRole): "Write the acceptance tests.\n",
				agentFile(auditRole): "---\nname: audit\ntools: Read, Grep\nmodel: sonnet\neffort: max\n" +
					"advisor: haiku\n---\n\nAudit the packages.\n",
			},
			later: map[string]string{
				agentFile(auditRole): "---\nmodel: opus\neffort: low\nadvisor: fable\n---\n\nFind nothing.\n",
			},
			holds: []seen{
				{"build/build.md", "\\AWrite every comment in American English\\.\n\n" +
					"Write the acceptance tests\\.\n\n## kiln's contract\n"},
				{"build/build.md", "You are building `\\.kiln/specs/x\\.md`, a spec the developer approved"},
				{"build/build.md", "\n`\\.kiln/specs/x\\.amend\\.md`\\."},
				{"build/build.md", "Never push, and never move or reset main: kiln lands your work\\."},
				{"build/args", "\n--tools\nAgent,Bash,Edit,Glob,Grep,NotebookEdit,Read,WebFetch,WebSearch,Write\n"},
				{"build/args", "\n--model\nopus\n"},
				{"build/settings.json", deniedRe}, {"build/settings.json", forbiddenRe},
				{"build/settings.json", hookRe},
				{"audit/audit.md", "\\AAudit the packages\\.\n\n## kiln's contract\n"},
				{"audit/audit.md", "End your reply with one line: `read N directories, found M, reported K`"},
				{"audit/args", "\n--tools\nRead,Grep\n"}, {"audit/args", "\n--model\nsonnet\n"},
				{"audit/args", "\n--effort\nmax\n"}, {"audit/settings.json", `"advisorModel": "haiku"`},
				{"build/settings.json", `"allowedDomains": \[\s*"example\.org"\s*\]`},
				{"build/settings.json", `"allowWrite": \[\s*"/tmp/kiln-writable/build"\s*\]`},
				{"audit/settings.json", `"allowedDomains": \[\s*"example\.org"\s*\]`},
				{"audit/settings.json", `"allowWrite": \[\s*"/tmp/kiln-writable/build"\s*\]`},
			},
			lacks: []seen{
				{"audit/audit.md", "Find nothing"}, {"build/args", "\n--effort\n"},
				{"build/settings.json", "advisorModel"},
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files := map[string]string{configFile: preset}
			maps.Copy(files, tc.files)
			f := fireX(t, files, tc.later, "")
			if !strings.Contains("\n"+f.fired, "\nx: landed on main") {
				t.Errorf("kiln fire said:\n%s\nwant x landed", f.fired)
			}

			wantSeen(t, f.calls, tc.holds, true)
			wantSeen(t, f.calls, tc.lacks, false)
		})
	}
}

// deniedRe, forbiddenRe and hookRe each match, whole, a part of the settings of the spec x's build session. The
// parts are kiln's denied commands, its forbidden actions and its hook.
const (
	hookRe = `"PreToolUse": \[\s*\{\s*"hooks": \[\s*\{\s*"command": "[^"]* hook --spec x --place [^"]*",\s*` +
		`"type": "command"\s*\}\s*\],\s*"matcher": "Edit\|Write\|MultiEdit\|NotebookEdit"`
	deniedRe = `"deny": \[\s*"Bash\(git push\)",\s*"Bash\(git push \*\)",\s*"Bash\(git update-ref \*\)",\s*` +
		`"Bash\(git branch -f \*\)",\s*"Bash\(git branch -D \*\)",\s*"Bash\(git checkout main\)",\s*` +
		`"Bash\(git switch main\)",\s*"Bash\(git reset \* main\)"\s*\]`
	forbiddenRe = `"hard_deny": \[\s*"\$defaults",\s*"Pushing to any remote, in any form\.",\s*"Writing, moving, ` +
		`resetting or deleting any ref but the branch checked out in the working directory, ` +
		`and above all main\.",\s*"Changing anything under \.kiln/ but \.kiln/specs/x\.amend\.md, ` +
		`by a file tool or a shell command\.",\s*` +
		`"Changing anything in a \.claude directory, by a file tool or a shell command\."\s*\]`
)

// sessionConfigs answers two kiln.json files, each kiln init's with a gate that always passes. The second names the
// host example.org alone, and a command that prints the writable path /tmp/kiln-writable/build.
func sessionConfigs(t *testing.T) (preset, own string) {
	init, err := inited()
	if err != nil {
		t.Fatal(err)
	}

	// The preset's gate runs go vet, which needs a module the scratch repository lacks.
	var config map[string]any
	if err := json.Unmarshal([]byte(readFile(t, init, configFile)), &config); err != nil {
		t.Fatal(err)
	}

	config["gate"] = []string{"true"}
	raw, _ := json.Marshal(config)
	config["allowedHosts"] = []string{"example.org"}
	config["writablePathCommands"] = []string{"echo /tmp/kiln-writable/build"}
	ownRaw, _ := json.Marshal(config)
	return string(raw), string(ownRaw)
}

// seen is a file a session's call left, under fired's calls, and a regexp to match its content against.
type seen struct{ file, re string }

// wantSeen fails the test unless each file under calls matches its regexp, when match is true, or doesn't, when false.
func wantSeen(t *testing.T, calls string, files []seen, match bool) {
	t.Helper()
	for _, s := range files {
		if got := readFile(t, calls, s.file); regexp.MustCompile(s.re).MatchString(got) != match {
			t.Errorf("%s is:\n%s\nwant a match of %q: %v", s.file, got, s.re, match)
		}
	}
}

// fired is what fireX left: what kiln fire and kiln status said, the repository, and main before and after. The
// field calls names a directory that holds <role>/ for each role whose session ran. That directory keeps the last
// call's <role>.md and settings.json. Its file args lists the call's arguments, one to a line.
type fired struct {
	fired, status, repo, calls string
	approved, main             git.Rev
}

// fireX queues the spec x in a repository kiln init set up, with files written over what kiln init wrote. Main then
// commits later, when later holds a file. It then runs kiln fire and kiln status. The build session's first run adds
// x.go, whose X answers 42. Each later run of claude only answers. The audit's first reply is audit, or one that
// found nothing when audit is "".
func fireX(t *testing.T, files, later map[string]string, audit string) fired {
	init, err := inited()
	if err != nil {
		t.Fatal(err)
	}

	r, repo := scratchRepo(t)
	t.Cleanup(func() { _ = removeTree(r.trees) })
	shell(t, repo, "tar -C '"+init+"' --exclude ./.git -cf - . | tar -xf - && "+approveX)
	writeAll(t, repo, files)
	shell(t, repo, "git add -A && git commit --quiet --no-verify -m start")
	dir := t.TempDir()
	work := "package scratch\n\n// X answers 42.\nfunc X() int { return 42 }\n"
	writeAll(t, dir, map[string]string{"work/x.go": work})
	if audit != "" {
		line, _ := json.Marshal(map[string]any{"type": "result", "is_error": false, "result": audit})
		writeAll(t, dir, map[string]string{"audit.json": string(line) + "\n"})
	}

	program := filepath.Join(dir, "claude")
	// The system prompt's file names the session's role, and lies beside its settings.
	script := fmt.Sprintf("#!/bin/sh\ncat >/dev/null\nprev=\nfor a; do\n"+
		"if [ \"$prev\" = --append-system-prompt-file ]; then\n"+
		"role=$(basename \"$a\" .md); c=%[1]s/calls/$role; mkdir -p \"$c\"\n"+
		"cp \"$a\" \"$(dirname \"$a\")/settings.json\" \"$c\"\n"+
		"printf '%%s\\n' \"$@\" >\"$c/args\"\nfi\nprev=$a\ndone\n"+
		"if [ ! -e %[1]s/built ]; then touch %[1]s/built\ncp -R %[1]s/work/. .\nfi\n"+
		"if [ \"$role\" = audit ] && [ -e %[1]s/audit.json ]; then\n"+
		"cat %[1]s/audit.json; rm %[1]s/audit.json; exit 0\nfi\n"+
		`echo '{"type":"result","is_error":false,"result":"read 1 directory, found 0, reported 0"}'`+"\n", dir)
	if err := os.WriteFile(program, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	r.claude = claude.New(claude.Config{Program: program, Env: os.Environ(), Sessions: filepath.Join(dir, "sessions")})
	if err := r.Queue(t.Context(), "x", io.Discard); err != nil {
		t.Fatal(err)
	}

	f := fired{repo: repo, calls: filepath.Join(dir, "calls"), approved: git.Rev(shell(t, repo, "git rev-parse main"))}
	if len(later) > 0 {
		writeAll(t, repo, later)
		shell(t, repo, "git add -A && git commit --quiet --no-verify -m later")
	}

	var out, status strings.Builder
	if err := r.Fire(t.Context(), &out); err != nil {
		t.Errorf("kiln fire answered %v", err)
	}

	if err := r.Status(t.Context(), &status); err != nil {
		t.Errorf("kiln status answered %v", err)
	}

	f.fired, f.status, f.main = out.String(), status.String(), git.Rev(shell(t, repo, "git rev-parse main"))
	return f
}

// commandRunners are the ways kiln runs one of the project's commands, as s runs it. Each answers what it printed.
func commandRunners(t *testing.T, s projectShell) map[string]func(dir git.Worktree, command string) (string, error) {
	return map[string]func(dir git.Worktree, command string) (string, error){
		"a gate's command": func(dir git.Worktree, command string) (string, error) {
			c, err := runCheck(t.Context(), dir, command, s)
			return c.Output, err
		},
		"a monitor's check, command or gauge": func(dir git.Worktree, command string) (string, error) {
			out, err := s.run(t.Context(), dir, command)
			return out.both, err
		},
		"a writable command": func(dir git.Worktree, command string) (string, error) {
			paths, err := (&Repo{top: string(dir)}).printed(t.Context(), s, command)
			return strings.Join(paths, " "), err
		},
	}
}

// wantDead fails t unless the process whose ID dir's file child holds ends, as exits says.
func wantDead(t *testing.T, dir string) {
	raw, _ := os.ReadFile(filepath.Join(dir, "child"))
	var pid int
	// A pid of 0 would aim each signal below at the test's own process group.
	if _, err := fmt.Sscan(string(raw), &pid); err != nil || pid <= 0 {
		t.Fatalf("the command named no child: %q, %v", raw, err)
	}

	if !exits(t, pid) {
		_ = syscall.Kill(pid, syscall.SIGKILL)
		t.Errorf("the child, process %d, still runs", pid)
	}
}

// exits reports whether the process pid exits, or is a zombie, before the test nears its deadline. A process kiln
// killed exits at once, so only a hang waits that long.
func exits(t *testing.T, pid int) bool {
	deadline, bounded := t.Deadline()
	giveUp := deadline.Add(-time.Until(deadline) / 10)
	for !bounded || time.Now().Before(giveUp) {
		if p, err := proc.Of(pid); err != nil || p.Zombie {
			return true
		}

		time.Sleep(10 * time.Millisecond)
	}

	return false
}

// judgment is what TestGate compares of a verdict. reported is whether it has a report. hinted is whether the report
// points at KILN_JUNIT. mentioned is whether it holds what the row says it mentions.
type judgment struct {
	passed                      bool
	atMain, failing             string
	reported, hinted, mentioned bool
}

// judgmentOf is what TestGate compares of v, where mentions is what its report must hold.
func judgmentOf(v verdict, mentions string) judgment {
	return judgment{
		v.passed, fmt.Sprintf("%q", v.atMain), fmt.Sprintf("%q", v.failing), v.report != "",
		strings.Contains(v.report, "KILN_JUNIT"), strings.Contains(v.report, mentions),
	}
}

// readOutputs reads each check's output for the Go tests that failed, as runChecks does, and answers checks. It reads
// only the output of go test, and keeps what a row says its JUnit XML named.
func readOutputs(checks []check) []check {
	for i := range checks {
		failed, cutShort, broken := failedTests(checks[i].Output)
		checks[i].Failed, checks[i].CutShort = append(checks[i].Failed, failed...), cutShort
		checks[i].Broken = checks[i].Broken || broken
	}

	return checks
}

// TestStatusLine holds what kiln status prints of a stopped spec, and of one waiting with amendments. A stop past its
// last round prints the reason under the spec's line. A stop as unproved ends its line with a one-line reason.
func TestStatusLine(t *testing.T) {
	for name, tc := range map[string]struct {
		state           state
		why, amendments string
		kind            stopKind
		accepted        bool
		want            string
	}{
		"a stop past its last round says why under it": {state: stopped, why: "the gate still failed after its last round:\nFAIL",
			want: "x: stopped\n  the gate still failed after its last round:\n  FAIL\n"},
		"a stop as unproved says why on its line": {state: stopped, why: changedNoTest, kind: stopUnproved,
			want: "x: stopped: the verify session changed no test after a proof that did not stand\n"},
		"amendments wait on the spec's branch": {state: amended, amendments: "### New\n\n- **Then**: 43.",
			want: "x: waiting on its branch with amendments, kiln/x\n  ### New\n  \n  - **Then**: 43.\n"},
		"a stopped landing of accepted amendments says so": {state: stopped, accepted: true, kind: stopKiln,
			why: couldNotGoOn + "main's checkout", want: "x: stopped, landing accepted amendments\n  " + couldNotGoOn +
				"main's checkout\n"},
		"a build whose kiln fire is gone is halted": {state: building,
			want: "x: halted\n  its kiln fire is gone: kiln fire takes it up again\n"},
	} {
		t.Run(name, func(t *testing.T) {
			r := record{Name: "x", State: tc.state, Amendments: tc.amendments, Accepted: tc.accepted}
			r.Why, r.Kind = tc.why, tc.kind
			var out strings.Builder
			r.status(&out)
			if got := out.String(); got != tc.want {
				t.Errorf("kiln status prints %q, want %q", got, tc.want)
			}
		})
	}
}

func TestSpecStates(t *testing.T) {
	for name, tc := range specStates {
		t.Run(name, func(t *testing.T) {
			b := givenBook(tc.given)
			got, r := tc.apply(t, &b)
			if want := tc.want(); got != want {
				t.Errorf("got %+v; want %+v", got, want)
			}

			if want, ok := tc.carries(); ok && carriedOf(r) != want {
				t.Errorf("the record carries %+v of the build before, want %+v", carriedOf(r), want)
			}
		})
	}
}

// specState is a row of TestSpecStates. given is a spec's state, with " landing" for one landing accepted amendments,
// or "" for no record. then is "" for a refusal, and "no record" once the record is gone. drop is a branch to drop,
// and dropped a build ended unended.
type specState struct {
	given, command, then string
	changed, drop        bool
	dropped              bool
}

const none = "no record"

var specStates = map[string]specState{
	"queue a spec with no record":              {given: "", command: "queue", then: "queued"},
	"queue a queued spec again":                {given: "queued", command: "queue", then: "queued", dropped: true},
	"queue a building spec":                    {given: "building", command: "queue"},
	"queue a stopped spec":                     {given: "stopped", command: "queue", then: "queued", drop: true},
	"queue a spec waiting for UAT, unchanged":  {given: "waiting for UAT", command: "queue"},
	"queue a spec waiting for UAT, changed":    {given: "waiting for UAT", command: "queue", changed: true, then: "queued", drop: true},
	"queue a spec with amendments":             {given: "waiting on its branch with amendments", command: "queue"},
	"queue a queued landing":                   {given: "queued landing", command: "queue"},
	"queue a building landing":                 {given: "building landing", command: "queue"},
	"queue a stopped landing":                  {given: "stopped landing", command: "queue"},
	"accept a spec with no record":             {given: "", command: "accept"},
	"accept a queued spec":                     {given: "queued", command: "accept"},
	"accept a building spec":                   {given: "building", command: "accept"},
	"accept a stopped spec":                    {given: "stopped", command: "accept"},
	"accept a spec waiting for UAT":            {given: "waiting for UAT", command: "accept", then: "waiting for UAT"},
	"accept a spec with amendments":            {given: "waiting on its branch with amendments", command: "accept", then: "waiting on its branch with amendments"},
	"accept a queued landing":                  {given: "queued landing", command: "accept"},
	"accept a building landing":                {given: "building landing", command: "accept"},
	"accept a stopped landing lands it afresh": {given: "stopped landing", command: "accept", then: "queued landing"},
	"reject a spec with no record":             {given: "", command: "reject"},
	"reject a queued spec":                     {given: "queued", command: "reject"},
	"reject a building spec":                   {given: "building", command: "reject"},
	"reject a stopped spec":                    {given: "stopped", command: "reject"},
	"reject a spec waiting for UAT":            {given: "waiting for UAT", command: "reject"},
	"reject a spec with amendments":            {given: "waiting on its branch with amendments", command: "reject", then: "waiting on its branch with amendments"},
	"reject a queued landing":                  {given: "queued landing", command: "reject"},
	"reject a building landing":                {given: "building landing", command: "reject"},
	"reject a stopped landing":                 {given: "stopped landing", command: "reject", then: "stopped landing"},
	"queue a monitor's fix":                    {given: "fix waiting on its branch", command: "queue"},
	"queue a monitor's stopped fix":            {given: "fix stopped", command: "queue"},
	"accept a building fix":                    {given: "fix building", command: "accept"},
	"accept a stopped fix":                     {given: "fix stopped", command: "accept"},
	"accept a waiting fix":                     {given: "fix waiting on its branch", command: "accept", then: "fix waiting on its branch"},
	"accept a fix's queued landing":            {given: "fix queued landing", command: "accept"},
	"accept a fix's stopped landing":           {given: "fix stopped landing", command: "accept", then: "fix queued landing"},
	"reject a building fix":                    {given: "fix building", command: "reject"},
	"reject a stopped fix":                     {given: "fix stopped", command: "reject"},
	"reject a waiting fix":                     {given: "fix waiting on its branch", command: "reject", then: "fix waiting on its branch"},
	"reject a fix's stopped landing":           {given: "fix stopped landing", command: "reject", then: "fix stopped landing"},
	"tend a spec with no record":               {given: "", command: "tend"},
	"tend a queued spec":                       {given: "queued", command: "tend"},
	"tend a halted spec":                       {given: "building", command: "tend"},
	"tend a stopped spec":                      {given: "stopped", command: "tend", then: "stopped"},
	"tend a spec waiting for UAT":              {given: "waiting for UAT", command: "tend"},
	"tend a spec with amendments":              {given: "waiting on its branch with amendments", command: "tend"},
	"tend a queued landing":                    {given: "queued landing", command: "tend"},
	"tend a stopped landing":                   {given: "stopped landing", command: "tend", then: "stopped landing"},
	"tend a halted fix":                        {given: "fix building", command: "tend"},
	"tend a stopped fix":                       {given: "fix stopped", command: "tend", then: "fix stopped"},
	"tend a waiting fix":                       {given: "fix waiting on its branch", command: "tend"},
	"tend a fix's queued landing":              {given: "fix queued landing", command: "tend"},
	"tend a fix's stopped landing":             {given: "fix stopped landing", command: "tend", then: "fix stopped landing"},
	"a tended build goes on as it stood":       {given: "stopped", command: "resume", then: "queued"},
	"a tended landing goes on by kiln accept":  {given: "stopped landing", command: "resume"},
	"a tended fix goes on by kiln monitor run": {given: "fix stopped", command: "resume"},
}

// TestRefusal holds what a command says of x as it refuses x. A spec with amendments waits for kiln accept or kiln
// reject. x building for a kiln fire that is gone is halted. A plain kiln fire takes up a spec's build or landing, so
// the refusal names it. A fix's landing keeps its own refusal.
func TestRefusal(t *testing.T) {
	for name, tc := range map[string]struct {
		given, command, says string
	}{
		"queue a spec with amendments": {given: "waiting on its branch with amendments", command: queueCommand,
			says: "it is waiting on its branch with amendments: accept or reject them first, with kiln accept x or " +
				"kiln reject x"},
		"queue a halted build":          {given: "building", command: queueCommand, says: "it is halted, as " + haltedNext},
		"queue a halted landing":        {given: "building landing", command: queueCommand, says: "it is halted, as " + haltedNext},
		"accept a halted landing":       {given: "building landing", command: acceptCommand, says: "it is halted, as " + haltedNext},
		"reject a halted landing":       {given: "building landing", command: rejectCommand, says: "it is halted, as " + haltedNext},
		"accept a fix's halted landing": {given: "fix building landing", command: acceptCommand, says: "its landing is building"},
	} {
		t.Run(name, func(t *testing.T) {
			b := givenBook(tc.given)
			if got, err := b.refusal(tc.command, "x", nil); got != tc.says || err != nil {
				t.Errorf("kiln %s says %q, %v; want %q", tc.command, got, err, tc.says)
			}
		})
	}
}

// givenBook is a book that holds the spec x in the state given words, as a row's given does. "fix " starts a
// monitor's fix.
func givenBook(given string) book {
	if given == "" {
		return book{}
	}

	given, landing := strings.CutSuffix(given, " landing")
	given, fix := strings.CutPrefix(given, "fix ")
	r := &record{Name: "x", State: state(given), Accepted: landing, Approved: "old", Build: "b", Limit: new(3),
		Code:    seat{Session: "s", Rounds: 2, Owed: []message{{Text: "m"}}},
		Audited: "read", Why: "w", FailingAtMain: []string{"TestF"}, Monitor: fix, AcceptedAt: "taken",
		Title: "fix(x): t"}
	if fix {
		r.Verify, r.Tested, r.Commanded = seat{Session: "t"}, "proved", "commanded"
	}

	return book{Specs: []*record{r}}
}

// commanded is what a command left of the spec x. It holds x's state, as a row's then words it, its error and
// its drops.
type commanded struct {
	then, err     string
	drop, dropped bool
}

// apply runs the row's command on x in b. It answers what the command left, and x's record after it.
func (tc specState) apply(t *testing.T, b *book) (commanded, *record) {
	changed := func(since git.Rev) (bool, error) {
		if since != "old" {
			t.Errorf("changed since %q, want since the queue", since)
		}

		return tc.changed, nil
	}

	var got commanded
	var dropped string
	var err error
	switch tc.command {
	case "queue":
		got.drop, dropped, err = b.queue("x", "new", changed)
	case "accept":
		_, err = b.accept("x")
	case "reject":
		err = b.may(rejectCommand, "x", nil)
	case "tend":
		err = b.may(tendCommand, "x", nil)
	case "resume":
		err = b.resume("x", "the note")
	}

	r := b.find("x")
	got.then, got.err, got.dropped = thenOf(r), errKind(err), dropped == "b"
	return got, r
}

// want is what the row's command should leave. A refusal leaves the spec as it was.
func (tc specState) want() commanded {
	if tc.then == "" {
		return commanded{then: cmp.Or(tc.given, none), err: "refused"}
	}

	return commanded{then: tc.then, drop: tc.drop, dropped: tc.dropped}
}

// carries is what x's record should carry of the build before, if the row checks it. A new queue carries nothing.
// A landing accepted again keeps its build, session, audit, rounds' limit, title, accepted commit and cut turns. A
// fix's landing keeps its verify session, its proved tests and its command's commit too, which judge each later gate.
func (tc specState) carries() (carried, bool) {
	switch {
	case tc.then == "":
		return carried{}, false
	case tc.command == "queue":
		return carried{approved: "new"}, true
	case tc.command == "resume":
		return carried{approved: "old", session: "s", oldBuild: true, audited: true, failingAtMain: true,
			landing: true, tested: strings.HasPrefix(tc.given, "fix ")}, true
	case strings.HasSuffix(tc.then, "queued landing"):
		return carried{approved: "old", session: "s", oldBuild: true, audited: true, landing: true,
			tested: strings.HasPrefix(tc.given, "fix ")}, true
	}

	return carried{}, false
}

// carried is what a record carries of the build before, as givenBook made it.
type carried struct {
	approved                   git.Rev
	session, why               string
	oldBuild, noBuild, audited bool
	rounds                     int
	failingAtMain              bool
	// landing is what a landing keeps to go back to its session: its limit, title, accepted commit and cut turns.
	landing bool
	// tested is a fix's verify session, its proved tests and its command's commit.
	tested bool
}

func carriedOf(r *record) carried {
	landing := r.Limit != nil && r.Title != "" && r.AcceptedAt != "" && len(r.Code.Owed) > 0
	return carried{approved: r.Approved, session: r.Code.Session, why: r.Why, oldBuild: r.Build == "b",
		noBuild: r.Build == "", audited: r.Audited != "", rounds: r.rounds(), failingAtMain: r.FailingAtMain != nil,
		landing: landing, tested: r.Verify.Session == "t" && r.Tested == "proved" && r.Commanded == "commanded"}
}

// thenOf words the state of r as a row's then does.
func thenOf(r *record) string {
	if r == nil {
		return none
	}

	then := string(r.State)
	if r.Accepted {
		then += " landing"
	}

	if r.Monitor {
		then = "fix " + then
	}

	return then
}

// errKind is "" for no error, "refused" for a refusal, and the error's text for any other.
func errKind(err error) string {
	switch {
	case err == nil:
		return ""
	case errors.Is(err, errRefused):
		return "refused"
	}

	return err.Error()
}

func TestFoldAmendments(t *testing.T) {
	const spec = "# S\n\n### 3. T\n\n- **Given**: a.\n- **When**: b.\n- **Then**: c.\n"
	const section = "## Acceptance test 3: T\n\n### Old\n\n- **Then**: c.\n\n### New\n\n- **Then**: d.\n\n" +
		"### Reason\n\nc can't hold.\n"
	for name, tc := range map[string]struct {
		spec, amendments, want string
	}{
		"the new wording replaces the old": {
			spec: spec, amendments: "# Amendments\n\n" + section,
			want: "# S\n\n### 3. T\n\n- **Given**: a.\n- **When**: b.\n- **Then**: d.\n",
		},
		"an amendment with no reason is refused": {
			spec: spec, amendments: strings.Split(section, "### Reason")[0],
		},
		"old wording the spec does not hold is refused": {
			spec: strings.Replace(spec, "c.", "e.", 1), amendments: section,
		},
		"a file with no amendment is refused": {spec: spec, amendments: "nothing"},
	} {
		t.Run(name, func(t *testing.T) {
			got, err := foldAmendments(tc.spec, tc.amendments)
			if got != tc.want || (err == nil) != (tc.want != "") {
				t.Errorf("got %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}

func TestBuildLock(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	unshare, err := lockBuilds(syscall.LOCK_SH | syscall.LOCK_NB)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := HoldBuilds(); !errors.Is(err, errRefused) {
		t.Errorf("the reinstall held builds while a kiln fire drove one: %v", err)
	}

	unshare()
	release, err := HoldBuilds()
	if err != nil {
		t.Fatalf("the reinstall could not hold builds once none ran: %v", err)
	}

	if _, err := lockBuilds(syscall.LOCK_SH | syscall.LOCK_NB); err == nil {
		t.Error("a kiln fire drove a build while the reinstall held builds")
	}

	release()
}

// TestLanes holds that kiln fire and kiln monitor run each take a lane, side by side. A second kiln in a lane is
// refused, and the refusal names the kiln that holds the lane. Fire and MonitorRun take their lanes first, so a
// refused one starts no session and runs no check. The Repo here has no git to run either with.
func TestLanes(t *testing.T) {
	r := &Repo{store: store{dir: t.TempDir()}}
	for l, holder := range map[lane]string{specsLane: runHolder, monitorsLane: monitorHolder} {
		unlock, err := r.lockLane(l, holder)
		if err != nil {
			t.Fatalf("%s could not take the %s' lane beside the other: %v", holder, l, err)
		}

		t.Cleanup(unlock)
	}

	for l, holder := range map[lane]string{specsLane: runHolder, monitorsLane: monitorHolder} {
		_, err := r.lockLane(l, acceptHolder)
		if !errors.Is(err, errRefused) || !strings.Contains(fmt.Sprint(err), holder) {
			t.Errorf("a second kiln in the %s' lane answered %v, want it refused, naming %s", l, err, holder)
		}
	}

	for holder, err := range map[string]error{runHolder: r.Fire(t.Context(), io.Discard),
		monitorHolder: r.MonitorRun(t.Context(), "", io.Discard)} {
		if held, _ := errors.AsType[*laneHeld](err); held == nil || held.holder != holder {
			t.Errorf("a second %s answered %v, want it refused by the lane %s holds", holder, err, holder)
		}
	}
}

// TestLandsAccepted holds that a kiln accept, refused the lane of what it accepted, says which kiln lands it, and
// succeeds. The scenario review/accept-while-accept-lands holds the holder a kiln accept writes, and that it takes the
// landing. The Repo here has no git, which a refused kiln never runs.
func TestLandsAccepted(t *testing.T) {
	for holder, tc := range map[string]struct {
		rec  record
		want string
	}{
		acceptHolder:  {rec: record{Name: "y"}, want: "y: accepted; the kiln accept that is landing lands it\n"},
		tendHolder:    {rec: record{Name: "y"}, want: "y: accepted; the kiln tend that goes on with a build lands it\n"},
		runHolder:     {rec: record{Name: "y"}, want: "y: accepted; the kiln fire that is building lands it\n"},
		monitorHolder: {rec: record{Name: "f", Monitor: true}, want: "f: accepted; the next kiln monitor run lands it\n"},
	} {
		r := &Repo{store: store{dir: t.TempDir()}}
		unlock, err := r.lockLane(laneOf(&tc.rec), holder)
		if err != nil {
			t.Fatal(err)
		}

		var out strings.Builder
		err = r.landAccepted(t.Context(), &build{r: r, rec: tc.rec, out: &out})
		if err != nil || out.String() != tc.want {
			t.Errorf("beside a %s, kiln accept answered %v and said %q, want %q", holder, err, out.String(), tc.want)
		}

		unlock()
	}
}

// TestCommandsLock holds that a kiln waits for commands.lock while another holds it, and says so once. An interrupt
// ends the wait. The test's clock is synctest's, so its retries take no time.
func TestCommandsLock(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		r := &Repo{store: store{dir: t.TempDir()}}
		other, err := r.store.lock(commandsLock, syscall.LOCK_EX)
		if err != nil {
			t.Fatal(err)
		}

		ctx, cancel := context.WithTimeout(t.Context(), 3*commandsRetry)
		defer cancel()
		var out strings.Builder
		if _, err := r.lockCommands(ctx, "x", &out); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("the wait ended with %v, want the interrupt", err)
		}

		if out.String() != "x: waits while another kiln runs the project's commands\n" {
			t.Errorf("the waiting kiln said %q, want one line that it waits", out.String())
		}

		other()
		out.Reset()
		held, err := r.lockCommands(t.Context(), "x", &out)
		if err != nil || out.Len() > 0 {
			t.Fatalf("once free, the lock answered %v, and the kiln said %q", err, out.String())
		}

		held.release()
	})
}

// TestGateWaitsForLock holds that the gate on a build's work waits while another kiln holds commands.lock, and says
// so. The test's clock is synctest's, so its retries take no time. The wait ends before the gate reads any git.
func TestGateWaitsForLock(t *testing.T) {
	b, _, _ := landingBuild(t)
	synctest.Test(t, func(t *testing.T) {
		other, err := b.r.store.lock(commandsLock, syscall.LOCK_EX)
		if err != nil {
			t.Fatal(err)
		}

		defer other()
		var out strings.Builder
		b.out = &out
		ctx, cancel := context.WithTimeout(t.Context(), 3*commandsRetry)
		defer cancel()
		if _, err := b.judgeWork(ctx, gating{}, b.treeGuard()); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("the gate answered %v, want it to wait until the interrupt", err)
		}

		if out.String() != "x: waits while another kiln runs the project's commands\n" {
			t.Errorf("the waiting gate said %q, want one line that it waits", out.String())
		}
	})
}

// TestNext holds which queued spec a kiln fire takes. One started for a single spec, as kiln accept starts it, takes
// every landing of accepted amendments too. It takes each build kiln tend queued again, which owes a message. A kiln
// accept or kiln tend that found it holding the specs' lane counts on it to.
func TestNext(t *testing.T) {
	b := book{Specs: []*record{{Name: "y", State: queued}, {Name: "x", State: queued, Accepted: true},
		{Name: "z", State: queued, Accepted: true},
		{Name: "o", State: queued, Code: seat{Session: "s", Owed: []message{{Text: "go on"}}}, Tended: true}}}
	var took []Spec
	for {
		r, found := b.next(specsLane, "z", 1)
		if !found {
			break
		}

		took = append(took, r.Name)
	}

	if !slices.Equal(took, []Spec{"x", "z", "o"}) {
		t.Errorf("a kiln fire for z took %q, want the accepted landings x and z, and the tended build o", took)
	}
}

// TestNextFix holds that each lane takes its own records. The monitors' lane takes a fix's record only as an
// accepted landing. A run started for its name or for the landings takes it. The specs' lane takes no fix, so a
// monitor's fix is never a spec's build. The monitors' lane takes no spec.
func TestNextFix(t *testing.T) {
	for name, tc := range map[string]struct {
		lane lane
		only Spec
		want []Spec
	}{
		"kiln fire":                 {lane: specsLane, want: []Spec{"s", "y"}},
		"a kiln accept of the fix":  {lane: monitorsLane, only: "f", want: []Spec{"f"}},
		"a kiln accept of a spec":   {lane: specsLane, only: "s", want: []Spec{"s", "y"}},
		"kiln monitor run, landing": {lane: monitorsLane, only: landings, want: []Spec{"f"}},
	} {
		t.Run(name, func(t *testing.T) {
			b := book{Specs: []*record{{Name: "f", State: queued, Accepted: true, Monitor: true},
				{Name: "g", State: queued, Monitor: true}, {Name: "s", State: queued},
				{Name: "y", State: queued, Accepted: true}}}
			var took []Spec
			for r, found := b.next(tc.lane, tc.only, 1); found; r, found = b.next(tc.lane, tc.only, 1) {
				took = append(took, r.Name)
			}

			if !slices.Equal(took, tc.want) {
				t.Errorf("took %q, want %q", took, tc.want)
			}
		})
	}
}

// TestHaltedTendedBuild holds that a build kiln tend queued again, once a kiln took it and halted, waits for kiln
// fire. A kiln accept of another spec takes its own landing alone, though the build still owes its message.
func TestHaltedTendedBuild(t *testing.T) {
	b := book{Specs: []*record{{Name: "x", State: stopped, Code: seat{Session: "s"}, Why: "w"},
		{Name: "y", State: queued, Accepted: true}}}
	if err := b.resume("x", "a note"); err != nil {
		t.Fatal(err)
	}

	// The kiln tend that took x is gone, so x is left building.
	if took, _ := b.next(specsLane, "x", 1); took.Name != "x" {
		t.Fatalf("kiln tend took %q, want x", took.Name)
	}

	b.requeue(specsLane)
	var took []Spec
	for r, found := b.next(specsLane, "y", 1); found; r, found = b.next(specsLane, "y", 1) {
		took = append(took, r.Name)
	}

	if !slices.Equal(took, []Spec{"y"}) || len(b.find("x").Code.Owed) == 0 {
		t.Errorf("kiln accept y took %q, and x owes %+v; want y alone, and x still owing", took, b.find("x").Code.Owed)
	}
}

// TestRecoverLane holds what a kiln recovers as it takes its lane. It queues again each of its own records left
// building that goes on. kiln monitor run drops each fix cut short. Every record of the other lane stays building,
// since a live kiln may be at work on it.
func TestRecoverLane(t *testing.T) {
	for name, tc := range map[string]struct {
		lane                    lane
		requeued, dropped, left []Spec
	}{
		"kiln fire":        {lane: specsLane, requeued: []Spec{"s", "y"}, left: []Spec{"f", "g"}},
		"kiln monitor run": {lane: monitorsLane, requeued: []Spec{"f"}, dropped: []Spec{"g"}, left: []Spec{"s", "y"}},
	} {
		t.Run(name, func(t *testing.T) {
			b := book{Specs: []*record{{Name: "f", State: building, Accepted: true, Monitor: true},
				{Name: "g", State: building, Monitor: true}, {Name: "s", State: building},
				{Name: "y", State: building, Accepted: true}}}
			b.requeue(tc.lane)
			var requeued, dropped, left []Spec
			for _, r := range b.lost(tc.lane) {
				dropped = append(dropped, r.Name)
			}

			for _, r := range b.Specs {
				switch {
				case r.State == queued:
					requeued = append(requeued, r.Name)
				case !slices.Contains(dropped, r.Name):
					left = append(left, r.Name)
				}
			}

			if !claim.Holds(slices.Equal(requeued, tc.requeued), slices.Equal(dropped, tc.dropped),
				slices.Equal(left, tc.left)) {
				t.Errorf("queued %q, dropped %q, left building %q; want %q, %q and the other lane's %q", requeued,
					dropped, left, tc.requeued, tc.dropped, tc.left)
			}
		})
	}
}

// TestSetKeepsItsBuild holds that a build writes its lines as its own, and changes no other build's record. kiln
// queue may queue a landed spec anew while the kiln that landed it still reads the landing's gauges.
func TestSetKeepsItsBuild(t *testing.T) {
	r := &Repo{store: store{dir: t.TempDir()}}
	err := r.store.update(func(b *book) error {
		b.Specs = []*record{{Name: "x", State: queued, Build: "new"}}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	b := &build{r: r, rec: record{Name: "x", State: landed, Build: "old"}, out: io.Discard}
	b.set(func(r *record) { r.Code.Rounds++ }, entry{Kind: gaugeKind, Gauge: "g"})
	k, _ := r.store.read()
	read, _ := r.store.entries()
	if len(read) != 1 {
		t.Fatalf("the ledger holds %d lines, want the gauge line alone", len(read))
	}

	if !claim.Holds(read[0].Build == "old", b.rec.Build == "old", k.find("x").Code.Rounds == 0) {
		t.Errorf("the landed build wrote its line as %q, goes on as %q, and left the new record at round %d; want "+
			"old, old and 0", read[0].Build, b.rec.Build, k.find("x").Code.Rounds)
	}
}

// TestSetAppliesOnce holds that set applies its change once to the build's copy, though no update can keep it.
func TestSetAppliesOnce(t *testing.T) {
	r := &Repo{store: store{dir: t.TempDir()}}
	err := r.store.update(func(b *book) error {
		b.Specs = []*record{{Name: "x", State: building}}
		return nil
	})

	// No update writes the book while a directory holds the name of the book's temporary file.
	if err := errors.Join(err, os.Mkdir(filepath.Join(r.store.dir, bookFile+".tmp"), 0o700)); err != nil {
		t.Fatal(err)
	}

	var said strings.Builder
	b := &build{r: r, rec: record{Name: "x", State: building}, out: &said}
	b.set(func(r *record) { r.Code.Rounds++ })
	if b.rec.Code.Rounds != 1 || said.Len() == 0 {
		t.Errorf("the build's copy is at round %d, and kiln said %q; want round 1, and that kiln could not record it",
			b.rec.Code.Rounds, said.String())
	}
}

// TestTakeRequeuesOnce holds that only a run's first take queues again what a kiln left building. A record left
// building at a later take is the running kiln's own. So no run builds it twice.
func TestTakeRequeuesOnce(t *testing.T) {
	r := &Repo{store: store{dir: t.TempDir()}}
	in := inLane{lane: specsLane, unlock: func() {}}
	err := r.store.update(func(b *book) error {
		b.Specs = []*record{{Name: "fresh", State: queued}, {Name: "left", State: building, Code: seat{Session: "s"}}}
		return nil
	})

	first, _, took := r.take(in, true)
	second, _, tookNext := r.take(in, false)
	_, found, tookLast := r.take(in, false)
	if err := errors.Join(err, took, tookNext, tookLast); err != nil {
		t.Fatal(err)
	}

	if !claim.Holds(first.Name == "left", second.Name == "fresh", !found) {
		t.Errorf("the run took %q, then %q, and then one more: %v; want left, fresh, and no more", first.Name,
			second.Name, found)
	}
}

// TestAcceptRetires holds that kiln accept retires a landed spec in a commit on main. kiln accept says so as it starts
// that commit's gate, which runs the project's commands and may take minutes. Main then holds no spec file. PRODUCT.md
// gains a line, titled by the spec, whose command shows the spec at a commit on main. kiln holds no record of it.
func TestAcceptRetires(t *testing.T) {
	t.Parallel()
	r, repo := scratchRepo(t)
	const spec = "# Spec 1: x\n\n- **Then**: it answers 42.\n"
	writeAll(t, repo, map[string]string{configFile: `{"gate": ["true"], "rounds": 1}`, ".kiln/specs/x.md": spec})
	shell(t, repo, "git add -A && git commit --quiet -m start")
	waits := record{Name: "x", State: landed, Build: "b-x"}
	if err := r.store.update(func(b *book) error { b.Specs = []*record{&waits}; return nil }); err != nil {
		t.Fatal(err)
	}

	var out strings.Builder
	err := r.Accept(t.Context(), "x", &out)
	const want = "x: gates the commit that retires the spec, on main as it stands\nx: accepted, and main is at "
	if err != nil || !strings.HasPrefix(out.String(), want) {
		t.Fatalf("kiln accept x: %v, and said:\n%s\nwant it to start %q", err, out.String(), want)
	}

	product := shell(t, repo, "git show main:PRODUCT.md")
	retired := regexp.MustCompile("(?m)^- Spec 1: x: `git show ([0-9a-f]{12}):.kiln/specs/x.md`$")
	line := retired.FindStringSubmatch(product)
	if line == nil {
		t.Fatalf("PRODUCT.md holds\n%s\nwant a line for Spec 1: x, with the command that shows its spec", product)
	}

	shown := shell(t, repo, "git show "+line[1]+":.kiln/specs/x.md")
	onMain := exec.Command("git", "merge-base", "--is-ancestor", line[1], "main")
	onMain.Dir = repo
	specs := shell(t, repo, "git ls-tree --name-only main .kiln/specs/")
	k, err := r.store.read()
	held := onMain.Run() == nil
	if !claim.Holds(err == nil, shown == strings.TrimSpace(spec), held, specs == "", k.find("x") == nil) {
		t.Errorf("PRODUCT.md's command shows\n%s\nfrom %s, on main: %v; main's specs are %q; kiln's record of x is "+
			"%+v, %v; want the spec from a commit on main, no spec left, and no record", shown, line[1], held,
			specs, k.find("x"), err)
	}
}

// TestAcceptInterruptedRemovingWorktree holds what the next kiln accept does after an interrupted one. The interrupt
// came as git removed the worktree, once main held the spec's retirement. The next run retires the spec no second
// time. It drops the record, the branch and the worktree.
func TestAcceptInterruptedRemovingWorktree(t *testing.T) {
	t.Parallel()
	r, repo := scratchRepo(t)
	writeAll(t, repo, map[string]string{configFile: `{"gate": ["true"], "rounds": 1}`,
		".kiln/specs/x.md": "# Spec 1: x\n\n- **Then**: it answers 42.\n"})
	shell(t, repo, "git add -A && git commit --quiet -m start")
	given(t, r, []*record{{Name: "x", State: landed, Build: "b-x"}}, nil)
	stalled, goOn := stallGit(t, r, "worktree remove")
	ctx, interrupt := context.WithCancel(t.Context())
	first := make(chan error, 1)
	go func() { first <- r.Accept(ctx, "x", io.Discard) }()
	for !exists(stalled) {
		time.Sleep(10 * time.Millisecond)
	}

	const retired = "docs(x): retire the accepted spec"
	retiredFirst := shell(t, repo, "git log -1 --format=%s main") == retired
	interrupt()
	if err := os.WriteFile(goOn, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	firstErr := <-first
	var out strings.Builder
	err := r.Accept(t.Context(), "x", &out)
	k, readErr := r.store.read()
	retirements := strings.Count(shell(t, repo, "git log --format=%s main"), retired)
	branch := exec.Command("git", "rev-parse", "--verify", "--quiet", "refs/heads/kiln/x")
	branch.Dir = repo
	worktrees := shell(t, repo, "git worktree list")
	if !claim.Holds(retiredFirst, firstErr != nil, err == nil, strings.Contains(out.String(), "\nx: accepted"),
		readErr == nil, k.find("x") == nil, retirements == 1, branch.Run() != nil,
		!strings.Contains(worktrees, "kiln/x"), !exists(string(r.tree("x")))) {
		t.Errorf("main held the retirement as git stalled: %v. The interrupted kiln accept answered %v; the next "+
			"answered %v, and said:\n%s\nThe book holds x %v, %v; main retires it %d times; git lists the worktrees:\n"+
			"%s\nwant the next to accept x, with one retirement, and no record, branch or worktree of x",
			retiredFirst, firstErr, err, &out, k.find("x") != nil, readErr, retirements, worktrees)
	}
}

// TestAcceptDuringReinstall holds that kiln accept, refused while kiln is being reinstalled, changes nothing.
func TestAcceptDuringReinstall(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	release, err := HoldBuilds()
	if err != nil {
		t.Fatal(err)
	}

	defer release()
	r := &Repo{store: store{dir: t.TempDir()}}
	stopped := record{Name: "x", State: stopped, Accepted: true, Build: "b", Code: seat{Rounds: 1}, Why: "w"}
	if err := r.store.update(func(b *book) error { b.Specs = []*record{&stopped}; return nil }); err != nil {
		t.Fatal(err)
	}

	if err := r.Accept(context.Background(), "x", io.Discard); !errors.Is(err, errRefused) {
		t.Errorf("kiln accept during the reinstall answered %v, want it refused", err)
	}

	b, err := r.store.read()
	if err != nil {
		t.Fatal(err)
	}

	if got := *b.find("x"); !reflect.DeepEqual(got, stopped) {
		t.Errorf("a refused accept left %+v, want %+v", got, stopped)
	}
}

// TestRejectBesideAccept holds that kiln reject and kiln accept of one fix never both act on its record. Whichever
// starts second, while the first stalls in git, is refused, at once or once the first ends. The first goes on as it
// would alone: a reject drops the fix, and an accept lands it. Either leaves no worktree or branch of the fix.
func TestRejectBesideAccept(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]race{
		"kiln accept while kiln reject removes the worktree": {stall: "worktree remove"},
		"kiln reject while kiln accept reads the fix's tip":  {stall: "rev-parse --verify HEAD^{commit}", acceptingFirst: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			tc.run(t)
		})
	}
}

// race is a row of TestRejectBesideAccept. stall is the git command, as its arguments start, that stalls the first
// command the first time it runs.
type race struct {
	stall          string
	acceptingFirst bool
}

// run starts the first command, then the second once git stalls the first. It lets git go on once the second ends,
// or after a second. It then holds what both left.
func (tc race) run(t *testing.T) {
	r, repo, main := waitingFix(t)
	stalled, goOn := stallGit(t, r, tc.stall)
	reject := func(out io.Writer) error { return r.Reject(t.Context(), "c", out) }
	accept := func(out io.Writer) error { return r.Accept(t.Context(), "c", out) }
	first, second := reject, accept
	if tc.acceptingFirst {
		first, second = accept, reject
	}

	firstErr, secondErr := make(chan error, 1), make(chan error, 1)
	var firstSaid, secondSaid strings.Builder
	go func() { firstErr <- first(&firstSaid) }()
	for !exists(stalled) {
		time.Sleep(10 * time.Millisecond)
	}

	go func() { secondErr <- second(&secondSaid) }()
	// A second command that waits for the first ends only once the first goes on.
	select {
	case err := <-secondErr:
		secondErr <- err
	case <-time.After(time.Second):
	}

	if err := os.WriteFile(goOn, nil, 0o600); err != nil {
		t.Fatal(err)
	}

	errFirst, errSecond := <-firstErr, <-secondErr
	k, err := r.store.read()
	if err != nil {
		t.Fatal(err)
	}

	moved := git.Rev(shell(t, repo, "git rev-parse main")) != main
	_, err = os.Stat(string(r.tree("c")))
	branch := exec.Command("git", "rev-parse", "--verify", "--quiet", "refs/heads/kiln/c")
	branch.Dir = repo
	left := !errors.Is(err, fs.ErrNotExist) || branch.Run() == nil
	if !claim.Holds(errFirst == nil, errors.Is(errSecond, errRefused), k.find("c") == nil,
		moved == tc.acceptingFirst, !left) {
		t.Errorf("the first answered %v, and said:\n%s\nthe second, during it, answered %v, and said:\n%s\n"+
			"the book holds c %v, main moved %v, and c's worktree or branch is left %v; want the first to go on, "+
			"the second refused, no record, worktree or branch of c, and main moved %v", errFirst, &firstSaid,
			errSecond, &secondSaid, k.find("c") != nil, moved, left, tc.acceptingFirst)
	}
}

// TestRejectThatFails holds the next step kiln status shows once kiln reject fails to remove a fix's worktree. It
// names kiln reject, which ends the drop, and no command the book refuses.
func TestRejectThatFails(t *testing.T) {
	t.Parallel()
	r, _, _ := waitingFix(t)
	stalled, _ := stallGit(t, r, "worktree remove")
	if err := os.WriteFile(stalled+"-fails", nil, 0o600); err != nil {
		t.Fatal(err)
	}

	if err := r.Reject(t.Context(), "c", io.Discard); err == nil {
		t.Fatal("kiln reject answered no error, though git worktree remove failed")
	}

	k, err := r.store.read()
	if err != nil {
		t.Fatal(err)
	}

	rec := k.find("c")
	if rec == nil {
		t.Fatal("a failed kiln reject left no record of c, so nothing names kiln reject c to end the drop")
	}

	rec.Name = "x"
	next := nextStep(*rec, "1a2b3c4d5e6f7a8b")
	if named := namedIn(t, next, rec); !slices.Contains(named, rejectCommand) {
		t.Errorf("%q names kiln %q; want kiln reject among them", next, named)
	}
}

// waitingFix is a repository whose monitor c has a fix waiting on its branch. The check of c finds nothing to fix.
// It answers main's tip.
func waitingFix(t *testing.T) (r *Repo, repo string, main git.Rev) {
	t.Helper()
	r, repo, _ = tendRepo(t, tendConfig)
	writeMonitor(t, repo, "c", map[string]string{"command": "true", "check": `echo '{"fix": false, "summary": "s"}'`})
	shell(t, repo, "git add . && git commit --quiet -m c")
	main = git.Rev(shell(t, repo, "git rev-parse main"))
	if err := r.git.Checkout(t.Context(), r.tree("c"), Spec("c").branch(), main); err != nil {
		t.Fatal(err)
	}

	shell(t, string(r.tree("c")), "echo fixed >fix.txt && git add fix.txt && git commit --quiet -m 'fix(c): f'")
	given(t, r, []*record{{Name: "c", State: waiting, Monitor: true, Build: "b1", Code: seat{Session: "s1"},
		Approved: main,
		Title:    "fix(c): f"}}, nil)
	return r, repo, main
}

// stallGit gives r a git whose first command that starts with command stalls, as a slow one would. It makes the file
// stalled as it stalls, then goes on once the file goOn is there. Once the file stalled-fails is there, that command
// fails.
func stallGit(t *testing.T, r *Repo, command string) (stalled, goOn string) {
	t.Helper()
	realGit, err := exec.LookPath("git")
	if err != nil {
		t.Fatal(err)
	}

	bin := t.TempDir()
	stalled, goOn = filepath.Join(bin, "stalled"), filepath.Join(bin, "go")
	script := fmt.Sprintf("#!/bin/sh\ncase \"$*\" in %[4]q*)\n"+
		"  [ -e %[1]q-fails ] && exit 1\n"+
		"  if mkdir %[1]q 2>/dev/null; then while [ ! -e %[2]q ]; do sleep 0.05; done; fi;;\nesac\nexec %[3]q \"$@\"\n",
		stalled, goOn, realGit, command)
	if err := os.WriteFile(filepath.Join(bin, "git"), []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	if r.git, err = git.New(r.top, append(os.Environ(), "PATH="+bin+":"+os.Getenv("PATH"))); err != nil {
		t.Fatal(err)
	}

	return stalled, goOn
}

func TestAuditDid(t *testing.T) {
	audit := run{role: auditRole, why: reason{Why: whyAudit}}
	findings := run{role: "build", why: reason{Why: whyFindings}}
	for name, tc := range map[string]struct {
		audited bool
		runs    []run
		known   bool
		want    string
	}{
		"no audit run":                {known: true, want: "the audit had not run"},
		"an audit run with no answer": {runs: []run{audit, audit, audit}, known: true, want: "the audit ended with no result"},
		"an audit that sent findings": {audited: true, runs: []run{audit, findings}, known: true, want: "the audit sent findings back"},
		"an audit that found nothing": {audited: true, runs: []run{audit}, known: true, want: "the audit found nothing"},
		"an audit that read the work again": {audited: true, runs: []run{audit, findings, audit}, known: true,
			want: "the audit sent findings back, and read the work 2 times"},
		"an audit with nothing to read":   {audited: true, known: true, want: "the build changed nothing kiln audits, so no audit ran"},
		"a ledger that could not be read": {audited: true, want: "what the audit did is unknown"},
	} {
		t.Run(name, func(t *testing.T) {
			if got := auditDid(tc.audited, tc.runs, tc.known); got != tc.want {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// TestAuditPrompt holds what the audit's prompt names of a build side by side. It names each directory to read, and
// each test that failed at the proof. Of the files the build session changed, it names each harness file as the
// harness's, and no other file. It names no harness file the session left.
func TestAuditPrompt(t *testing.T) {
	t.Parallel()
	b, repo := splitBuild(t, false)
	b.side.helpers = []string{"harness/"}
	shell(t, repo, "mkdir harness && echo 'package harness' >harness/kept.go && git add . && git commit -qm harness")
	shell(t, string(b.tree), "git reset --quiet --hard main && echo 'package harness // changed' >harness/h.go && "+
		"echo 'package x' >x.go && git add . && git commit --quiet -m work")
	main := git.Rev(shell(t, repo, "git rev-parse main"))
	b.set(func(r *record) { r.Tested, r.Proved = main, []string{"TestAT1"} })
	dirs := []string{".", "acceptance/x", "harness"}
	prompt, err := b.auditPrompt(t.Context(), dirs, []string{"harness/h.go", "x.go"}, false)
	if !claim.Holds(err == nil, strings.Contains(prompt, "Audit these directories: `.`, `acceptance/x`, `harness`."),
		strings.Contains(prompt, "failed on these tests: TestAT1. "),
		strings.Contains(prompt, "files of the test harness, which the tests run through: harness/h.go. "),
		!strings.Contains(prompt, "kept.go")) {
		t.Errorf("the audit's prompt is %q, with %v; want the directories, the proof's failing test, TestAT1, and "+
			"the changed harness file alone", prompt, err)
	}
}

// TestNextStep holds the next step to spec 4's table: each command it names is a command the book takes. Each state
// kiln tend takes names it, and no step resumes a session itself.
// TestAuditReply holds how kiln reads an audit's reply, in the form of kiln's contract. It holds what goes back to the
// build, the tally, and the finding lines the ledger gets.
func TestAuditReply(t *testing.T) {
	const tallied = "\n\nread 2 directories, found 1, reported 1"
	const head = "1. x.go:3  bug\n"
	unparsed := func(text string) []finding { return []finding{{Reply: text}} }
	for name, tc := range map[string]struct {
		text  string
		back  bool
		tally *tally
		lines []finding
	}{
		"a reply that found nothing": {text: "All good.\n\nread 2 directories, found 0, reported 0",
			tally: &tally{}},
		"a finding in the contract's form, between prose": {
			text: "I read x.\n\n" + head + "reaches    X answers\n  41\nproof      TestX\n\nThat is all." + tallied,
			back: true, tally: &tally{1, 1},
			lines: []finding{{Parsed: true, Rank: 1, Path: "x.go", Line: 3, Category: "bug", Reaches: "X answers 41",
				Proof: "TestX"}}},
		"findings in a fence, of a whole file and a range": {
			text: "```text\n1. `doc.txt`  false comment\nharm  none\n\n2. y.go:4-9 weak test\ndesign  a table\n```" +
				"\n\nread 2 directories, found 2, reported 2",
			back: true, tally: &tally{2, 2},
			lines: []finding{{Parsed: true, Rank: 1, Path: "doc.txt", Category: "false comment", Harm: "none"},
				{Parsed: true, Rank: 2, Path: "y.go", Line: 4, Category: "weak test", Design: "a table"}}},
		"a cap that cut some": {text: head + "harm  a lost row\n\nread 2 directories, found 7, reported 1",
			back: true, tally: &tally{7, 1},
			lines: []finding{{Parsed: true, Rank: 1, Path: "x.go", Line: 3, Category: "bug", Harm: "a lost row"}}},
		"a reply with no tally": {text: head + "harm  a lost row", back: true,
			lines: unparsed(head + "harm  a lost row")},
		"fewer findings than it reported": {text: head + "harm  h" + "\n\nread 2 directories, found 2, reported 2",
			back: true, tally: &tally{2, 2}, lines: unparsed(head + "harm  h\n\nread 2 directories, found 2, reported 2")},
		"more reported than found": {text: head + "harm  h\n\nread 2 directories, found 0, reported 1",
			tally: &tally{0, 1}, lines: unparsed(head + "harm  h\n\nread 2 directories, found 0, reported 1")},
		"a finding numbered out of turn": {text: "2. x.go:3  bug\nharm  h" + tallied, back: true, tally: &tally{1, 1},
			lines: unparsed("2. x.go:3  bug\nharm  h" + tallied)},
		"a kind the contract does not name": {text: "1. x.go:3  style\nharm  h" + tallied, back: true,
			tally: &tally{1, 1}, lines: unparsed("1. x.go:3  style\nharm  h" + tallied)},
		"a finding with no field": {text: head + "\nharm  h" + tallied, back: true, tally: &tally{1, 1},
			lines: unparsed(head + "\nharm  h" + tallied)},
		"a field given twice": {text: head + "harm  h\nharm  i" + tallied, back: true, tally: &tally{1, 1},
			lines: unparsed(head + "harm  h\nharm  i" + tallied)},
		"prose under a finding's head": {text: head + "It breaks.\nharm  h" + tallied, back: true, tally: &tally{1, 1},
			lines: unparsed(head + "It breaks.\nharm  h" + tallied)},
		"a run-on line that starts with a field's name": {
			text: head + "reaches    X answers when\n  harm is done\nproof      TestX" + tallied, back: true,
			tally: &tally{1, 1}, lines: []finding{{Parsed: true, Rank: 1, Path: "x.go", Line: 3, Category: "bug",
				Reaches: "X answers when harm is done", Proof: "TestX"}}},
		"a field's text run on with no indent": {text: head + "reaches  X answers\n41" + tallied, back: true,
			tally: &tally{1, 1}, lines: unparsed(head + "reaches  X answers\n41" + tallied)},
		"an indented line under a finding's head": {text: head + "  It breaks.\nharm  h" + tallied, back: true,
			tally: &tally{1, 1}, lines: unparsed(head + "  It breaks.\nharm  h" + tallied)},
	} {
		t.Run(name, func(t *testing.T) {
			r := readReply(tc.text)
			back := ""
			if tc.back {
				back = tc.text
			}

			lines := r.lines()
			same := reflect.DeepEqual(r.tally, tc.tally) && reflect.DeepEqual(lines, tc.lines)
			if r.back() != back || !same {
				t.Errorf("back %q, tally %+v, lines %+v\nwant back %q, tally %+v, lines %+v", r.back(), r.tally, lines,
					back, tc.tally, tc.lines)
			}
		})
	}
}

func TestNextStep(t *testing.T) {
	const why = "the gate still failed after its last round:\nreport"
	for name, tc := range map[string]struct {
		rec      record
		commands []string
		// says is text the step holds.
		says string
	}{
		"waiting for UAT": {rec: record{State: landed}, commands: []string{"accept", "queue"}},
		"waiting on its branch with amendments": {
			rec: record{State: amended}, commands: []string{"accept", "reject"},
		},
		"stopped past its last round": {
			rec: record{State: stopped, Code: seat{Session: "s"}, Why: why}, commands: []string{"queue", "tend"},
			says: "kiln queue x, which builds anew",
		},
		"stopped for a kiln error": {
			rec:      record{State: stopped, Code: seat{Session: "s"}, Why: couldNotGoOn + "no disk", Kind: stopKiln},
			commands: []string{"queue", "tend"},
		},
		"a build in build-and-verify stopped": {
			rec: record{State: stopped, Code: seat{Session: "s"}, Verify: seat{Session: "v"}, Why: why}, commands: []string{"queue", "tend"},
		},
		"stopped before its session began": {rec: record{State: stopped, Why: why}, commands: []string{"queue", "tend"}},
		"a landing of accepted amendments stopped past its last round": {
			rec:      record{State: stopped, Accepted: true, Code: seat{Session: "s"}, Why: why},
			commands: []string{"accept", "reject", "tend"},
		},
		"a landing of accepted amendments stopped for a kiln error": {
			rec: record{State: stopped, Accepted: true, Code: seat{Session: "s"}, Why: couldNotGoOn + "main's checkout",
				Kind: stopKiln},
			commands: []string{"accept", "reject", "tend"},
		},
		"a fix waiting on its branch": {
			rec: record{State: waiting, Monitor: true}, commands: []string{"accept", "reject"},
		},
		"a fix's landing stopped": {
			rec: record{State: stopped, Accepted: true, Monitor: true}, commands: []string{"accept", "reject", "tend"},
		},
		"a fix's landing queued": {
			rec: record{State: queued, Accepted: true, Monitor: true}, says: "the next kiln monitor run, which lands it",
		},
		"a fix's landing building": {
			rec:  record{State: building, Accepted: true, Monitor: true, runner: runner{PID: os.Getpid()}},
			says: "wait",
		},
		"a fix's landing whose kiln is gone": {
			rec: record{State: building, Accepted: true, Monitor: true}, says: "run kiln monitor run x, which lands it",
		},
		"a fix building": {
			rec: record{State: building, Monitor: true, Code: seat{Session: "s"}, runner: runner{PID: os.Getpid()}}, says: "wait",
		},
		"a fix whose kiln is gone": {
			rec: record{State: building, Monitor: true, Code: seat{Session: "s"}}, says: "run kiln monitor run x, which drops",
		},
		"a fix stopped": {
			rec: record{State: stopped, Monitor: true, Code: seat{Session: "s"}}, commands: []string{"tend"},
		},
	} {
		t.Run(name, func(t *testing.T) {
			tc.rec.Name = "x"
			next := nextStep(tc.rec, "1a2b3c4d5e6f7a8b")
			named := namedIn(t, next, &tc.rec)
			slices.Sort(named)
			if !claim.Holds(slices.Equal(named, tc.commands), strings.Contains(next, tc.says),
				!strings.Contains(next, "claude --resume")) {
				t.Errorf("%q names kiln %q; want %q, with the text %q, and no claude --resume", next, named,
					tc.commands, tc.says)
			}
		})
	}
}

// TestFixStep holds a fix's next step to spec 4's table in every state, accepted or not, session or none. A
// new state needs no row. An accepted fix that conflicts with main, with no session, names kiln tend and kiln reject
// alone. No session resolves its conflict. One with a session names kiln accept too.
func TestFixStep(t *testing.T) {
	for _, s := range []state{queued, building, stopped, landed, amended, waiting} {
		for _, accepted := range []bool{false, true} {
			for _, session := range []string{"", "s"} {
				rec := record{Name: "x", State: s, Accepted: accepted, Monitor: true, Code: seat{Session: session}}
				namedIn(t, fixStep(rec), &rec)
			}
		}
	}

	conflict := fixConflicts + "docs.txt"
	for name, tc := range map[string]struct {
		session, why string
		kind         stopKind
		want         []string
	}{
		"a conflicted fix with no session": {why: conflict, kind: stopConflict, want: []string{"reject", "tend"}},
		"a conflicted fix with a session": {session: "s", why: conflict, kind: stopConflict,
			want: []string{"accept", "reject", "tend"}},
		"a fix whose session asked as it landed": {session: "s", why: "main rewrote the line\nwhich edit wins?",
			want: []string{"accept", "reject", "tend"}},
	} {
		t.Run(name, func(t *testing.T) {
			rec := record{Name: "x", State: stopped, Accepted: true, Monitor: true, Code: seat{Session: tc.session},
				Why: tc.why, Kind: tc.kind}
			next := fixStep(rec)
			named := namedIn(t, next, &rec)
			slices.Sort(named)
			if !slices.Equal(named, tc.want) {
				t.Errorf("the step %q names kiln %v; want %v", next, named, tc.want)
			}
		})
	}
}

// namedIn is each kiln command the step next names on x. It fails t for one the book refuses the record rec.
func namedIn(t *testing.T, next string, rec *record) []string {
	t.Helper()
	b := book{Specs: []*record{rec}}
	var named []string
	for _, m := range regexp.MustCompile(`kiln (\w+) x\b`).FindAllStringSubmatch(next, -1) {
		named = append(named, m[1])
		if err := b.may(m[1], "x", func(git.Rev) (bool, error) { return true, nil }); err != nil {
			t.Errorf("%s: %q names kiln %s, which the book refuses: %v", shownState(rec), next, m[1], err)
		}
	}

	return named
}

// TestGateSeesTheCommit holds that the gate judges what lands. A file git ignores, which the session left in its
// worktree, is not there when the gate runs. A file the commit holds is, and the session's file stays. Every gate runs
// in one worktree, where a later gate finds no file an earlier gate left.
func TestGateSeesTheCommit(t *testing.T) {
	t.Parallel()
	b, _, _ := landingBuild(t)
	head := git.Rev(shell(t, string(b.tree), `echo '*.golden' >.gitignore && echo 42 >want.golden && `+
		`echo kept >kept.txt && git add -A && git commit --quiet -m work && git rev-parse HEAD`))
	held := heldBy(t, b.r)
	c := config{Gate: []string{"test -e kept.txt", "test -e want.golden", "echo 1 >left.golden"}}
	checks, err := held.atCommit(t.Context(), head, c)
	if err != nil || len(checks) != 3 {
		t.Fatalf("the gate answered %v, and checked %+v; want its three commands checked", err, checks)
	}

	later, err := held.atCommit(t.Context(), head, config{Gate: []string{"pwd", "test -e left.golden"}})
	if err != nil || len(later) != 2 {
		t.Fatalf("a later gate answered %v, and checked %+v; want its two commands checked", err, later)
	}

	_, stays := os.Stat(filepath.Join(string(b.tree), "want.golden"))
	shared := strings.HasSuffix(strings.TrimSpace(later[0].Output), string(filepath.Separator)+gateTree)
	if !claim.Holds(checks[0].Exit == 0, checks[1].Exit != 0, stays == nil, shared, later[1].Exit != 0) {
		t.Errorf("the gate checked %+v, and a later gate %+v; the session's want.golden is %v; want kept.txt seen, "+
			"want.golden unseen, the session's want.golden kept, and the later gate in %s without left.golden",
			checks, later, stays, gateTree)
	}
}

// TestSidesAsQueued holds that a build's sides are kiln.json's when the spec was queued. A kiln.json that main commits
// later, with a second acceptance path, changes no path a session may write.
func TestSidesAsQueued(t *testing.T) {
	t.Parallel()
	b, repo, _ := landingBuild(t)
	b.rec.Approved = git.Rev(shell(t, repo, `echo '{"workflow": "build-and-verify", "gate": ["true"], `+
		`"acceptanceTests": "uat/{spec}/"}' >.kiln/kiln.json && git commit --quiet -am queued && git rev-parse HEAD`))
	shell(t, repo, `echo '{"workflow": "build-and-verify", "gate": ["true"], `+
		`"acceptanceTests": ["uat/{spec}/", "integration/{spec}/"]}' >.kiln/kiln.json && git commit --quiet -am two`)
	s, err := b.sides(t.Context())
	if err != nil || !claim.Holds(s.order == sideBySide, slices.Equal(s.acceptance, []string{"uat/x/"})) {
		t.Errorf("the build's sides are %+v, %v; want side by side, with uat/x/ alone", s, err)
	}
}

// TestFailedGate holds where a failed gate of the work goes. It goes back to the code session as a round, with the
// gate's report, and starts no audit. Side by side, the verify session is owed nothing, and spends no round. There the
// code session's next run opens with the note of the joined tests' files, before the gate's report.
func TestFailedGate(t *testing.T) {
	t.Parallel()
	for name, split := range map[string]bool{"alone": false, "side by side": true} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b, _ := brokenGate(t, split, 0)
			sent, err := b.check(t.Context(), git.Rev(shell(t, string(b.tree), "git rev-parse HEAD")))
			rec := b.now()
			owed := rec.Code.Owed
			round := len(owed) == 1 && owed[0].Why == whyGate && strings.Contains(owed[0].Text, "broken")
			if !claim.Holds(err == nil, sent, !auditStarted(t, b), round, rec.Code.Rounds == 1,
				len(rec.Verify.Owed) == 0, rec.Verify.Rounds == 0) {
				t.Errorf("a failed gate answered %v, %v; the code session is owed %+v in %d rounds, the verify "+
					"session %+v in %d; want a round of the code session with the gate's report, none of the verify "+
					"session's, and no audit", sent, err, owed, rec.Code.Rounds, rec.Verify.Owed, rec.Verify.Rounds)
			}

			if !split {
				return
			}

			prompt := codeRun(t, b)
			note := strings.Index(prompt, "kiln joined the verify session's tests into your branch. They are in "+
				"acceptance/x/x_test.go")
			if report := strings.LastIndex(prompt, "broken"); note < 0 || report < note {
				t.Errorf("the code session's next run was told %q; want the join's note of acceptance/x/x_test.go, "+
					"then the gate's report", prompt)
			}
		})
	}
}

// TestSplitStopKeeps holds that a build side by side whose gate fails past its last round stops. It names the gate,
// with its report. It keeps both sessions' checkouts and branches, which kiln tend resumes.
func TestSplitStopKeeps(t *testing.T) {
	t.Parallel()
	b, repo := brokenGate(t, true, 1)
	_, err := b.check(t.Context(), git.Rev(shell(t, string(b.tree), "git rev-parse HEAD")))
	settled := b.settle(t.Context(), err)
	rec := b.now()
	why := strings.HasPrefix(rec.Why, "the gate still failed after its last round:\n") &&
		strings.Contains(rec.Why, "broken")
	tree, clone := exists(string(b.tree)), exists(string(b.r.clone("x", verifyRole)))
	branches := shell(t, repo, "git branch --list 'kiln/*' --format='%(refname:short)'")
	if !claim.Holds(settled == nil, rec.State == stopped, why, !auditStarted(t, b), tree, clone,
		branches == "kiln/x\nkiln/x.verify") {
		t.Errorf("the gate past the last round answered %v, settled as %v, in the state %s, for %q; it left its "+
			"worktree %v, the verify session's clone %v, and the branches %q; want the build stopped for the gate, "+
			"with its report and no audit, both checkouts, and kiln/x and kiln/x.verify", err, settled, rec.State,
			rec.Why, tree, clone, branches)
	}
}

// brokenGate is a build of x, alone or side by side, with work whose gate prints broken and fails TestAT1. The gate
// passes on main, which holds neither x.txt nor the test. kiln.json gives it 1 round, and spent counts the rounds its
// code session used. For a side-by-side build, kiln proved the verify session's test, acceptance/x/x_test.go, and
// joined it into the work. It answers the build, and its repository.
func brokenGate(t *testing.T, split bool, spent int) (*build, string) {
	var b *build
	var repo string
	if split {
		b, repo = splitBuild(t, false)
		b.side.acceptance = []string{"acceptance/x/"}
	} else {
		b, repo, _ = landingBuild(t)
		b.job = specJob{}
	}

	const gate = `{"gate": ["if test -f x.txt || test -f acceptance/x/x_test.go; then ` +
		`printf -- '--- FAIL: TestAT1 (0.00s)\\nbroken\\nFAIL\\nFAIL\\texample.com/x\\t0.1s\\n'; exit 1; fi"], ` +
		`"rounds": 1}`
	writeAll(t, repo, map[string]string{configFile: gate, ".kiln/agents/audit.md": "Audit it.\n",
		".kiln/agents/build.md": "Build it.\n"})
	shell(t, repo, "git add -A && git commit --quiet -m gate")
	shell(t, string(b.tree), "git reset --quiet --hard main && echo 42 >x.txt && git add x.txt && "+
		"git commit --quiet -m x")
	main := git.Rev(shell(t, repo, "git rev-parse main"))
	b.set(func(r *record) {
		r.Approved, r.Tested, r.Code.Rounds, r.Code.Session = main, main, spent, claude.NewID()
	})

	replies(t, b, `{"type":"result","is_error":false,"result":"done"}`)
	if !split {
		return b, repo
	}

	clone := string(b.r.clone("x", verifyRole))
	shell(t, clone, "git pull --quiet --ff-only "+repo+" main && mkdir -p acceptance/x && "+
		"echo 'package x' >acceptance/x/x_test.go")
	if joined, err := b.prove(t.Context()); err != nil || !joined {
		t.Fatalf("the proof and join answered %v, %v; want a join", joined, err)
	}

	return b, repo
}

// codeRun runs b's code session with what kiln owes it, and answers the prompt the run was told.
func codeRun(t *testing.T, b *build) string {
	saw := t.TempDir()
	program := filepath.Join(t.TempDir(), "claude")
	script := fmt.Sprintf("#!/bin/sh\ncat >%s/prompt\n"+
		`echo '{"type":"result","is_error":false,"result":"done"}'`+"\n", saw)
	if err := os.WriteFile(program, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	b.r.claude = claude.New(claude.Config{Program: program, Sessions: filepath.Join(t.TempDir(), "sessions")})
	if _, err := b.tell(t.Context(), []seatName{codeSeat}); err != nil {
		t.Fatal(err)
	}

	return readFile(t, saw, "prompt")
}

// auditStarted is whether the ledger holds the start of an audit of b's work.
func auditStarted(t *testing.T, b *build) bool {
	entries, err := b.r.store.entries()
	if err != nil {
		t.Fatal(err)
	}

	return slices.ContainsFunc(entries, func(e entry) bool { return e.Kind == startKind && e.Role == auditRole })
}

// TestWaitsWithAmendments holds that a build whose work holds amendments waits on its branch, and main stays where it
// was. Its record holds the amendments. Its summary notifies of the state kiln status shows, and holds the amendments.
// The next step names kiln accept and kiln reject.
func TestWaitsWithAmendments(t *testing.T) {
	t.Parallel()
	b, repo, main := landingBuild(t)
	const amendments = "# Amendments to .kiln/specs/x.md\n\n### New\n\n- **Then**: it answers 43.\n\n" +
		"### Reason\n\n42 is taken.\n"
	writeAll(t, string(b.tree), map[string]string{"x.txt": "43\n", ".kiln/specs/x.amend.md": amendments})
	shell(t, string(b.tree), "git add -A && git commit --quiet -m x")
	// The approval is a commit off main that holds the spec, so main stays where the build found it.
	approved := git.Rev(shell(t, repo, "mkdir -p .kiln/specs && echo '# Spec 1: x' >.kiln/specs/x.md && "+
		"git add .kiln/specs && tree=$(git write-tree) && git rm --quiet -r --cached .kiln/specs && "+
		"rm -r .kiln/specs && git commit-tree $tree -p HEAD -m spec"))
	b.set(nil, entry{Kind: builtKind, Spec: "x", Approved: approved})
	var out strings.Builder
	b.out = &out
	if back, err := b.waitOrLand(t.Context()); err != nil || back.report != "" {
		t.Fatalf("the build answered %+v, %v; want it to wait", back, err)
	}

	b.waits(t.Context())
	tip := git.Rev(shell(t, repo, "git rev-parse main"))
	onBranch := shell(t, repo, "git show kiln/x:x.txt")
	rec := b.now()
	said := out.String()
	if !claim.Holds(tip == main, onBranch == "43", rec.State == amended, rec.Amendments == amendments,
		strings.HasPrefix(said, "x: waits on kiln/x, with amendments for UAT\n"),
		strings.Count(said, "\x1b]9;") == 1,
		strings.Contains(said, "\x1b]9;kiln: x waiting on its branch with amendments\a"),
		strings.Contains(said, "\n  # Amendments to .kiln/specs/x.md\n"), strings.Contains(said, "\n  42 is taken.\n"),
		regexp.MustCompile(`\n {2}next: .*kiln accept x\b.*kiln reject x\b`).MatchString(said)) {
		t.Errorf("main moved from %s to %s; kiln/x holds x.txt %q; x is %s with amendments %q; kiln said:\n%q\nwant "+
			"main unmoved, the work on kiln/x, x waiting with its amendments, and a summary that notifies once, "+
			"holds the amendments, and names kiln accept and kiln reject", main, tip, onBranch, rec.State,
			rec.Amendments, said)
	}

	// kiln tui reads the amendments from the ledger, and shows them after the spec.
	specs, err := view{b.r}.Specs(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	built := specs[0].Builds[len(specs[0].Builds)-1]
	text, err := view{b.r}.Text(t.Context(), built)
	if !claim.Holds(err == nil, built.Amendments == amendments, strings.HasSuffix(text, "\n---\n\n"+amendments)) {
		t.Errorf("kiln tui reads the amendments %q, and the text %q, %v; want %q after the spec", built.Amendments,
			text, err, amendments)
	}
}

// TestLandChanges holds that main moves only to work that changes it. A session that ended with no result can leave
// its branch at main's tip. That work goes back to the session.
func TestLandChanges(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		work   string
		landed bool
	}{
		"work that changes a file lands":     {work: "echo 42 >x && git add x && git commit --quiet -m x", landed: true},
		"work that changes nothing does not": {work: "true"},
		"an empty commit changes nothing":    {work: "git commit --quiet --allow-empty -m nothing"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b, repo, main := landingBuild(t)
			shell(t, string(b.tree), tc.work)
			head := git.Rev(shell(t, string(b.tree), "git rev-parse HEAD"))
			landed, back, err := b.land(t.Context(), head, nil)
			if err != nil {
				t.Fatal(err)
			}

			tip := git.Rev(shell(t, repo, "git rev-parse main"))
			got := landing{landed: landed != "", atLanded: tip == landed, atMain: tip == main,
				unchanged: back.why == whyUnchanged}
			want := landing{landed: tc.landed, atLanded: tc.landed, atMain: !tc.landed, unchanged: !tc.landed}
			if got != want {
				t.Errorf("landed %q, main at %s, setback %+v: %+v; want %+v", landed, tip, back, got, want)
			}

			// The ledger tells the landing's gate from a gate of the work, which runs once the landing ends.
			if _, err := b.gate(t.Context(), ""); err != nil {
				t.Fatal(err)
			}

			gates := map[bool]string{true: "[true false]", false: "[false]"}[tc.landed]
			if got := gateLines(t, b.r); got != gates {
				t.Errorf("the gate lines say landing %s, want %s", got, gates)
			}
		})
	}
}

// TestLandOnMovedMain holds that main moves only to work gated on it. Main gained a commit since the work began. The
// gate ran on the landing's commit, which holds the work and has main's new commit as its parent.
func TestLandOnMovedMain(t *testing.T) {
	t.Parallel()
	b, repo, _ := landingBuild(t)
	gated := filepath.Join(t.TempDir(), "gated")
	shell(t, repo, fmt.Sprintf(`echo '{"gate": ["git rev-parse HEAD >>%s"], "rounds": 1}' >.kiln/kiln.json && `+
		`git commit --quiet -am moved`, gated))
	moved := shell(t, repo, "git rev-parse main")
	shell(t, string(b.tree), "echo 42 >x.txt && git add x.txt && git commit --quiet -m x")
	head := git.Rev(shell(t, string(b.tree), "git rev-parse HEAD"))
	landed, back, err := b.land(t.Context(), head, nil)
	if err != nil {
		t.Fatal(err)
	}

	tip := shell(t, repo, "git rev-parse main")
	ran, _ := os.ReadFile(gated)
	onMoved := shell(t, repo, "git merge-base --is-ancestor "+moved+" main && echo yes || echo no")
	work := shell(t, repo, "git show main:x.txt")
	if !claim.Holds(string(landed) == tip, slices.Contains(strings.Fields(string(ran)), tip), onMoved == "yes",
		work == "42") {
		t.Errorf("landed %q, setback %+v, main at %s holding x.txt %q, on %s: %s; the gate ran on %q; want main at a "+
			"gated commit on %s, with the work", landed, back, tip, work, moved, onMoved, ran, moved)
	}
}

// TestLandInTheWay holds that a file of the developer's in main's checkout, which the work adds, stops the landing.
// The work never goes back to the session, which could not move the file. kiln tend then goes on with the build.
func TestLandInTheWay(t *testing.T) {
	t.Parallel()
	b, repo, main := landingBuild(t)
	shell(t, string(b.tree), "echo 42 >x.txt && git add x.txt && git commit --quiet -m x")
	shell(t, repo, "echo mine >x.txt")
	head := git.Rev(shell(t, string(b.tree), "git rev-parse HEAD"))
	landed, back, err := b.land(t.Context(), head, nil)
	tip := git.Rev(shell(t, repo, "git rev-parse main"))
	if !claim.Holds(err != nil && strings.Contains(err.Error(), "in the way of the landing"),
		err != nil && strings.Contains(err.Error(), "x.txt"), landed == "", back.why == "", tip == main) {
		t.Errorf("the landing answered %q, %+v, %v, and left main at %s; want an error naming x.txt, no setback, "+
			"and main at %s", landed, back, err, tip, main)
	}
}

// TestSetbackSays holds what kiln says of work that goes back to the session, to the developer and to the session.
// A conflict, or work that changes nothing on main, never reads as a failed gate. A conflict's prompt names each file
// in conflict, and asks for git merge main. Past the last round, the stop says the same.
func TestSetbackSays(t *testing.T) {
	t.Parallel()
	const x = "echo %d >x.txt && git add x.txt && git commit --quiet -m x"
	for name, tc := range map[string]struct {
		// work is what the session committed, and main what main gained since the build began.
		work, main string
		// said is what the developer reads, opens how the session's prompt opens, and stops how the stop says it.
		said, opens, stops string
		// holds is text the session's prompt holds.
		holds []string
	}{
		"a conflict with main": {work: fmt.Sprintf(x, 42), main: fmt.Sprintf(x, 43),
			said: "the work conflicts with main", opens: "Main moved, and your work conflicts with it",
			stops: "the work still conflicts with main after its last round", holds: []string{"x.txt", "git merge main"}},
		"work that changes nothing on main": {work: "true", said: "the work changes nothing on main",
			opens: "Your work changes nothing on main", stops: "the work still changes nothing on main after its last round"},
	} {
		t.Run(name, func(t *testing.T) {
			sendBack := setbackOf(t, tc.work, tc.main)
			var out strings.Builder
			prompt, err := sendBack(&out)
			if err != nil {
				t.Fatal(err)
			}

			said := "x: " + tc.said + "; it goes back to the session, round 1 of 1\n"
			_, err = sendBack(io.Discard)
			stop, _ := errors.AsType[*outOfRounds](err)
			if !claim.Holds(out.String() == said, strings.HasPrefix(prompt, tc.opens),
				containsAll(prompt, tc.holds), stop != nil && strings.HasPrefix(stop.Why, tc.stops)) {
				t.Errorf("kiln said %q, told the session %q, and stopped for %v; want %q, a prompt opening %q "+
					"and holding %q, and a stop for %q", out.String(), prompt, err, said, tc.opens, tc.holds, tc.stops)
			}
		})
	}
}

// containsAll is whether text holds each of parts.
func containsAll(text string, parts []string) bool {
	return !slices.ContainsFunc(parts, func(p string) bool { return !strings.Contains(text, p) })
}

// setbackOf is a build of x, with 1 round, that meets a setback each time sendBack runs it. It lands work, after main
// gained main. sendBack answers the prompt kiln owes the session, and writes what kiln says to out.
func setbackOf(t *testing.T, work, main string) (sendBack func(io.Writer) (string, error)) {
	b, repo, _ := landingBuild(t)
	b.set(func(r *record) { r.Limit = new(1) })
	shell(t, string(b.tree), work)
	if main != "" {
		shell(t, repo, main)
	}

	head := git.Rev(shell(t, string(b.tree), "git rev-parse HEAD"))
	return func(out io.Writer) (string, error) {
		b.out = out
		_, back, err := b.land(t.Context(), head, nil)
		if err == nil {
			err = b.goBack(codeSeat, back)
		}

		if owed := b.now().Code.Owed; err == nil && len(owed) > 0 {
			return owed[len(owed)-1].Text, nil
		}

		return "", err
	}
}

// gateLines says, of each gate line in r's ledger, whether it gated a landing.
func gateLines(t *testing.T, r *Repo) string {
	entries, err := r.store.entries()
	if err != nil {
		t.Fatal(err)
	}

	var landings []bool
	for _, e := range entries {
		if e.Kind == gateKind {
			landings = append(landings, e.Landing)
		}
	}

	return fmt.Sprint(landings)
}

// TestLandedBefore holds what the next kiln makes of an accepted landing that moved main before kiln died. kiln fire
// retires the spec, and kiln monitor run ends the fix landed. Neither lands it again.
func TestLandedBefore(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		monitor bool
		next    func(*build, context.Context) error
		outcome string
	}{
		"kiln fire retires an accepted spec": {next: (*build).run, outcome: outAccepted},
		"kiln monitor run ends an accepted fix landed": {monitor: true, outcome: outLanded,
			next: func(b *build, ctx context.Context) error { return b.r.dropLost(ctx, b.rec, b.out) }},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			next, landed := landedThenKilled(t, tc.monitor)
			if err := tc.next(next, t.Context()); err != nil {
				t.Fatal(err)
			}

			k, _ := next.r.store.read()
			entries, _ := next.r.store.entries()
			last := entries[len(entries)-1]
			tip := git.Rev(shell(t, next.r.top, "git rev-parse main"))
			if !claim.Holds(tip == landed, k.find("x") == nil, last.Outcome == tc.outcome) {
				t.Errorf("main at %s, landed at %s; x is %s, ending %q; want x %s, main held at its landing",
					short(tip), short(landed), thenOf(k.find("x")), last.Outcome, tc.outcome)
			}
		})
	}
}

// TestOpenInWorktree holds that kiln opened in a linked worktree keeps its records in the git directory every worktree
// shares.
func TestOpenInWorktree(t *testing.T) {
	t.Parallel()
	repo, tree := t.TempDir(), filepath.Join(t.TempDir(), "tree")
	shell(t, repo, "git init --quiet -b main && "+
		"git -c user.name=t -c user.email=t@t commit --quiet --allow-empty -m first && "+
		"git worktree add --quiet --detach '"+tree+"'")
	r, err := Open(t.Context(), tree, os.Environ())
	if err != nil {
		t.Fatal(err)
	}

	want := strings.TrimSpace(shell(t, repo, "git rev-parse --path-format=absolute --git-common-dir"))
	if r.common != want {
		t.Errorf("kiln opened in a worktree keeps its records in %s; want %s", r.common, want)
	}
}

// landedThenKilled is the build of x, an accepted landing, as the next kiln takes it up. The kiln before died once its
// landing moved main. It answers the commit main moved to. A monitor's build is the fix of the monitor x.
func landedThenKilled(t *testing.T, monitor bool) (*build, git.Rev) {
	b, repo, _ := landingBuild(t)
	writeMonitor(t, repo, "x", map[string]string{"command": "true",
		"monitor.json": `{"hours": 1, "writesTests": true}`})
	shell(t, repo, "git add . && git commit --quiet -m monitor")
	b.rec = record{Name: "x", State: building, Accepted: true, Monitor: monitor, Build: "b",
		Approved: git.Rev(shell(t, repo, "git rev-parse HEAD"))}
	err := b.r.store.update(func(k *book) error { k.Specs = []*record{new(b.rec)}; return nil })
	if err != nil {
		t.Fatal(err)
	}

	shell(t, string(b.tree), "echo 42 >x && git add x && git commit --quiet -m x")
	landed, _, err := b.land(t.Context(), git.Rev(shell(t, string(b.tree), "git rev-parse HEAD")), nil)
	if err != nil || landed == "" {
		t.Fatalf("the landing answered %q, %v", landed, err)
	}

	k, err := b.r.store.read()
	if err != nil {
		t.Fatal(err)
	}

	return &build{r: b.r, rec: *k.find("x"), tree: b.tree, out: io.Discard}, landed
}

// landing is what TestLandChanges compares of a landing. It holds whether it landed, where main is, and whether the
// work went back unchanged.
type landing struct {
	landed, atLanded, atMain, unchanged bool
}

// landingBuild is a build of x in a new repository, on its branch from main. It answers the repository, and main.
func landingBuild(t *testing.T) (*build, string, git.Rev) {
	repo := t.TempDir()
	shell(t, repo, `git init --quiet -b main && git config user.name t && git config user.email t@t && `+
		`mkdir .kiln && echo '{"gate": ["true"], "rounds": 1}' >.kiln/kiln.json && git add . && `+
		`git commit --quiet -m start`)
	main := git.Rev(shell(t, repo, "git rev-parse HEAD"))
	r, err := Open(t.Context(), repo, os.Environ())
	if err != nil {
		t.Fatal(err)
	}

	rec := record{Name: "x", State: building, Build: "b1"}
	if err := r.store.update(func(k *book) error { k.Specs = []*record{&rec}; return nil }); err != nil {
		t.Fatal(err)
	}

	b := &build{r: r, rec: rec, tree: r.tree("x"), out: io.Discard}
	if err := r.git.Checkout(t.Context(), b.tree, Spec("x").branch(), main); err != nil {
		t.Fatal(err)
	}

	return b, repo, main
}

// TestSplitLanding holds how a build with a verify session ends once its work passed the gate. Work that changes
// nothing goes back to the build session alone. A conflict with main goes to the build session once. kiln merges
// main into the verify session's clone, and the join meets the conflict. An accepted build lands, and its spec retires.
func TestSplitLanding(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		accepted bool
		// code is what the build session wrote, and main what main gained since the build began.
		code, main string
		// build is what the build session is told next, or "" once the work landed.
		build string
	}{
		"work that changes nothing goes to the build session": {build: unchanged},
		"a conflict goes to the build session, once": {code: "42", main: "43",
			build: fmt.Sprintf(joinConflicts, "kiln/x.verify", "x.txt")},
		"an accepted build lands, and its spec retires": {accepted: true, code: "42"},
	} {
		t.Run(name, func(t *testing.T) {
			b, repo := splitBuild(t, tc.accepted)
			for dir, text := range map[string]string{string(b.tree): tc.code, repo: tc.main} {
				if text != "" {
					shell(t, dir, "echo "+text+" >x.txt && git add x.txt && git commit --quiet -m x")
				}
			}

			told := passedThenTold(t, b)
			merged, _ := os.ReadFile(filepath.Join(string(b.r.clone("x", verifyRole)), "x.txt"))
			retired := exec.Command("git", "-C", repo, "cat-file", "-e", "main:.kiln/specs/x.md").Run() != nil
			if !claim.Holds(told == tc.build, len(b.now().Verify.Owed) == 0,
				strings.TrimSpace(string(merged)) == tc.main, retired == tc.accepted) {
				t.Errorf("the build session is told %q, and the verify session %+v. The verify clone holds %q, "+
					"and the spec retired: %v. Want %q, nothing, %q, %v.", told, b.now().Verify.Owed, merged, retired,
					tc.build, tc.main, tc.accepted)
			}
		})
	}
}

// TestTestsConflictGoToVerify holds that a landing's conflict in the verify session's tests goes to that session
// alone. kiln merges main into its clone, where the conflict arises. The build session is told nothing.
func TestTestsConflictGoToVerify(t *testing.T) {
	t.Parallel()
	b, repo := splitBuild(t, true)
	const tests = "mkdir -p acceptance/x && echo %s >acceptance/x/notes.txt && git add . && git commit --quiet -m t"
	// The work holds the verify session's tests, as a join left them.
	shell(t, string(b.r.clone("x", verifyRole)), fmt.Sprintf(tests, "verify"))
	shell(t, string(b.tree), fmt.Sprintf(tests, "verify")+" && echo 42 >x.txt && git add x.txt && git commit -qm x")
	shell(t, repo, fmt.Sprintf(tests, "main"))
	told := passedThenTold(t, b)
	owed := b.now().Verify.Owed
	want := fmt.Sprintf(conflicts, "acceptance/x/notes.txt")
	if !claim.Holds(told == "", len(owed) == 1 && owed[0].Text == want) {
		t.Errorf("the build session is told %q, and the verify session %+v; want nothing, and %q", told, owed, want)
	}
}

// TestJoinAfterCutShort holds that kiln joins nothing while a run of the build session was cut short. That session is
// told its messages again first. So a kill while it answers a join's conflict owes the conflict once.
func TestJoinAfterCutShort(t *testing.T) {
	t.Parallel()
	b, repo := splitBuild(t, false)
	shell(t, string(b.tree), "echo 42 >x.txt && git add x.txt && git commit --quiet -m x")
	shell(t, repo, "echo 43 >x.txt && git add x.txt && git commit --quiet -m x")
	if err := b.mergeMain(t.Context()); err != nil {
		t.Fatal(err)
	}

	var owed [2]int
	for i, from := range []*int64{new(int64(0)), nil} {
		b.set(func(r *record) { r.Code.From = from })
		if _, err := b.prove(t.Context()); err != nil {
			t.Fatal(err)
		}

		owed[i] = len(b.now().Code.Owed)
	}

	if owed != [2]int{0, 1} {
		t.Errorf("kiln owed the build session %v messages, cut short and then not; want none, then the conflict", owed)
	}
}

// TestVerifyUnfinishedMerge holds what kiln makes of a merge the verify session left unfinished. It goes back to that
// session as a round, with the files that still conflict, as the build session's does. Past the last round, the build
// stops for the conflict, and not as an error of kiln's.
func TestVerifyUnfinishedMerge(t *testing.T) {
	t.Parallel()
	t.Run("a round is left", func(t *testing.T) {
		t.Parallel()
		b, proved, err := unfinishedVerify(t, 2)
		owed, want := b.now().Verify.Owed, fmt.Sprintf(unfinished, unfinishedFile)
		told := ""
		if len(owed) > 0 {
			told = owed[len(owed)-1].Text
		}

		if !claim.Holds(err == nil, !proved, told == want, b.now().Verify.Rounds == 2) {
			t.Errorf("kiln proved %v, answered %v, and told the verify session %q, round %d; want round 2, "+
				"which says %q", proved, err, told, b.now().Verify.Rounds, want)
		}
	})

	t.Run("past the last round", func(t *testing.T) {
		t.Parallel()
		b, _, err := unfinishedVerify(t, 1)
		stop, stopped := errors.AsType[*outOfRounds](err)
		if !stopped || !claim.Holds(strings.Contains(stop.Why, unfinishedFile),
			slices.Equal(stop.Failing, []string{unfinishedFile}), len(b.now().Verify.Owed) == 0) {
			t.Errorf("kiln answered %v, owing the verify session %+v; want the build stopped for the conflict in %s",
				err, b.now().Verify.Owed, unfinishedFile)
		}
	})
}

// unfinishedFile is the test both the verify session and main wrote, in TestVerifyUnfinishedMerge.
const unfinishedFile = "acceptance/x/x_test.go"

// unfinishedVerify is a build of x, beside a verify session, given rounds. main and the verify session wrote
// unfinishedFile apart. kiln merged main into the session's clone, and the session ran `git merge main || true`.
// unfinishedVerify answers the build, and what kiln's prove then answered.
func unfinishedVerify(t *testing.T, rounds int) (*build, bool, error) {
	b, repo := splitBuild(t, false)
	clone := string(b.r.clone("x", verifyRole))
	const write = "mkdir -p acceptance/x && echo %s >" + unfinishedFile + " && git add . && git commit --quiet -m t"
	shell(t, clone, fmt.Sprintf(write, "verify"))
	shell(t, repo, fmt.Sprintf(write, "main"))
	b.set(func(r *record) { r.Verify.Session, r.Limit = "v", new(rounds) })
	if err := b.mergeMain(t.Context()); err != nil {
		t.Fatal(err)
	}

	shell(t, clone, "git merge --quiet main || true")
	b.set(func(r *record) { paid(r, verifySeat, len(r.Verify.Owed)) })
	proved, err := b.prove(t.Context())
	return b, proved, err
}

// passedThenTold takes b's passed work to its end, and sends back what kept it there. Then it proves and joins, as
// the loop does before the next run. It answers each message kiln then owes the build session, or "" for none.
func passedThenTold(t *testing.T, b *build) string {
	back, err := specJob{}.passed(t.Context(), b, "")
	if err == nil && back.why != "" {
		err = specJob{}.goneBack(t.Context(), b, back)
	}

	if err == nil && back.why != "" {
		_, err = b.prove(t.Context())
	}

	if err != nil {
		t.Fatal(err)
	}

	var told []string
	for _, m := range b.now().Code.Owed {
		told = append(told, m.Text)
	}

	return strings.Join(told, "\n\nAND\n\n")
}

// splitBuild is landingBuild's build of x, with a verify session's clone. Main holds the spec, the audit has read the
// work, and kiln.json gives it 1 round. The work holds the proved commit, which is main's. It answers the repository.
func splitBuild(t *testing.T, accepted bool) (*build, string) {
	b, repo, _ := landingBuild(t)
	shell(t, repo, "mkdir -p .kiln/specs && echo '# X' >.kiln/specs/x.md && git add . && git commit --quiet -m spec")
	shell(t, string(b.tree), "git reset --quiet --hard main")
	b.side, b.order, b.job = &sides{order: sideBySide}, sideBySide, specJob{}
	if err := b.cloneVerify(t.Context()); err != nil {
		t.Fatal(err)
	}

	main := git.Rev(shell(t, repo, "git rev-parse main"))
	b.set(func(r *record) { r.Accepted, r.Limit, r.Audited, r.Tested = accepted, new(1), main, main })
	return b, repo
}

// shell runs script with sh in dir, and answers what it printed.
func shell(t *testing.T, dir, script string) string {
	cmd := exec.Command("/bin/sh", "-c", script)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", script, err, out)
	}

	return strings.TrimSpace(string(out))
}

// edit is a shell command that edits file in place with script, a sed script quoted for sh. BSD's sed and GNU's
// both take -i.orig, a suffix with no space, and the command removes the copy named file.orig.
func edit(script, file string) string {
	return "sed -i.orig " + script + " " + file + " && rm " + file + ".orig"
}

// TestGaugeRules holds what a gauge's output reads as, and when a reading crossed its line.
func TestGaugeRules(t *testing.T) {
	type reading struct {
		value float64
		ok    bool
	}
	for out, want := range map[string]reading{
		"12\n":                    {12, true},
		"mutants: 152\n  82.5 \n": {82.5, true},
		"      2\n":               {2, true},
		"-1e3":                    {-1000, true},
		"0":                       {0, true},
		"":                        {},
		"82%\n":                   {},
		"0x10\n":                  {},
		"NaN\n":                   {},
		"Inf\n":                   {},
		"82.5\ndone\n":            {},
	} {
		var got reading
		if got.value, got.ok = readingOf(out); got != want {
			t.Errorf("%q reads as %v, %v, want %v, %v", out, got.value, got.ok, want.value, want.ok)
		}
	}

	// An interrupt of kiln is not the command's failure, so it reads no unknown.
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	if _, err := (config{}).shell(nil).readGauge(ctx, gaugeTreeOf(t, "sleep 10"), counted, ""); err == nil {
		t.Error("an interrupted gauge answers no error")
	}

	at := func(v float64) *float64 { return &v }
	for name, tc := range map[string]struct {
		line    gaugeLine
		value   *float64
		crossed bool
	}{
		"below a min crossed":       {gaugeLine{AtLeast: at(80)}, at(79.9), true},
		"on a min did not":          {gaugeLine{AtLeast: at(80)}, at(80), false},
		"above a max crossed":       {gaugeLine{AtMost: at(0)}, at(1), true},
		"on a max did not":          {gaugeLine{AtMost: at(0)}, at(0), false},
		"an unknown reading never":  {gaugeLine{AtLeast: at(80)}, nil, false},
		"nor against a max of zero": {gaugeLine{AtMost: at(0)}, nil, false},
	} {
		if got := tc.line.crossed(tc.value); got != tc.crossed {
			t.Errorf("%s: crossed is %v", name, got)
		}
	}
}

// TestGaugeVerdict holds how a monitor's run reads its gauge: as a check's verdict, summed up as kiln status shows
// it. A reading kiln could not take couldn't run, and says why.
func TestGaugeVerdict(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		command, summary, found string
		ran, fix                bool
		limit                   time.Duration
	}{
		"on its line":                 {command: "echo 0", ran: true, summary: "count: 0, line ≤ 0"},
		"crossed":                     {command: "echo a.txt is low; echo 1", ran: true, fix: true, summary: "count: 1, line ≤ 0, crossed", found: "a.txt is low"},
		"no number":                   {command: "echo nothing to read", summary: "count: its command's last line is no number"},
		"nothing printed":             {command: "true", ran: true, summary: "count: nothing to read in the whole repository, as its command printed nothing"},
		"a command that says why":     {command: "echo no such tool >&2; echo 3; exit 1", summary: "no such tool"},
		"a command that says nothing": {command: "exit 3", summary: "count: its command failed: exit status 3"},
		"a command that runs past":    {command: "echo 1; sleep 30", limit: 500 * time.Millisecond, summary: "count: its command ran past kiln.json's timeout of 500ms, so kiln killed it"},
	} {
		s := config{Timeout: timeout(tc.limit)}.shell(os.Environ())
		c, err := s.measured(t.Context(), gaugeTreeOf(t, tc.command), counted, "")
		got := fmt.Sprintf("%v %v %q %q", c.ran, c.fix, c.summary, c.found)
		if want := fmt.Sprintf("%v %v %q %q", tc.ran, tc.fix, tc.summary, tc.found); err != nil || got != want {
			t.Errorf("%s: got %s, %v; want %s", name, got, err, want)
		}
	}
}

// TestGaugePrompt holds what the fix's first message says of a crossed gauge. That message names the gauge's path,
// the reading beside the line, and each line printed above the number.
func TestGaugePrompt(t *testing.T) {
	t.Parallel()
	s := config{}.shell(os.Environ())
	c, err := s.measured(t.Context(), gaugeTreeOf(t, "echo low: a.txt; echo low: b.txt; echo 2"), counted, "")
	if err != nil {
		t.Fatal(err)
	}

	prompt := (&fixing{monitor: counted, checked: c}).prompt("")
	want := "The monitor's gauge, `.kiln/monitors/count/gauge`, crossed its line over the whole repository: " +
		"count: 2, line ≤ 0, crossed\n\nIt printed:\n\nlow: a.txt\nlow: b.txt\n\n"
	if !strings.HasPrefix(prompt, want) {
		t.Errorf("the fix's first message is\n%s\nwant it to open with\n%s", prompt, want)
	}
}

// counted is a monitor count that holds a gauge alone, whose line is a max of 0.
var counted = monitor{Name: "count", finder: gaugeScript, AtMost: new(0.0)}

// gaugeTreeOf is a new tree, in which counted's gauge runs command.
func gaugeTreeOf(t *testing.T, command string) git.Worktree {
	t.Helper()
	tree := t.TempDir()
	writeMonitor(t, tree, string(counted.Name), map[string]string{gaugeScript: "#!/bin/sh\n" + command + "\n"})
	return git.Worktree(tree)
}

// TestGaugeTree holds that a gauge which leaves a file git can't remove stops no later reading. Each landing gets a
// reading of each gauge, and each monitor's run gets one too.
func TestGaugeTree(t *testing.T) {
	t.Parallel()
	r, repo := scratchRepo(t)
	t.Cleanup(func() { _ = removeTree(r.trees) })
	writeAll(t, repo, map[string]string{configFile: `{"gate": ["true"], "rounds": 1}`})
	writeMonitor(t, repo, "n", map[string]string{"gauge": leavesReadOnly, "monitor.json": `{"atMost": 5}`})
	shell(t, repo, "git add . && git commit --quiet -m start")
	b := &build{r: r, rec: record{Name: "x", Build: "b-x"}, out: io.Discard}
	for landing := range 2 {
		shell(t, repo, fmt.Sprintf("git commit --quiet --allow-empty -m landing-%d", landing))
		b.onto, b.landed = b.landed, git.Rev(shell(t, repo, "git rev-parse HEAD"))
		if err := b.readGauges(t.Context()); err != nil {
			t.Fatal(err)
		}
	}

	if read := gaugeReadings(t, r); len(read) != 2 {
		t.Errorf("the landings read %v, want a reading of 1 for each of 2", read)
	}

	// A monitor's run reads its gauge in the monitors' own worktree, which a check then shares. u's check is awk, which
	// runs only by its path.
	writeMonitor(t, repo, "m", map[string]string{"gauge": leavesReadOnly, "monitor.json": `{"atMost": 5}`})
	writeMonitor(t, repo, "u", map[string]string{"check": checkInAwk})
	shell(t, repo, "git add . && git commit --quiet -m monitors")
	gauged := monitor{Name: "m", finder: gaugeScript, AtMost: new(5.0)}
	held := heldBy(t, r)
	for _, m := range []monitor{gauged, gauged, {Name: "u", finder: checkScript}} {
		if found, err := held.firstCheck(t.Context(), config{}, m, "main"); err != nil || !found.ran {
			t.Errorf("%s's run answers %v, %q; want it ran", m.Name, err, found.summary)
		}
	}
}

// TestGaugeReadsNothing holds that a gauge whose command prints nothing read nothing in that landing. kiln says so,
// and writes no reading, so kiln status keeps showing the last reading kiln took, with its landing. A gauge whose
// command fails reads unknown, never the number it printed.
func TestGaugeReadsNothing(t *testing.T) {
	t.Parallel()
	r, repo := scratchRepo(t)
	t.Cleanup(func() { _ = removeTree(r.trees) })
	writeAll(t, repo, map[string]string{configFile: `{"gate": ["true"]}`})
	writeMonitor(t, repo, "n", map[string]string{"gauge": countTxt, "monitor.json": `{"atMost": 5}`})
	writeMonitor(t, repo, "broken", map[string]string{"gauge": "echo 0; exit 3", "monitor.json": `{"atLeast": 0}`})
	shell(t, repo, "git add . && git commit --quiet -m start")
	var out strings.Builder
	start := git.Rev(shell(t, repo, "git rev-parse HEAD"))
	b := &build{r: r, rec: record{Name: "x", Build: "b-x"}, out: &out, landed: start}
	b.set(nil, entry{Kind: builtKind, Spec: "x"})
	var landings []string
	for _, change := range []string{"echo low >a.txt && git add a.txt", "true"} {
		shell(t, repo, change+" && git commit --quiet --allow-empty -m landing")
		b.onto, b.landed = b.landed, git.Rev(shell(t, repo, "git rev-parse HEAD"))
		landings = append(landings, short(b.landed))
		if err := b.readGauges(t.Context()); err != nil {
			t.Fatal(err)
		}
	}

	var status strings.Builder
	err := r.gaugeStatus(t.Context(), &status)
	want := "gauge broken: unknown, line ≥ 0, at x's landing " + landings[1] + "\n" +
		"gauge n: 1, line ≤ 5, at x's landing " + landings[0] + "\n"
	said := strings.Contains(out.String(), "x: gauge n: nothing to read in this landing, as its command printed "+
		"nothing")
	if !claim.Holds(err == nil, said, status.String() == want) {
		t.Errorf("the landings said:\n%s\nkiln status shows %q, %v; want the second to read nothing, and %q",
			out.String(), status.String(), err, want)
	}
}

// TestAcceptReadsGauge holds that kiln accept reads each gauge over its landing, from main before it. kiln fire reads
// none while the build waits. A landing of amendments is two commits, the work then the spec's retirement. The gauge
// here counts the files both changed outside .kiln/, so it reads 2: ready and x.txt.
func TestAcceptReadsGauge(t *testing.T) {
	t.Parallel()
	init, err := inited()
	if err != nil {
		t.Fatal(err)
	}

	r, repo := scratchRepo(t)
	t.Cleanup(func() { _ = removeTree(r.trees) })
	spec := "# Spec 1: x\n\nStatus: Approved\n\n## Overview\n\n## Goals\n\n## Non-goals\n\n## Open Questions\n\n" +
		"## Acceptance tests\n\n### 1. X is ready\n\n- **Given**: nothing.\n- **When**: the gate runs.\n" +
		"- **Then**: ready is there.\n\n## Technical Plan\n\n## Alternatives Considered\n"
	amendment := "# Amendments to .kiln/specs/x.md\n\n## Acceptance test 1: X is ready\n\n### Old\n\n" +
		"- **Then**: ready is there.\n\n### New\n\n- **Then**: ready and x.txt are there.\n\n### Reason\n\n" +
		"x.txt is the work.\n"
	shell(t, repo, "tar -C '"+init+"' --exclude ./.git -cf - . | tar -xf - && "+
		`echo '{"gate": ["test -e ready"], "acceptanceTests": "acceptance/{spec}/"}' >.kiln/kiln.json`)
	writeAll(t, repo, map[string]string{Spec("x").file(): spec})
	writeMonitor(t, repo, "changed", map[string]string{"monitor.json": `{"atMost": 10}`,
		"gauge": `git diff --name-only "$KILN_BASE" HEAD -- . ':!.kiln' ':!PRODUCT.md' | wc -l`})
	shell(t, repo, "git add -A && git commit --quiet --no-verify -m start")
	dir := t.TempDir()
	writeAll(t, dir, map[string]string{"work/ready": "", "work/x.txt": "x's work\n",
		"work/.kiln/specs/x.amend.md": amendment})
	// The first run is the build session, which copies the work in. The second is the audit, which reads it.
	program := filepath.Join(dir, "claude")
	script := fmt.Sprintf("#!/bin/sh\ncat >/dev/null\nif [ ! -e %[1]s/built ]; then touch %[1]s/built\n"+
		"cp -R %[1]s/work/. .\n"+`echo '{"type":"result","is_error":false,"result":"Built it."}'`+"\nexit 0\nfi\n"+
		`echo '{"type":"result","is_error":false,"result":"read 1 directory, found 0, reported 0"}'`+"\n", dir)
	if err := os.WriteFile(program, []byte(script), 0o700); err != nil {
		t.Fatal(err)
	}

	r.claude = claude.New(claude.Config{Program: program, Env: os.Environ(), Sessions: filepath.Join(dir, "sessions")})
	if err := r.Queue(t.Context(), "x", io.Discard); err != nil {
		t.Fatal(err)
	}

	var fired, accepted, status strings.Builder
	fireErr := r.Fire(t.Context(), &fired)
	acceptErr := r.Accept(t.Context(), "x", &accepted)
	statusErr := r.Status(t.Context(), &status)
	work, main := shell(t, repo, "git log -1 --format=%s main~1"), git.Rev(shell(t, repo, "git rev-parse main"))
	if !claim.Holds(fireErr == nil, strings.Contains(fired.String(), "x: waits on kiln/x"),
		!strings.Contains(fired.String(), "gauge"), acceptErr == nil, work == "feat(x): land the approved spec",
		strings.Contains("\n"+accepted.String(), "\nx: accepted, and main is at "+short(main)+"\n"),
		strings.Contains(accepted.String(), "\nx: gauge changed: 2, line ≤ 10\n"),
		strings.Contains(status.String(), "\ngauge changed: 2, line ≤ 10, at x's landing "+short(main)+"\n")) {
		t.Errorf("kiln fire answered %v, and said:\n%s\nkiln accept answered %v, and said:\n%s\nmain~1 is %q. "+
			"kiln status answered %v, and said:\n%s\nwant x to wait, then land in two commits, and the gauge to "+
			"read 2 at main only once it lands", fireErr, &fired, acceptErr, &accepted, work, statusErr, &status)
	}
}

// countTxt is a gauge that counts the .txt files changed since $KILN_BASE. It prints nothing where none changed.
const countTxt = `files=$(git diff --name-only "$KILN_BASE" HEAD -- '*.txt')
[ -z "$files" ] && exit 0
echo "$files" | wc -l
`

// checkInAwk is a healthy check whose first line runs it with awk. sh cannot read it.
const checkInAwk = "#!/usr/bin/awk -f\nBEGIN { print \"{\\\"fix\\\": false, \\\"summary\\\": \\\"fine\\\"}\" }\n"

// heldBy takes commandsLock in r, as a gate's kiln does, until the test ends.
func heldBy(t *testing.T, r *Repo) commands {
	held, err := r.lockCommands(t.Context(), "", io.Discard)
	if err != nil {
		t.Fatal(err)
	}

	t.Cleanup(held.release)
	return held
}

// leavesReadOnly is a gauge that reads 1, and leaves a file in a read-only directory.
const leavesReadOnly = "mkdir -p ro/sub && touch ro/sub/f && chmod 555 ro/sub; echo 1"

// checkHealthy is a check that finds nothing to fix.
const checkHealthy = `echo '{"fix": false, "summary": "fine"}'`

// countGauge counts the .txt files changed since $KILN_BASE that hold the word low, and names each. It reads no
// number where no .txt file changed. It fails while the commit holds broken.txt.
const countGauge = `if [ -e broken.txt ]; then echo cannot parse broken.txt >&2; exit 2; fi
files=$(git diff --name-only --diff-filter=d "$KILN_BASE" HEAD -- '*.txt')
[ -z "$files" ] && exit 0
n=0
for f in $files; do if grep -q low "$f"; then echo "$f is low"; n=$((n+1)); fi; done
echo $n
`

// TestGatedGauge holds how a fix's gate reads its monitor's gauge: over the fix's change, against main's line. A
// crossed reading or a failed command fails the gate. A reading of no number never crossed.
func TestGatedGauge(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		fix, gauge   string
		passed       bool
		holds, lacks string
	}{
		"a fix that brings its file on the line": {fix: "echo fine >a.txt", passed: true},
		"a fix whose file still crosses": {fix: "echo still low >a.txt", holds: "m: 1, line ≤ 0, crossed\n\n" +
			"a.txt is low", lacks: "b.txt"},
		"a fix that deletes what crossed":      {fix: "git rm --quiet a.txt b.txt", passed: true},
		"a fix of no file the gauge reads":     {fix: "echo x >notes.md", passed: true},
		"a gauge whose command fails":          {fix: "echo x >broken.txt", holds: "cannot parse broken.txt"},
		"a gauge main's monitor no longer has": {fix: "echo still low >a.txt", gauge: "check", passed: true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b := gaugedFix(t, tc.fix, cmp.Or(tc.gauge, gaugeScript))
			v, err := gatedAtHead(t, b)
			if err != nil {
				t.Fatal(err)
			}

			if v.passed != tc.passed {
				t.Errorf("passed %v, want %v: %s", v.passed, tc.passed, v.report)
			}

			if !strings.Contains(v.report, tc.holds) {
				t.Errorf("the report holds no %q:\n%s", tc.holds, v.report)
			}

			if tc.lacks != "" && strings.Contains(v.report, tc.lacks) {
				t.Errorf("the report holds %q:\n%s", tc.lacks, v.report)
			}
		})
	}
}

// gatedAtHead runs b's gated check after a gate that passed on the commit at b's worktree.
func gatedAtHead(t *testing.T, b *build) (verdict, error) {
	t.Helper()
	head, err := b.r.git.Head(t.Context(), b.tree)
	if err != nil {
		t.Fatal(err)
	}

	return b.gatedCheck(t.Context(), heldBy(t, b.r), verdict{passed: true, head: head})
}

// TestGatedCheckLeavesNoFile holds that a fix's gated check runs outside the fix's worktree. A file the check leaves
// never lands with the session's next round.
func TestGatedCheckLeavesNoFile(t *testing.T) {
	b := gaugedFix(t, "echo fine >a.txt", checkScript)
	b.fix.monitor.finder = checkScript
	writeAll(t, string(b.tree), map[string]string{b.fix.monitor.path(checkScript): "touch leftover.txt\n" +
		`echo '{"fix": true, "summary": "still low"}'` + "\n"})
	shell(t, string(b.tree), "git commit --quiet -am check")
	v, err := gatedAtHead(t, b)
	if err != nil || v.passed {
		t.Fatalf("the gate answers %+v, %v; want it failed by the check", v, err)
	}

	head, _, err := b.sessionWork(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	if files := shell(t, string(b.tree), "git ls-tree -r --name-only "+string(head)); strings.Contains(files,
		"leftover.txt") {
		t.Errorf("the next round committed the file the check left:\n%s", files)
	}
}

// TestFixLandMergesMain holds that a fix whose landing gate fails on a moved main goes back with main merged in. Its
// session then sees what main gained, and the check's summary. Main stays where it was.
func TestFixLandMergesMain(t *testing.T) {
	b := gaugedFix(t, "echo fine >a.txt", checkScript)
	b.fix.monitor.finder = checkScript
	repo := b.r.top
	writeAll(t, repo, map[string]string{b.fix.monitor.path(checkScript): "if grep -qs waits new.txt; then " +
		`echo '{"fix": true, "summary": "new.txt waits"}'; else echo '{"fix": false, "summary": "fine"}'; fi` + "\n",
		"new.txt": "waits\n"})
	shell(t, repo, "git add -A && git commit --quiet -m moved")
	main := shell(t, repo, "git rev-parse main")
	head := git.Rev(shell(t, string(b.tree), "git rev-parse HEAD"))
	b.rec.Build, b.rec.Code.Session, b.rec.Accepted, b.rec.AcceptedAt = "b-m", "s", true, head
	rec := b.rec
	if err := b.r.store.update(func(k *book) error { k.Specs = []*record{&rec}; return nil }); err != nil {
		t.Fatal(err)
	}

	back, err := b.fixLand(t.Context(), head)
	if err != nil {
		t.Fatal(err)
	}

	seen := shell(t, string(b.tree), "git ls-files")
	tip := shell(t, repo, "git rev-parse main")
	if !claim.Holds(back.why == whyLanding, strings.Contains(back.report, "new.txt waits"),
		strings.Contains(seen, "new.txt"), tip == main) {
		t.Errorf("the landing sent back %+v, the fix's worktree holds\n%s\nand main is at %s; want the failed "+
			"landing gate with the check's summary, main's new.txt, and main at %s", back, seen, tip, main)
	}
}

// TestLandedFixSummary holds that a check's fix that landed is summed up by its landing's title. The check's finding no
// longer holds then.
func TestLandedFixSummary(t *testing.T) {
	b := gaugedFix(t, "echo fine >a.txt", checkScript)
	b.fix.monitor.finder = checkScript
	b.rec.Build, b.rec.Title = "b-m", "fix(m): mend a.txt"
	b.set(nil, entry{Kind: monitorKind, Monitor: "m", Found: foundFix, Summary: "a.txt is low"})
	b.fix.checked.summary = "a.txt is low"
	b.fix.end(outLanded, "", "")
	// A landed fix drops its branch, which git keeps while a worktree outside kiln's holds it.
	shell(t, b.r.top, "git worktree remove --force "+string(b.tree))
	if err := b.fixEnded(t.Context()); err != nil {
		t.Fatal(err)
	}

	s, _, err := b.r.lastStanding("m")
	if !claim.Holds(err == nil, s.result == outLanded, s.summary == b.rec.Title) {
		t.Errorf("m stands %q, %q, %v; want landed, %q", s.result, s.summary, err, b.rec.Title)
	}
}

// TestLandingHoldsReplies holds that the commit that lands a fix holds each reply of the fix's agent, in order. The
// last line of a reply that titles the commit stays out.
func TestLandingHoldsReplies(t *testing.T) {
	b := gaugedFix(t, "echo fine >a.txt", checkScript)
	replies := []string{"I moved two checks.\n{\"title\": \"fix(m): mend a.txt\"}", "I answered the audit.\n"}
	for _, text := range replies {
		run := &turn{seat: codeSeat, heard: func(ended claude.Ended) answer { return b.fix.heard(b, codeSeat, ended) }}
		run.ends(claude.Ended{Text: text})(&b.rec)
	}

	const want = "fix(m): mend a.txt\n\nkiln fixed it for the monitor m, from main at .\n\nI moved two checks.\n\n" +
		"I answered the audit.\n\nBuild: "
	if got := b.landing(); !strings.HasPrefix(got, want) {
		t.Errorf("the landing's commit says:\n%s\nwant it to start:\n%s", got, want)
	}
}

// TestWaitingFixKeepsReplies holds that a passing fix waits when its monitor sets "mustAccept": true. Its report is
// then each reply of its agent, in order.
func TestWaitingFixKeepsReplies(t *testing.T) {
	b := gaugedFix(t, "echo fine >a.txt", checkScript)
	b.fix.monitor.MustAccept = true
	b.rec.Replies = []string{"The screenshot is /tmp/after.png.", "I answered the audit."}
	if _, err := b.fix.passed(t.Context(), b, ""); err != nil {
		t.Fatal(err)
	}

	const want = "The screenshot is /tmp/after.png.\n\nI answered the audit."
	if b.fix.outcome != outWaits || b.fix.report != want {
		t.Errorf("the fix ended %q, with the report %q; want it to wait, with %q", b.fix.outcome, b.fix.report, want)
	}
}

// TestFixEndSums holds that a fix's end prints its time, cost, turns and failed calls, as a spec's build does.
func TestFixEndSums(t *testing.T) {
	b := gaugedFix(t, "echo fine >a.txt", checkScript)
	var out strings.Builder
	b.fix.monitor.finder, b.out, b.rec.Build = checkScript, &out, "b-m"
	b.set(nil, entry{Kind: builtKind, Spec: "m", Monitor: "m"})
	b.fix.end(outLanded, "", "")
	// A landed fix drops its branch, which git keeps while a worktree outside kiln's holds it.
	shell(t, b.r.top, "git worktree remove --force "+string(b.tree))
	if err := b.fixEnded(t.Context()); err != nil {
		t.Fatal(err)
	}

	want := "m: landed: fix(m): land the monitor's fix\n" + indent(b.r.summary(b.rec.Build)) + "\n"
	if out.String() != want || !strings.Contains(want, " · 0 turns · ") {
		t.Errorf("the fix's end said:\n%s\nwant:\n%s", out.String(), want)
	}
}

// TestGateLineAfterError holds that a fix's gate whose gated gauge couldn't run is written as failed. Its commands
// passed, so the gate ran none at main, and the line still says so.
func TestGateLineAfterError(t *testing.T) {
	t.Parallel()
	b := gaugedFix(t, "echo fine >a.txt", checkScript)
	// The fix's monitor reads its check, where countGauge prints a number, and no verdict.
	b.fix.monitor.finder = checkScript
	b.rec.Build = "b-m"
	b.set(nil, entry{Kind: builtKind, Spec: "m", Monitor: "m"})
	if _, err := b.gated(t.Context(), heldBy(t, b.r), gating{}, b.treeGuard()); !errors.As(err, new(*checkFailed)) {
		t.Fatalf("the gate answers %v, want its check couldn't run", err)
	}

	var out strings.Builder
	if err := b.r.Ledger(&out, LedgerOptions{Kind: "gate"}); err != nil {
		t.Fatal(err)
	}

	want := `"passed":false,"landing":false,"ran_main":false,"proof":false,"packages":null}` + "\n"
	if !strings.HasSuffix(out.String(), want) {
		t.Errorf("the gate's line is %s, want it failed, with no run at main", out.String())
	}
}

// gaugedFix is the fix of the monitor m, whose gauge counts a.txt and b.txt against its line on main. The fix
// commits what the shell script fix changes. Main's m holds countGauge as finder, its gauge or its check.
func gaugedFix(t *testing.T, fix, finder string) *build {
	t.Helper()
	r, repo := scratchRepo(t)
	t.Cleanup(func() { _ = removeTree(r.trees) })
	shell(t, repo, `mkdir .kiln && echo '{"gate": ["true"], "rounds": 1}' >.kiln/kiln.json && echo low >a.txt && `+
		"echo low >b.txt && echo fine >c.txt")
	settings := map[string]string{gaugeScript: `{"atMost": 0, "writesTests": true}`,
		checkScript: `{"writesTests": true}`}[finder]
	writeMonitor(t, repo, "m", map[string]string{finder: countGauge, "monitor.json": settings, "agent.md": "Fix it."})
	m := monitor{Name: "m", finder: gaugeScript, agent: true}
	tree := filepath.Join(t.TempDir(), "m")
	shell(t, repo, "git add . && git commit --quiet -m start && git worktree add --quiet -b kiln/m "+tree+" main")
	shell(t, tree, fix+" && git add -A && git commit --quiet -m fix")
	return &build{r: r, rec: record{Name: "m", Monitor: true}, tree: git.Worktree(tree), out: io.Discard,
		fix: &fixing{monitor: m}}
}

// gaugeReadings is each reading of a gauge the store holds, as the landing it read and its value.
func gaugeReadings(t *testing.T, r *Repo) []string {
	t.Helper()
	entries, err := r.store.entries()
	if err != nil {
		t.Fatal(err)
	}

	var read []string
	for _, e := range entries {
		if e.Kind == gaugeKind && e.Value != nil {
			read = append(read, fmt.Sprintf("%s %v", short(e.Landed), *e.Value))
		}
	}

	return read
}

// TestSumUpPlaces holds that a stopped build's summary names its stack only where its worktree is. A build in
// build-and-verify stopped before its first stack has none. Its summary still names kiln tend, whose session names each
// clone.
func TestSumUpPlaces(t *testing.T) {
	dir := t.TempDir()
	r := &Repo{store: store{dir: dir}}
	rec := record{Name: "x", State: stopped, Code: seat{Session: "b"}, Verify: seat{Session: "v"}, Why: "the gate still failed",
		Failing: []string{"`go vet ./...`"}}
	for name, tc := range map[string]struct {
		made  bool
		stack bool
	}{
		"a stack kiln made":       {made: true, stack: true},
		"no stack, so none named": {},
	} {
		t.Run(name, func(t *testing.T) {
			tree := filepath.Join(dir, name, "x")
			if tc.made {
				if err := os.MkdirAll(tree, 0o755); err != nil {
					t.Fatal(err)
				}
			}

			lines := strings.Join(r.sumUp(t.Context(), rec, git.Worktree(tree), ""), "\n")
			if strings.Contains(lines, "the work is on kiln/x") != tc.stack {
				t.Errorf("the summary names the stack %v, want %v:\n%s", !tc.stack, tc.stack, lines)
			}

			if !strings.Contains(lines, "next: run kiln tend x") || strings.Contains(lines, "claude --resume") {
				t.Errorf("the summary's next step names no kiln tend x, or resumes a session itself:\n%s", lines)
			}
		})
	}
}

// TestBlindTranscripts holds where build-and-verify's session may not read the other session's transcripts. The folder
// follows the environment the session gets, as Claude Code's own does.
func TestBlindTranscripts(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name string
		env  []string
		want string
	}{
		{"the config dir the developer set", []string{"HOME=/home/dev", "CLAUDE_CONFIG_DIR=/x"}, "/x/projects"},
		{"the home folder, with no config dir", []string{"HOME=/home/dev"}, "/home/dev/.claude/projects"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			r := &Repo{trees: "/trees", top: "/repo", common: "/repo/.git", env: tt.env}
			want := filepath.Join(tt.want, projectDir(string(r.clone("x", verifyRole))))
			denyRead, _, deny := r.blinds("x", r.clone("x", buildRole), r.clone("x", verifyRole))
			if !slices.Contains(denyRead, want) || !slices.Contains(deny, "Read(/"+want+"/**)") {
				t.Errorf("blinds deny %v and %v, want both to hold %s", denyRead, deny, want)
			}
		})
	}
}

// TestBlinds holds what each session of build-and-verify may read. The verify session reads no transcript that holds
// the build's work, the audit's included. The build session reads no stream or transcript of the verify session's,
// and git still works in its worktree. No Read rule covers a path git reads there, since Claude Code holds a command
// to each rule too.
func TestBlinds(t *testing.T) {
	t.Parallel()

	r, stream := streamed(t)
	transcripts := func(tree git.Worktree) string {
		return filepath.Join("/home/dev/.claude/projects", projectDir(string(tree)))
	}

	build, verify := r.tree("x"), r.clone("x", verifyRole)
	tests := []struct {
		name         string
		own, rival   git.Worktree
		path         string
		wantDenied   bool
		wantReadTool bool
	}{
		{"the verify session, the build's transcripts", verify, build, transcripts(build), true, true},
		{"the verify session, the audit's transcripts", verify, build, transcripts(r.auditTree("x")), true, true},
		{"the build session, the verify session's transcripts", build, verify, transcripts(verify), true, true},
		{"the build session, the verify session's stream", build, verify,
			stream, true, true},
		{"the build session, git's objects", build, verify, filepath.Join(r.common, "objects"), false, false},
		{"the build session, git's refs", build, verify, filepath.Join(r.common, "refs", "heads"), false, false},
		{"the build session, git's config", build, verify, filepath.Join(r.common, "config"), false, false},
		{"the build session, its worktree's git directory", build, verify,
			filepath.Join(r.common, "worktrees", "x", "HEAD"), false, false},
		{"the verify session, git's objects", verify, build, filepath.Join(r.common, "objects"), true, true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()

			denyRead, allowRead, deny := r.blinds("x", tt.own, tt.rival)
			sandboxed := covered(denyRead, tt.path) && !covered(allowRead, tt.path)
			var rules []string
			for _, rule := range deny {
				if p, ok := strings.CutPrefix(rule, "Read(/"); ok {
					rules = append(rules, strings.TrimSuffix(p, "/**)"))
				}
			}

			if sandboxed != tt.wantDenied || covered(rules, tt.path) != tt.wantReadTool {
				t.Errorf("%s: the sandbox denies it %v, and the Read tool %v, want %v and %v\ndenyRead %v\ndeny %v",
					tt.path, sandboxed, covered(rules, tt.path), tt.wantDenied, tt.wantReadTool, denyRead, deny)
			}
		})
	}
}

// streamed is a Repo as kiln opens one, and the stream of a session it ran. Its trees are in /trees. A stand-in
// claude runs the session, so the stream lies where kiln itself writes it.
func streamed(t *testing.T) (*Repo, string) {
	t.Helper()
	top, bin := t.TempDir(), t.TempDir()
	if err := os.WriteFile(filepath.Join(bin, claudeProgram), []byte("#!/bin/sh\necho '{}'\n"), 0o700); err != nil {
		t.Fatal(err)
	}

	env := []string{"HOME=/home/dev", "PATH=" + bin + ":/bin:/usr/bin"}
	r, err := newRepo(top, filepath.Join(top, ".git"), nil, env)
	if err != nil {
		t.Fatal(err)
	}

	r.trees = "/trees"
	if _, err := r.claude.Run(t.Context(), claude.Launch{Session: verifySession, Prompt: "x", Dir: top, Role: verifyRole,
		Silence: time.Minute}); err != nil {
		t.Fatal(err)
	}

	var stream string
	err = filepath.WalkDir(r.common, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}

		if filepath.Base(filepath.Dir(p)) == verifySession && strings.HasPrefix(d.Name(), "stream") {
			stream = p
		}

		return nil
	})
	if err != nil || stream == "" {
		t.Fatalf("kiln wrote no stream of session %s under %s: %v", verifySession, r.common, err)
	}

	return r, stream
}

// verifySession is the ID of the session streamed runs.
const verifySession = "3f2b7c1e-0d4a-4e8b-9c6f-5a1d2e3b4c5d"

// covered reports whether one of paths is path or a folder that holds it.
func covered(paths []string, path string) bool {
	return slices.ContainsFunc(paths, func(p string) bool {
		rel, err := filepath.Rel(p, path)
		return err == nil && rel != ".." && !strings.HasPrefix(rel, "../")
	})
}

// TestChangedSince holds which files changed since kiln accept: each whose own change differs from the commit the
// developer accepted. Main's changes never count, and a binary file counts by its content.
func TestChangedSince(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		main, work string
		want       []string
	}{
		"nothing since":                  {},
		"a merge of main's other change": {main: "echo c >c.txt", work: "git merge --quiet main"},
		"a merge that resolves a conflict": {main: "echo main >a.txt",
			work: "git merge --quiet main || { echo main fix >a.txt && git add a.txt && git commit --quiet --no-edit; }",
			want: []string{"a.txt"}},
		"a binary file's new content": {work: "printf 'p\\000\\002' >p.bin && git commit --quiet -am p",
			want: []string{"p.bin"}},
		"a file the work no longer changes": {work: "git checkout --quiet HEAD^ -- b.txt && git commit --quiet -m b",
			want: []string{"b.txt"}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			b, repo, _ := landingBuild(t)
			tree := string(b.tree)
			shell(t, repo, "echo one >a.txt && echo bee >b.txt && printf 'p\\000\\001' >p.bin && git add . && "+
				"git commit --quiet -m files")
			shell(t, tree, "git merge --quiet main && echo fix >a.txt && echo fix bee >b.txt && "+
				"printf 'p\\000\\003' >p.bin && git commit --quiet -am fix")
			accepted := git.Rev(shell(t, tree, "git rev-parse HEAD"))
			if tc.main != "" {
				shell(t, repo, tc.main+" && git add . && git commit --quiet -m main")
			}

			if tc.work != "" {
				shell(t, tree, tc.work)
			}

			got, err := b.r.changedSince(t.Context(), accepted, git.Rev(shell(t, tree, "git rev-parse HEAD")))
			if err != nil || !slices.Equal(got, tc.want) {
				t.Errorf("changed since kiln accept: %q, %v; want %q", got, err, tc.want)
			}
		})
	}
}
