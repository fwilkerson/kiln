// Package rex opens and watches terminals in Rex, through its command line. It is the one place where kiln knows Rex.
//
//	block, err := rex.Open(ctx, rex.Tab{Place: place, Label: "bugs", Dir: tree, Command: "exec claude 'Hi'"})
//	tabs, err := rex.All(ctx)
//	for _, p := range tabs {
//		if p.Block == block && p.State == rex.Blocked {
//			err = rex.Key(ctx, block, "2")
//		}
//	}
//
// A program tells Rex what it is doing by the Program Status Protocol, and Claude Code does. So All needs to read no
// screen: https://www.superlogical.com/rex/docs/build/program-status
package rex

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// ClaudeCode is the App of a tab where Claude Code runs.
const ClaudeCode = "claude-code"

// all is a script that asks each tab of each session what runs there. One process of rex does so in the time that one
// call for one tab takes. A call that fails returns nil, as when a tab closes meanwhile, and its tab is left out.
const all = `
local list, err = rex.call("session.list")
if list == nil then error(err, 0) end
local tabs = {}
for _, s in ipairs(list.sessions or {}) do
  local id = s.session_id
  local here = rex.call("session.attach", { session_id = id })
  local labels = {}
  for _, w in ipairs(here and here.view.windows or {}) do labels[w.window_id] = w.label end
  local held = here and rex.call("session.list_blocks", { session_id = id })
  for _, b in ipairs(held and held.blocks or {}) do
    local function ask(method)
      return rex.call("block.method", { session_id = id, block_id = b.block_id, method = method })
    end
    local status = ask("program_status")
    if status ~= nil then
      local tab = { block = b.block_id, place = id, session = s.label, window = b.window_id }
      tab.label = labels[b.window_id]
      tab.dir = ((ask("process") or {}).foreground or {}).cwd
      -- An empty table would become an object, and not a list.
      if status.records and #status.records > 0 then
        tab.records = status.records
        tab.title = (ask("title") or {}).title
      end
      tabs[#tabs + 1] = tab
    end
  end
end
if #tabs > 0 then return tabs end
`

// clear is a script that ends a Rex session with no tab, and returns whether the session is gone. One process looks and
// ends it, so that a tab which the developer opens has no time to come in between.
const clear = `
local list, err = rex.call("session.list")
if list == nil then error(err, 0) end
for _, s in ipairs(list.sessions or {}) do
  if s.session_id == rex.args.place then
    local here, err = rex.call("session.attach", { session_id = s.session_id })
    if here == nil then error(err, 0) end
    if #(here.view.windows or {}) > 0 then return { gone = false } end
    local _, err = rex.call("session.destroy", { session_id = s.session_id })
    if err ~= nil then error(err, 0) end
  end
end
return { gone = true }
`

// ErrGone is the error for a tab that is closed.
var ErrGone = errors.New("its tab is closed")

// The states a program may report, and None for a program that reported nothing.
const (
	None    = ""
	Idle    = "idle"
	Working = "working"
	Blocked = "blocked"
	Done    = "done"
	Failed  = "error"
)

// The kinds of question that a Blocked program asks with numbered answers.
const (
	Question   = "question"
	Permission = "permission"
)

// notFound is how rex exits for a session or a block that is not there.
const notFound = 3

// These stand around text that is pasted, for a program that asked for bracketed paste.
const (
	pasteStart = "\x1b[200~"
	pasteEnd   = "\x1b[201~"
)

// forward moves the cursor to the right.
var forward = regexp.MustCompile("\x1b\\[[0-9]*C")

// Program is what runs in a tab.
type Program struct {
	Status

	Block string
	// Place is the ID of the Rex session that the tab is in.
	Place string
	// App names a program that reports its status, such as [ClaudeCode].
	App string
	// Dir is the folder that the program works in, or "" where Rex cannot tell.
	Dir string
	// Title is what the program calls its tab. Label is what a person called it, and Session the label of the Rex
	// session it is in. Each may be "".
	Title, Label, Session string
}

// Status is what the program in a tab last said of itself.
type Status struct {
	State string `json:"state"`
	// Kind says what a Blocked program waits for: permission, question or auth.
	Kind string `json:"kind"`
	// Says is one line on what the program does or asks.
	Says string `json:"msg"`
	// Steps are what runs within the program, such as a tool call or a workflow.
	Steps []string `json:"-"`
}

// Tab is a terminal to open.
type Tab struct {
	// Place is the ID of the Rex session to open the tab in. A label would not do, since agents rename sessions.
	Place string
	Label string
	Dir   string
	// Command runs with sh -c.
	Command string
	Env     map[string]string
}

// place is a Rex session. Label is "" for one without a name.
type place struct {
	ID    string `json:"session_id"`
	Label string `json:"label"`
}

// record is one part of what a program reports. The one without an ID is on the program as a whole.
type record struct {
	Status

	ID    string `json:"id"`
	App   string `json:"app"`
	Title string `json:"title"`
}

// Same is whether both say the same. The steps within the program are left out.
func (s Status) Same(as Status) bool {
	return s.State == as.State && s.Kind == as.Kind && s.Says == as.Says
}

// All returns what runs in each tab of each session.
func All(ctx context.Context) ([]Program, error) {
	out, err := run(ctx, "do", "-e", all)
	if err != nil || len(bytes.TrimSpace(out)) == 0 {
		return nil, err
	}

	var tabs []struct {
		Block   string   `json:"block"`
		Dir     string   `json:"dir"`
		Label   string   `json:"label"`
		Place   string   `json:"place"`
		Session string   `json:"session"`
		Title   string   `json:"title"`
		Window  string   `json:"window"`
		Records []record `json:"records"`
	}
	if err := json.Unmarshal(out, &tabs); err != nil {
		return nil, fmt.Errorf("rex do: %w", err)
	}

	programs := make([]Program, len(tabs))
	for i, t := range tabs {
		p := Program{Block: t.Block, Place: t.Place, Dir: t.Dir, Title: t.Title, Label: t.Label,
			Session: t.Session}
		// Rex labels a tab that nobody named by the end of its ID.
		if end, ok := strings.CutPrefix(t.Label, "Window "); ok && strings.HasSuffix(t.Window, end) {
			p.Label = ""
		}

		p.App, p.Status = read(t.Records)
		programs[i] = p
	}

	return programs, nil
}

// Clear ends a Rex session that has no tab left, and reports whether the session is gone. Rex itself keeps a session
// whose last tab closed.
func Clear(ctx context.Context, place string) (gone bool, err error) {
	out, err := run(ctx, "do", "-e", clear, "place="+place)
	if err != nil {
		return false, err
	}

	var said struct {
		Gone bool `json:"gone"`
	}
	if err := json.Unmarshal(out, &said); err != nil {
		return false, fmt.Errorf("rex do: %w", err)
	}

	return said.Gone, nil
}

// Close closes a tab, and ends its program. A tab that is closed already is no error.
func Close(ctx context.Context, block string) error {
	_, err := run(ctx, "block", "close", "-s", block, block)
	if errors.Is(err, ErrGone) {
		return nil
	}

	return err
}

// Focus shows the tab to the developer. The tab may be in another Rex session. Then the Rex app must switch to that
// session, which it does only with its Remote Control setting on.
func Focus(ctx context.Context, block, from string) error {
	if _, err := run(ctx, "focus", "-s", block, block); err != nil {
		return err
	}

	there, err := session(ctx, block)
	if err != nil {
		return err
	}

	if here, err := session(ctx, from); err == nil && here.ID == there.ID {
		return nil
	}

	window, err := window(ctx, block)
	if err != nil {
		return err
	}

	_, err = run(ctx, "do", "session.select", "session_id="+there.ID, "window_id="+window)
	name := cmp.Or(there.Label, there.ID)
	switch {
	case err == nil:
		return nil
	case strings.Contains(err.Error(), "Remote Control"): // Rex has no exit code of its own for this
		return fmt.Errorf("the tab is in the Rex session %s, and Rex's Remote Control setting is off", name)
	}

	return fmt.Errorf("the tab is in the Rex session %s: %w", name, err)
}

// Here reports whether the tab is open, or the Rex session is there. A Rex that does not answer is an error, and no
// closed tab.
func Here(ctx context.Context, id string) (bool, error) {
	_, err := session(ctx, id)
	if errors.Is(err, ErrGone) {
		return false, nil
	}

	return err == nil, err
}

// IsBlock is whether a word is the ID of a tab.
func IsBlock(id string) bool { return strings.HasPrefix(id, "block:") }

// Key presses a key in the tab, such as "enter" or "2".
func Key(ctx context.Context, block, key string) error {
	_, err := run(ctx, "send-key", "-s", block, "-b", block, key)
	return err
}

// New opens a tab in a Rex session of its own, which gets the name. It returns the IDs of both.
func New(ctx context.Context, name string, tab Tab) (place, block string, err error) {
	return open(ctx, tab, "new", name, "--window", tab.Label)
}

// Open opens a tab in the background, and returns its ID.
func Open(ctx context.Context, tab Tab) (block string, err error) {
	_, block, err = open(ctx, tab, "run", "-s", tab.Place, "--label", tab.Label, "--focus=false")
	return block, err
}

// Paste pastes text into the tab, as the developer would, and returns once a return can follow. Claude Code takes some
// keys that are typed, such as a digit, for an answer to what it asks. What is pasted stays text.
func Paste(ctx context.Context, block, text string) error {
	if _, err := run(ctx, "send", "-s", block, "-b", block, pasteStart+text+pasteEnd); err != nil {
		return err
	}

	// Claude Code takes a return that arrives with the text for a line break in it.
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(200 * time.Millisecond):
		return nil
	}
}

// Screen returns what the tab shows, with its colors as escape sequences.
func Screen(ctx context.Context, block string) (string, error) {
	out, err := run(ctx, "capture", "-s", block, "-b", block, "--format=vt")
	return spaced(string(out)), err
}

// Text returns all that the tab showed, without colors.
func Text(ctx context.Context, block string) (string, error) {
	out, err := run(ctx, "capture", "-s", block, "-b", block, "--trim")
	return string(out), err
}

// open runs the command of rex that opens a tab. Only the one that makes a session says which.
func open(ctx context.Context, tab Tab, args ...string) (place, block string, err error) {
	args = append(args, "--json", "-c", tab.Dir)
	for name, value := range tab.Env {
		args = append(args, "--env", name+"="+value)
	}

	out, err := run(ctx, append(args, "--", "sh", "-c", tab.Command)...)
	if err != nil {
		return "", "", err
	}

	var made struct {
		Place   string   `json:"session_id"`
		Blocks  []string `json:"block_ids"`
		Windows []struct {
			Blocks []string `json:"block_ids"`
		} `json:"initial_windows"`
	}
	if err := json.Unmarshal(out, &made); err != nil {
		return "", "", fmt.Errorf("rex %s: %w", args[0], err)
	}

	for _, w := range made.Windows {
		made.Blocks = append(made.Blocks, w.Blocks...)
	}

	if len(made.Blocks) == 0 {
		return "", "", fmt.Errorf("rex %s named no block: %s", args[0], out)
	}

	return made.Place, made.Blocks[0], nil
}

// read sums up what a program reports.
func read(records []record) (app string, s Status) {
	for _, r := range records {
		if r.ID == "" {
			app, s.State, s.Kind, s.Says = r.App, r.State, r.Kind, r.Says
		} else if r.State == Working {
			s.Steps = append(s.Steps, r.Title)
		}
	}

	return app, s
}

func run(ctx context.Context, args ...string) ([]byte, error) {
	var out, failed bytes.Buffer
	cmd := exec.CommandContext(ctx, "rex", args...)
	cmd.Stdout, cmd.Stderr = &out, &failed
	err := cmd.Run()
	if exit := new(exec.ExitError); errors.As(err, &exit) && exit.ExitCode() == notFound {
		return nil, ErrGone
	} else if err != nil {
		return nil, fmt.Errorf("rex %s: %w: %s", args[0], err, strings.TrimSpace(failed.String()))
	}

	return out.Bytes(), nil
}

// session finds a session by its ID, or by a block in it.
func session(ctx context.Context, target string) (place, error) {
	if target == "" {
		return place{}, ErrGone
	}

	out, err := run(ctx, "session", "inspect", target, "--json")
	if err != nil {
		return place{}, err
	}

	var s place
	err = json.Unmarshal(out, &s)
	return s, err
}

// spaced writes spaces where a program moved the cursor over them, as Claude Code does. Text that is cut or put beside
// other text would lose them.
func spaced(text string) string {
	return forward.ReplaceAllStringFunc(text, func(move string) string {
		n, err := strconv.Atoi(move[2 : len(move)-1])
		if err != nil {
			n = 1 // without a number, it moves by one
		}

		return strings.Repeat(" ", n)
	})
}

// window returns the ID of the window that holds a block. Rex calls a tab a window.
func window(ctx context.Context, block string) (string, error) {
	out, err := run(ctx, "block", "inspect", "-s", block, block, "--json")
	if err != nil {
		return "", err
	}

	var b struct {
		Block struct {
			Window string `json:"window_id"`
		} `json:"block"`
	}

	err = json.Unmarshal(out, &b)
	return b.Block.Window, err
}
