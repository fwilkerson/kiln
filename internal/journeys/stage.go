package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

const (
	// patience is how long a journey waits for one thing. All start at once, on a Mac that may be busy.
	patience = time.Minute
	// key is what Claude Code gives the model's server. It asks before it uses a key, unless its settings hold the end.
	key = "sk-ant-the-journeys-have-no-key"
	// home is the label of the Rex session where the board is.
	home = "home"
	// shopConfig is the kiln.json of the shop.
	shopConfig = `{"gate": ["make test"], "review": ["/code-review medium"]}`
)

// stage is a repository with kiln in it. Its Rex server and its Claude Code have settings of their own, and a script is
// its model. Once something failed, err holds that, and all that follows does nothing.
type stage struct {
	ctx  context.Context
	err  error
	kiln string // the program
	repo string
	env  []string
	// board is the tab of the board, or of a shell where no board is open yet.
	board string
	// dir holds all of the stage, and rex gets the end of Rex's server.
	dir string
	rex chan error
}

// command runs a program in the checkout of main, and returns what it prints. It ends one that hangs after a minute.
// Unlike [stage.run], it returns a failure and does not keep it in s.err.
func (s *stage) command(program string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(s.ctx, patience)
	defer cancel()

	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Dir, cmd.Env = s.repo, append(slices.Clone(s.env), "REX_BLOCK="+s.board)
	cmd.WaitDelay = time.Second

	out, err := cmd.CombinedOutput()
	switch {
	case s.ctx.Err() == nil && ctx.Err() != nil:
		err = errors.New("it did not end within a minute")
	case errors.Is(err, exec.ErrWaitDelay):
		err = nil // it did well, and left a program running
	}

	return string(out), err
}

// commit commits all that the checkout of main holds. git may ignore what kiln init wrote.
func (s *stage) commit(message string) {
	s.run("git", "add", "--force", "--all")
	s.run("git", "commit", "--quiet", "--message", message)
}

// holds is whether main holds a file.
func (s *stage) holds(file string) bool { return s.succeeds("git", "cat-file", "-e", "main:"+file) }

// open opens a tab in a Rex session of its own, which gets the label. From then on, it stands for the board.
func (s *stage) open(label string, words ...string) {
	out := s.run("rex", append([]string{"new", label, "--json", "-c", s.repo}, words...)...)
	s.board = regexp.MustCompile("block:[0-9a-f-]+").FindString(out)
}

// openBoard opens the board, and waits until it shows the repository.
func (s *stage) openBoard() {
	s.open(home, "--", s.kiln)
	s.wait("the board to show the shop", func(board string) bool { return strings.Contains(board, "MONITORS") })
}

// otherTabs is what the tabs beside the board show. A session that Claude Code holds up says why only there.
func (s *stage) otherTabs() string {
	var all strings.Builder

	tabs, err := s.command("rex", "block", "ls", "--all", "--quiet", "--short=false")
	if err != nil {
		return "No other tab can be shown: " + tabs
	}

	for tab := range strings.FieldsSeq(tabs) {
		if tab != s.board {
			fmt.Fprintf(&all, "Another tab showed:\n%s\n", s.screen(tab))
		}
	}

	return all.String()
}

// pick selects a row of the board.
func (s *stage) pick(name string) {
	last, right := "", 0

	s.wait("the board to select "+name, func(board string) bool {
		var row string

		for line := range strings.Lines(board) {
			if strings.HasPrefix(line, "▌") {
				row = line
			}
		}

		switch words := strings.Fields(row); {
		case len(words) > 2 && words[2] == name:
			right++ // a key that is still on its way would move on from it
		case row == last:
			s.press("home")

			right, last = 0, ""
		default:
			s.press("down")

			right, last = 0, row
		}

		return right > 1
	})
}

// press presses a key on the board.
func (s *stage) press(key string) { s.run("rex", "send-key", "-b", s.board, key) }

// restartRex ends Rex's server and starts it again, as a new version of Rex or a restart of the Mac does.
func (s *stage) restartRex() {
	s.run("rex", "server", "stop")

	if s.err == nil {
		s.err = <-s.rex
	}

	if s.err == nil {
		s.startRex()
	}
}

// run runs a program in the checkout of main, as a person would in the board's session, and returns what it prints.
func (s *stage) run(program string, args ...string) string {
	if s.err != nil {
		return ""
	}

	out, err := s.command(program, args...)
	if err != nil {
		s.err = fmt.Errorf("%s %s: %w\n%s", filepath.Base(program), args[0], err, out)
	}

	return out
}

// screen is what a tab shows, or "" for one that is closed.
func (s *stage) screen(tab string) string {
	out, err := s.command("rex", "capture", "--trim", "-s", tab, "-b", tab)
	if err != nil {
		return ""
	}

	return out
}

// startRex starts Rex's server, and returns once it answers. The developer's own server is another, and so is its
// config.
func (s *stage) startRex() {
	var said bytes.Buffer

	server := exec.CommandContext(s.ctx, "rex", "server", "run", "--listen", "unix://"+filepath.Join(s.dir, "rex"),
		"--state-dir", filepath.Join(s.dir, "state"), "--config", filepath.Join(s.dir, "rex.lua"),
		"--log-level", "error")
	server.Dir, server.Env, server.Stdout, server.Stderr = s.dir, s.env, &said, &said
	if s.err = server.Start(); s.err != nil {
		return
	}

	ended := make(chan error, 1)
	s.rex = ended

	go func() { ended <- server.Wait() }()

	s.wait("Rex's server to answer", func(string) bool {
		select {
		case err := <-ended:
			s.err = fmt.Errorf("Rex's server ended: %w\n%s", err, said.String())
		default:
		}

		return s.succeeds("rex", "ls", "--autostart=false")
	})
}

// succeeds runs a program, and tells whether it exits without an error.
func (s *stage) succeeds(program string, args ...string) bool {
	_, err := s.command(program, args...)
	return err == nil
}

// wait waits until ok holds of what the board shows.
func (s *stage) wait(what string, ok func(board string) bool) {
	for end := time.Now().Add(patience); s.err == nil; time.Sleep(100 * time.Millisecond) {
		board := ""
		if s.board != "" {
			board = s.screen(s.board)
		}

		switch {
		case ok(board):
			return
		case s.err != nil:
		case s.ctx.Err() != nil:
			s.err = s.ctx.Err()
		case time.Now().After(end):
			s.err = fmt.Errorf("it waited a minute for %s\nThe board showed:\n%s%s", what, board, s.otherTabs())
		}
	}
}

func (s *stage) write(file, text string) {
	if s.err != nil {
		return
	}

	if s.err = os.MkdirAll(filepath.Dir(file), 0o755); s.err == nil {
		s.err = os.WriteFile(file, []byte(text), 0o644)
	}
}

// newStage sets up a stage in dir. What it starts there goes with dir, as [startCleaner] has it.
func newStage(ctx context.Context, dir, program string, scripts ...script) *stage {
	s := &stage{ctx: ctx, kiln: program, repo: filepath.Join(dir, "shop"), dir: dir}
	settings := filepath.Join(dir, "claude")

	temporary := filepath.Join(dir, "tmp")
	if err := os.MkdirAll(temporary, 0o755); err != nil {
		s.err = err
		return s
	}

	listens, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		s.err = err
		return s
	}

	go func() { _ = http.Serve(listens, model{scripts}) }()

	url, socket := "http://"+listens.Addr().String(), "unix://"+filepath.Join(dir, "rex")

	for _, name := range []string{"HOME", "LANG", "LOGNAME", "PATH", "SHELL", "USER"} {
		s.env = append(s.env, name+"="+os.Getenv(name))
	}

	// What would leave this Mac goes to the model's server, as to a proxy, and git may use no other way. Claude Code
	// would else fetch its marketplace.
	s.env = append(s.env, "TERM=xterm-256color", "REX_SERVER="+socket, "CLAUDE_CONFIG_DIR="+settings,
		"ANTHROPIC_BASE_URL="+url, "ANTHROPIC_API_KEY="+key, "DISABLE_AUTOUPDATER=1",
		"HTTPS_PROXY="+url, "HTTP_PROXY="+url, "NO_PROXY=127.0.0.1", "GIT_SSH_COMMAND=false",
		"CLAUDE_CODE_DISABLE_OFFICIAL_MARKETPLACE_AUTOINSTALL=1", "TMPDIR="+temporary, "CLAUDE_CODE_TMPDIR="+temporary)
	// What Claude Code asks on its first start, and whether it trusts the folder.
	answers, _ := json.Marshal(map[string]any{
		"hasCompletedOnboarding": true,
		"customApiKeyResponses":  map[string]any{"approved": []string{key[len(key)-20:]}},
		"projects":               map[string]any{s.repo: map[string]any{"hasTrustDialogAccepted": true}},
	})
	s.write(filepath.Join(settings, ".claude.json"), string(answers))
	// Auto mode asks a model of Anthropic's about any other command that changes something. The hook is the one that
	// rex skill setup installs, by which Rex learns how to resume a session.
	s.write(filepath.Join(settings, "settings.json"),
		`{"permissions": {"allow": ["Bash(git add *)", "Bash(git commit *)", "Bash(git rm *)", "Skill(code-review)"]},
		"hooks": {"SessionStart": [{"hooks": [
			{"type": "command", "command": "rex __internal session-start --agent claude"}]}]}}`)
	s.write(filepath.Join(dir, "rex.lua"), "")
	s.write(filepath.Join(s.repo, "Makefile"), "test:\n\t@true\n")

	if s.err != nil {
		return s
	}

	s.startRex()
	s.run("git", "init", "--quiet", "--initial-branch=main")
	// kiln drops what a variable tells git, so only the repository can keep out the developer's name, key and hooks.
	for _, set := range [][2]string{{"user.name", "Journeys"}, {"user.email", "journeys@example.com"},
		{"commit.gpgsign", "false"}, {"core.hooksPath", "/dev/null"}} {
		s.run("git", "config", set[0], set[1])
	}

	s.commit("chore: start the shop")
	s.run(program, "init")
	s.write(filepath.Join(s.repo, ".kiln/kiln.json"), shopConfig)
	s.commit("chore: set up kiln")

	return s
}

// under is what the board lists in one of its parts, such as AT WORK.
func under(board, part string) string {
	_, rest, _ := strings.Cut(board, "\n "+part+"\n")
	rows, _, _ := strings.Cut(rest, "\n\n")

	return rows
}
