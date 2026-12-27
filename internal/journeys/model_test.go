package main

import (
	"bytes"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fwilkerson/kiln/internal/kiln"
)

// fakeRex stands in for rex. A tab only notes what its session is told, and every tab is closed to whoever asks.
const fakeRex = `#!/bin/sh
case "$1" in
do)
	while read -r what _; do printf '%s 0\n\n' "$what"; done
	exit ;;
new | run) ;;
*) exit 3 ;;
esac
while [ "$1" != -- ]; do
	if [ "$1" = --env ]; then export "$2"; fi
	shift
done
printf %s "$KILN_PROMPT" >"$KILN_REPO/.git/told"
echo '{"block_ids": ["block:tab"]}'
`

// player takes the turns of a script in place of Claude Code, as the session of a job.
type player struct {
	*testing.T

	repo *kiln.Repo
	job  string
}

// TestScriptsDoWhatKilnTellsThem plays the script of each session without Rex and Claude Code. The gate runs no
// journey, and a script that kiln has moved on from would fail one though kiln works.
func TestScriptsDoWhatKilnTellsThem(t *testing.T) {
	t.Parallel()
	for _, j := range journeys {
		for _, s := range j.scripts {
			t.Run(j.name, func(t *testing.T) {
				t.Parallel()
				newPlayer(t, s[0].hears).play(s)
			})
		}
	}
}

// hook gives kiln an event of the session, and returns the answer.
func (p player) hook(event map[string]any) string {
	p.Helper()
	event["session_id"] = "one"
	text, err := json.Marshal(event)
	if err != nil {
		p.Fatal(err)
	}

	var answer bytes.Buffer
	if err := p.repo.Hook(p.Context(), p.job, bytes.NewReader(text), &answer); err != nil {
		p.Fatal(err)
	}

	return answer.String()
}

// play goes on until the session reports, and checks that its work landed. One that stays at its last turn never does.
func (p player) play(s script) {
	p.Helper()
	var said []message
	hears := func(words string) {
		text, _ := json.Marshal(words) // a string always does
		said = append(said, message{Role: "user", Content: text})
	}

	p.hook(map[string]any{"hook_event_name": "SessionStart"})
	hears(p.told())
	last := s[len(s)-1].turns
	for range 20 {
		does, ok := s.at(said)
		if !ok {
			p.Fatalf("the script has no turn for a session that is told %q", p.told())
		}

		said = append(said, message{Role: "assistant"})
		switch {
		case does.stays && does.says == last[len(last)-1].says:
			return
		case does.stays:
			_ = p.repo.Focus(p.Context(), p.job) // it opens the tab again, and then finds no Rex to show it
			hears(p.told())
		case does.tool != "":
			p.use(does)
			hears("done")
		default:
			answer := p.hook(map[string]any{"hook_event_name": "Stop", "last_assistant_message": does.says})
			if j, err := p.repo.Job(p.job); err != nil || j.State != kiln.Landed {
				p.Errorf("the job is %s (%v), want it %s. The session is told %s", j.State, err, kiln.Landed, answer)
			}

			return
		}
	}

	p.Error("the session took 20 turns, and did not report")
}

func (p player) sh(dir, command string) {
	p.Helper()
	cmd := exec.CommandContext(p.Context(), "sh", "-ec", command)
	cmd.Dir = dir
	if out, err := cmd.CombinedOutput(); err != nil {
		p.Fatalf("%s: %v\n%s", command, err, out)
	}
}

// told is what the session was told as its tab opened last.
func (p player) told() string {
	p.Helper()
	text, err := os.ReadFile(filepath.Join(p.repo.Top, ".git/told"))
	if err != nil {
		p.Fatal(err)
	}

	return string(text)
}

// use has the session use a tool.
func (p player) use(does turn) {
	p.Helper()
	tree := p.repo.Tree(p.job)
	switch does.tool {
	case "Bash":
		p.sh(tree, does.input["command"])
	case "Write":
		put(p.T, filepath.Join(tree, does.input["file_path"]), does.input["content"])
	case "Skill":
		p.hook(map[string]any{"hook_event_name": "PostToolUse", "tool_name": does.tool, "tool_input": does.input})
	default:
		p.Fatalf("this test cannot use the tool %s", does.tool)
	}
}

// newPlayer starts the job of a session in a new project. source ends the name of the spec or the report it works on.
func newPlayer(t *testing.T, source string) player {
	t.Helper()
	top, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	p := player{T: t}
	p.sh(top, "git init --quiet -b main; git config user.name Test; git config user.email test@example.com; "+
		"git config commit.gpgsign false; git config core.hooksPath /dev/null; "+
		"git commit --quiet --allow-empty -m 'chore: start'")
	put(t, filepath.Join(top, "Makefile"), "test:\n\t@true\n")
	if p.repo, err = kiln.Open(t.Context(), top); err != nil {
		t.Fatal(err)
	}

	if _, err := p.repo.Init(); err != nil {
		t.Fatal(err)
	}

	put(t, filepath.Join(top, ".kiln/kiln.json"), shopConfig)
	name := strings.TrimSuffix(filepath.Base(source), ".md")
	spec := strings.HasPrefix(source, "specs/")
	if spec {
		source = ".kiln/" + source
	}

	put(t, filepath.Join(top, source), "# What to do\n")
	p.sh(top, "git add --force --all; git commit --quiet -m 'chore: set up kiln'")
	if spec {
		p.job = name
		_, err = p.repo.Build(t.Context(), name)
	} else {
		p.job = "bugs-" + name
		_, err = p.repo.Run(t.Context(), "bugs")
	}

	if err != nil {
		t.Fatal(err)
	}

	return p
}

func put(t *testing.T, file, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

// withRex runs the tests while fakeRex stands in for rex.
func withRex(m *testing.M) (code int) {
	dir, err := os.MkdirTemp("", "kiln-scripts-")
	if err != nil {
		panic(err)
	}

	defer os.RemoveAll(dir)
	// The tests may run in a commit hook, or in the tab of a job.
	for _, v := range os.Environ() {
		if strings.HasPrefix(v, "GIT_") || strings.HasPrefix(v, "KILN") || strings.HasPrefix(v, "REX_") {
			name, _, _ := strings.Cut(v, "=")
			os.Unsetenv(name)
		}
	}

	os.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	for name, text := range map[string]string{"rex": fakeRex, "claude": "#!/bin/sh\nexit 1\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o755); err != nil {
			panic(err)
		}
	}

	return m.Run()
}
