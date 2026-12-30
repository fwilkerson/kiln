package main

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	files "github.com/fwilkerson/kiln"
	"github.com/fwilkerson/kiln/internal/await"
	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/claude/claudetest"
	"github.com/fwilkerson/kiln/internal/fixture"
	"github.com/fwilkerson/kiln/internal/kiln"
	"github.com/fwilkerson/kiln/internal/settings"
	"github.com/fwilkerson/kiln/internal/shell"
	"github.com/fwilkerson/kiln/plugin"
)

// TestDocsNameWhatIsReal checks that kiln takes each command and each setting that the docs name.
func TestDocsNameWhatIsReal(t *testing.T) {
	var all []snippet
	for _, file := range docs(t) {
		all = append(all, snippets(t, file)...)
	}

	seen, wrong := falsehoods(t, all)
	for _, w := range wrong {
		t.Error(w)
	}

	for _, kind := range []string{"command", "setting of kiln.json", "monitor", "skill", "agent"} {
		if seen[kind] == 0 {
			t.Errorf("the docs name no %s, so this test looks in the wrong place", kind)
		}
	}
}

// TestFalseDocsAreFound checks that each kind of name that is not real is reported with its place.
func TestFalseDocsAreFound(t *testing.T) {
	for _, s := range []snippet{
		{text: "kiln fire"},
		{text: "kiln build"},
		{text: "kiln add go/deps"},
		{lang: "sh", text: "kiln queue checkout   # builds it"},
		{text: `"allowedHosts": []`},
		{lang: "json", text: `{"gate": ["true"], "acceptanceTests": "acceptance/"}`},
		{text: "gauge: 5"},
		{lang: "markdown", text: "---\ncheck: ls\nlimit: 5\n---\nFix it."},
		{lang: "text", text: "! kiln fire"},
		{text: "/kiln:uat"},
		{text: "kiln:reviewer"},
	} {
		s.file, s.line = "docs/old.md", 7
		_, wrong := falsehoods(t, []snippet{s})
		if len(wrong) != 1 || !strings.Contains(wrong[0], "docs/old.md:7") {
			t.Errorf("%q gives %q, want one report that names docs/old.md:7", s.text, wrong)
		}
	}
}

// TestReadmeLandsAFix runs the README's commands up to its first fix in a new project, and checks that it is on main.
// Stand-ins play Rex and Claude Code.
func TestReadmeLandsAFix(t *testing.T) {
	t.Parallel()
	top, env := project(t, fakeClaude)
	// Many projects have git ignore Claude Code's folder.
	put(t, filepath.Join(top, ".gitignore"), ".claude/\n", 0o644)
	sh(t, top, env, "git add --all; git commit --quiet -m 'chore: ignore .claude'")

	var ran int

	for _, s := range snippets(t, "README.md") {
		if !s.under(t, "## Set up your project") && !s.under(t, "## Your first fix") {
			continue
		}

		// Claude Code runs what follows a ! in a shell.
		typed, bang := strings.CutPrefix(s.text, "! ")
		if s.lang == "sh" || s.lang == "text" && bang {
			ran++

			said := sh(t, top, env, typed)
			if strings.TrimSpace(typed) != "kiln init" {
				continue
			}

			// kiln init names no gate, so the developer has to hear that it is theirs to name.
			if !strings.Contains(said, "name your gate in .kiln/kiln.json") {
				t.Errorf("kiln init says %q, want it to ask for the gate", said)
			}

			put(t, filepath.Join(top, ".kiln/kiln.json"),
				`{"gate": ["go vet ./..."], "review": ["/code-review medium"]}`, 0o644)
		}
	}

	if ran < 4 {
		t.Fatalf("the README holds %d blocks of commands up to its first fix, want at least 4", ran)
	}

	waitFor(t, env, "the fix on main", func() bool {
		return strings.Contains(sh(t, top, env, "git show main:page.go"), "const Fixed") &&
			sh(t, top, env, "git ls-tree --name-only main bugs/") == ""
	})

	if _, err := os.Stat(filepath.Join(top, "bugs", "last-page.md")); err == nil {
		t.Error("the report is still in the checkout of main")
	}
}

// TestReadmeMonitorStartsASession commits the README's own monitor to a project. It checks that kiln run starts a
// session once there is a TODO comment. That session has to hear of the comment, and of how its work lands.
func TestReadmeMonitorStartsASession(t *testing.T) {
	t.Parallel()
	top, env := project(t, promptClaude)
	sh(t, top, env, "kiln init")

	var monitor string

	for _, s := range snippets(t, "README.md") {
		if s.lang == "markdown" {
			monitor = s.text
		}
	}

	put(t, filepath.Join(top, ".kiln/monitors/todos.md"), monitor, 0o644)
	sh(t, top, env, "git add --all; git commit --quiet -m 'chore: watch the comments'")

	if got := sh(t, top, env, "kiln run todos"); !strings.Contains(got, book.Healthy) {
		t.Fatalf("with no such comment, kiln run says %q, want it %s", got, book.Healthy)
	}

	r, err := kiln.Open(t.Context(), top)
	if err != nil {
		t.Fatal(err)
	}

	all, err := r.Monitors(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	i := slices.IndexFunc(all, func(m settings.Monitor) bool { return m.Name == "todos" })
	if i < 0 || all[i].Every != 24*time.Hour {
		t.Errorf("the monitors are %+v, want todos among them, once a day", all)
	}

	const comment = "// TODO: sort the items by name"
	put(t, filepath.Join(top, "sort.go"), "package shop\n\n"+comment+"\n", 0o644)
	sh(t, top, env, "git add --all; git commit --quiet -m 'docs: plan the sorting'; kiln run todos")

	var told string

	waitFor(t, env, "a session", func() bool {
		text, err := os.ReadFile(filepath.Join(out(env), "prompt"))
		told = string(text)

		return err == nil
	})

	for _, want := range []string{comment, "commit your work", "never push", "kiln done"} {
		if !strings.Contains(told, want) {
			t.Errorf("the session is told %q, want %q in it", told, want)
		}
	}

	if strings.Contains(told, "rex session rename") {
		t.Error("the session is told to rename the Rex session, which may be the developer's own")
	}
}

// fakeRex plays Rex. A tab is a process in the background, and every tab is closed to whoever asks.
const fakeRex = `#!/bin/sh
case "$1" in
do)
	while read -r what _; do printf '%s 0\n\n' "$what"; done
	exit ;;
new) ;;
*) exit 3 ;;
esac
export REX_BLOCK=tab
while [ "$1" != -- ]; do
	case "$1" in
	-c) cd "$2" || exit 1 ;;
	--env) export "$2" ;;
	esac
	shift
done
shift
"$@" >"$OUT/tab.log" 2>&1 </dev/null &
echo '{"block_ids": ["tab"]}'
`

// fakeClaude plays Claude Code: it files the bug it is told of, or fixes the one that kiln starts it on.
var fakeClaude = `#!/bin/sh
set -e
case "$1" in
/kiln:bug*)
	test -f .claude/skills/kiln/skills/bug/SKILL.md
	mkdir bugs
	echo "# ${1#/kiln:bug }" >bugs/last-page.md
	git add bugs
	git commit --quiet -m "docs(bugs): report the lost last page"
	exit ;;
esac
case "$KILN_PROMPT" in *bugs/last-page.md*) ;; *) exit 1 ;; esac
hook() { echo "$1" | "$KILN" hook; }
hook '` + claudetest.Starts(claudetest.New).In("one").String() + `'
echo '// Fixed is what the session wrote.
const Fixed = true' >>page.go
rm bugs/last-page.md
git commit --quiet --all -m "fix: keep the last page"
hook '` + claudetest.Uses("code-review").In("one").String() + `'
hook '` + claudetest.Stops("The last page is there.").In("one").String() + `'
`

// promptClaude plays a session that only notes what it was told. Rex's own hook tells it to rename the Rex session,
// where it finds a REX_BLOCK.
const promptClaude = `#!/bin/sh
printf %s "$KILN_PROMPT${REX_BLOCK:+ rex session rename}" >"$OUT/prompt.new"
mv "$OUT/prompt.new" "$OUT/prompt"
`

var (
	inline      = regexp.MustCompile("`([^`]+)`")
	setting     = regexp.MustCompile(`^"[A-Za-z]+": .`)
	frontMatter = regexp.MustCompile(`^[a-z]+: .`)
)

// kilnProgram is kiln, built once for all tests, since go takes a second or more of each processor to link it.
var kilnProgram = sync.OnceValues(func() ([]byte, error) {
	dir, err := os.MkdirTemp("", "kiln-program-")
	if err != nil {
		return nil, err
	}

	defer os.RemoveAll(dir)

	build := exec.Command("go", "build", "-o", filepath.Join(dir, "kiln"), ".")
	build.Env = cleanEnv()

	if text, err := build.CombinedOutput(); err != nil {
		return nil, fmt.Errorf("go build: %w\n%s", err, text)
	}

	return os.ReadFile(filepath.Join(dir, "kiln"))
})

// snippet is code in a Markdown file.
type snippet struct {
	file string
	line int
	// lang is the language of a block, and "" for code within a sentence.
	lang, text string
}

func (s snippet) String() string { return fmt.Sprintf("%s:%d: %s", s.file, s.line, s.text) }

// under is whether the snippet stands in the section of its file with that heading.
func (s snippet) under(t *testing.T, heading string) bool {
	t.Helper()

	text, err := files.All.ReadFile(s.file)
	if err != nil {
		t.Fatal(err)
	}

	var section string

	for i, l := range strings.Split(string(text), "\n") {
		if strings.HasPrefix(l, "## ") && i < s.line {
			section = l
		}
	}

	return section == heading
}

// cleanEnv is this process's environment without what a git hook or a session of kiln adds to it.
func cleanEnv() []string {
	return slices.DeleteFunc(os.Environ(), func(v string) bool {
		return strings.HasPrefix(v, "GIT_") || strings.HasPrefix(v, "KILN") || strings.HasPrefix(v, "REX_")
	})
}

func config(text string) error {
	read := json.NewDecoder(strings.NewReader(text))
	read.DisallowUnknownFields()

	return read.Decode(new(settings.Config))
}

// docs lists the Markdown files that tell a developer or a session how to use kiln.
func docs(t *testing.T) []string {
	t.Helper()

	found := []string{"README.md", "CLAUDE.md"}

	for _, dir := range []string{"docs", "plugin"} {
		err := fs.WalkDir(files.All, dir, func(file string, _ fs.DirEntry, err error) error {
			if filepath.Ext(file) == ".md" {
				found = append(found, file)
			}

			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}

	return found
}

// emptyShop is a folder with nothing in it, by the name of the project in the docs.
func emptyShop(t *testing.T) string {
	t.Helper()

	top := filepath.Join(t.TempDir(), "shop")
	if err := os.Mkdir(top, 0o755); err != nil {
		t.Fatal(err)
	}

	return top
}

// falsehoods asks kiln of each snippet whether it is real. seen counts what it asked, by kind.
func falsehoods(t *testing.T, all []snippet) (seen map[string]int, wrong []string) {
	t.Helper()

	seen = map[string]int{}
	check := func(s snippet, kind string, err error) {
		seen[kind]++
		if err != nil {
			wrong = append(wrong, fmt.Sprintf("%v\n\tis no %s: %v", s, kind, err))
		}
	}

	for _, s := range all {
		_, skill := strings.CutPrefix(s.text, "/kiln:")
		_, agent := strings.CutPrefix(s.text, "kiln:")
		switch {
		case s.lang == "sh", s.lang == "text" && strings.HasPrefix(s.text, "! "):
			for l := range strings.Lines(s.text) {
				l, _, _ = strings.Cut(strings.TrimPrefix(l, "! "), " #")
				for part := range strings.SplitSeq(l, "&&") {
					if words := strings.Fields(part); len(words) > 0 && words[0] == "kiln" {
						check(s, "command", real(words[1:]))
					}
				}
			}
		case s.lang == "json":
			check(s, "setting of kiln.json", config(s.text))
		case s.lang == "markdown":
			check(s, "monitor", monitor(t, s.text))
		case s.lang != "":
		case s.text == "kiln" || strings.HasPrefix(s.text, "kiln "):
			check(s, "command", real(strings.Fields(s.text)[1:]))
		case setting.MatchString(s.text):
			check(s, "setting of kiln.json", config("{"+s.text+"}"))
		case frontMatter.MatchString(s.text):
			// The key sessions stands only beside each.
			check(s, "monitor", monitor(t, "---\neach: line\n"+s.text+"\n---\nFix it.\n"))
		case skill:
			name := strings.Fields(s.text)[0][len("/kiln:"):]
			_, err := fs.Stat(plugin.Files, "skills/"+name+"/SKILL.md")
			check(s, "skill", err)
		case agent:
			// A workflow of the plugin is named as an agent is.
			name := s.text[len("kiln:"):]
			_, err := fs.Stat(plugin.Files, "agents/"+name+".md")
			if _, flow := fs.Stat(plugin.Files, "workflows/"+name+".js"); flow == nil {
				err = nil
			}

			check(s, "agent", err)
		}
	}

	return seen, wrong
}

// initialize makes an empty repository.
func initialize(t *testing.T, top string) {
	t.Helper()
	sh(t, top, cleanEnv(), "git init --quiet -b main; git config user.name Test; "+
		"git config user.email test@example.com; git config commit.gpgsign false; git config maintenance.auto false")
}

// monitor has kiln read a monitor from a repository's main.
func monitor(t *testing.T, text string) error {
	t.Helper()
	top := repository(t)
	put(t, filepath.Join(top, ".kiln/monitors/one.md"), text, 0o644)
	sh(t, top, cleanEnv(), "git add --all; git commit --quiet -m 'chore: add a monitor'")

	r, err := kiln.Open(t.Context(), top)
	if err != nil {
		t.Fatal(err)
	}

	_, err = r.Monitors(t.Context())

	return err
}

func out(env []string) string { return strings.TrimPrefix(env[len(env)-1], "OUT=") }

// project makes a Go project, and the environment of a developer who has kiln, and stand-ins for Rex and Claude Code.
// All that runs in that environment ends with the test.
func project(t *testing.T, claude string) (top string, env []string) {
	t.Helper()
	top = emptyShop(t)

	fixture.Copy(t, top, "project", func(t *testing.T, top string) {
		t.Helper()
		initialize(t, top)
		put(t, filepath.Join(top, "go.mod"), "module example.com/shop\n\ngo 1.27\n", 0o644)
		put(t, filepath.Join(top, "page.go"), "// Package shop lists items.\npackage shop\n\n", 0o644)
		sh(t, top, cleanEnv(), "git add --all; git commit --quiet -m 'feat: list items'")
	})

	bin := t.TempDir()
	put(t, filepath.Join(bin, "rex"), fakeRex, 0o755)
	put(t, filepath.Join(bin, "claude"), claude, 0o755)

	built, err := kilnProgram()
	if err != nil {
		t.Fatal(err)
	}

	put(t, filepath.Join(bin, "kiln"), string(built), 0o755)

	mark := shell.NewMark()
	// This runs before the folders are deleted, since they were made first.
	t.Cleanup(func() {
		if err := mark.EndAll(); err != nil {
			t.Error(err)
		}
	})

	return top, append(cleanEnv(), string(mark), "PATH="+bin+":"+os.Getenv("PATH"), "OUT="+t.TempDir())
}

func put(t *testing.T, file, text string, mode os.FileMode) {
	t.Helper()

	// Linux runs no file that is open for writing, as it would be in a program that a test beside this one starts now.
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()

	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(file, []byte(text), mode); err != nil {
		t.Fatal(err)
	}
}

func real(args []string) error {
	if asksForHelp(args) {
		return nil
	}

	_, rest, err := parse(args)
	if err == nil && first(args) == "add" && len(rest) > 0 && !slices.Contains(kiln.Shipped(), rest[0]) {
		return fmt.Errorf("kiln ships %q", kiln.Shipped())
	}

	return err
}

func repository(t *testing.T) (top string) {
	t.Helper()
	top = emptyShop(t)
	fixture.Copy(t, top, "repository", initialize)

	return top
}

func sh(t *testing.T, dir string, env []string, commands string) string {
	t.Helper()

	ctx, cancel := await.Context(t)
	defer cancel()

	cmd := exec.CommandContext(ctx, "sh", "-ec", commands)
	cmd.Dir, cmd.Env = dir, env
	cmd.WaitDelay = 10 * time.Second // what the commands left running may hold their output

	text, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("%s: %v\n%s", commands, err, text)
	}

	return string(text)
}

// snippets returns the code in a Markdown file: each block, and each piece within a sentence.
func snippets(t *testing.T, file string) []snippet {
	t.Helper()

	text, err := files.All.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}

	var (
		all   []snippet
		block *snippet
	)

	for i, l := range strings.Split(string(text), "\n") {
		lang, fence := strings.CutPrefix(strings.TrimSpace(l), "```")
		switch {
		case fence && block == nil:
			block = &snippet{file: file, line: i + 1, lang: strings.TrimSpace(lang)}
			if block.lang == "" {
				block.lang = "text"
			}
		case fence:
			all, block = append(all, *block), nil
		case block != nil:
			block.text += l + "\n"
		default:
			for _, code := range inline.FindAllStringSubmatch(l, -1) {
				all = append(all, snippet{file: file, line: i + 1, text: code[1]})
			}
		}
	}

	return all
}

func waitFor(t *testing.T, env []string, what string, there func() bool) {
	t.Helper()

	defer func() {
		if t.Failed() {
			tab, _ := os.ReadFile(filepath.Join(out(env), "tab.log"))
			t.Logf("The session's tab shows:\n%s", tab)
		}
	}()

	await.Until(t, what, there)
}
