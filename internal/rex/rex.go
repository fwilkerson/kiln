// Package rex opens and watches terminals in Rex, through its command line. It is the one place where kiln knows Rex.
//
//	server := rex.NewServer()
//	block, err := server.Open(ctx, rex.Tab{Place: place, Label: "bugs", Dir: tree, Command: "exec claude 'Hi'"})
//	tabs, err := server.All(ctx)
//	for _, p := range tabs {
//		if p.Block == block && p.State == rex.Blocked {
//			err = server.Key(ctx, block, "2")
//		}
//	}
//
// What the board asks at each look goes through one process of rex, which [Server] keeps running. All else is a
// command.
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
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fwilkerson/kiln/internal/coprocess"
)

// ErrGone is the error for a tab that is closed. No exit code of rex tells that, since rex exits alike for a tab, a
// session and an app that it does not find. So kiln looks at the open tabs before it says so.
var ErrGone = errors.New("its tab is closed")

// EnvBlock is the variable that holds the tab in which a program runs. A hook of a session that kiln started lacks it,
// since claude.InTab unsets it, and finds its tab in KILN_BLOCK.
const EnvBlock = "REX_BLOCK"

// The states a program may report. A program that reported nothing has "".
const (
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

// Program is what runs in a tab.
type Program struct {
	Status

	Block string
	// Place is the ID of the Rex session that the tab is in.
	Place string
	// App names a program that reports its status, such as "claude-code".
	App string
	// Dir is the folder that the program works in. Where Rex cannot read it, Dir is the one that a program in the tab
	// told Rex last, or "" if none did, as while a shell starts.
	Dir string
	// Title is what the program calls its tab. Label is what a person called it, and Session the label of the Rex
	// session it is in. Each may be "".
	Title, Label, Session string
	// window is the ID by which the Rex app shows the tab. Rex calls a tab a window, and a terminal in it a block.
	window string
	// Restored is whether Rex itself brought the tab back after a restart. It has the ID, the label and the text from
	// before, and only a shell runs in it, with whatever was started there since. A tab that the developer opened for a
	// shell looks the same.
	Restored bool
}

// Server is Rex's server, as the program rex reaches it.
type Server struct {
	program string
	// process keeps running, for what a look asks.
	process *coprocess.Program
}

// Status is what the program in a tab last said of itself.
type Status struct {
	State string `json:"state"`
	// Kind says what a Blocked program waits for: permission, question or auth.
	Kind string `json:"kind"`
	// Says is one line on what the program does or asks.
	Says string `json:"msg"`
	// Since is when the program said so.
	Since time.Time `json:"updated_at"`
	// Steps are what runs within the program, such as a tool call or a workflow.
	Steps []string `json:"-"`
}

// Tab is a terminal to open.
type Tab struct {
	// Place is the ID of the Rex session to open the tab in. A label would not do, since agents rename sessions.
	Place string
	Label string
	Dir   string
	// Command runs with sh -c. Rex does not run it again after a restart, as [Server.Runs] tells.
	Command string
	// Env holds for the tab alone.
	Env map[string]string
}

// NewServer returns the server that the rex on PATH reaches. No process starts before the first request.
func NewServer() *Server { return NewServerOf("rex") }

// NewServerOf is [NewServer] for the rex at a path, such as one that plays Rex for a test.
func NewServerOf(program string) *Server {
	return &Server{program: program, process: coprocess.New(func() *exec.Cmd {
		cmd := exec.Command(program, "do", "-e", serve)
		// By REX_BLOCK, Rex would attach it to the session of kiln's own tab, and send it what the tabs there print.
		cmd.Env = append(os.Environ(), "REX_BLOCK=")

		return cmd
	})}
}

// All returns what runs in each tab of each session.
func (s *Server) All(ctx context.Context) ([]Program, error) {
	out, err := s.ask(ctx, "all")
	if err != nil || len(out) == 0 {
		return nil, err
	}

	var tabs []struct {
		Block    string   `json:"block"`
		Dir      string   `json:"dir"`
		Told     string   `json:"told"`
		Label    string   `json:"label"`
		Place    string   `json:"place"`
		Session  string   `json:"session"`
		Title    string   `json:"title"`
		Window   string   `json:"window"`
		Restored bool     `json:"restored"`
		Records  []record `json:"records"`
	}
	if err := json.Unmarshal(out, &tabs); err != nil {
		return nil, fmt.Errorf("rex do: %w", err)
	}

	programs := make([]Program, len(tabs))
	for i, t := range tabs {
		p := Program{Block: t.Block, Place: t.Place, Dir: cmp.Or(t.Dir, folder(t.Told)), Title: t.Title, Label: t.Label,
			Session: t.Session, Restored: t.Restored, window: t.Window}
		// Rex labels a tab that nobody named by the end of its ID.
		if end, ok := strings.CutPrefix(t.Label, "Window "); ok && strings.HasSuffix(t.Window, end) {
			p.Label = ""
		}

		// The record without an ID is on the program as a whole. The others are on steps within it.
		for _, r := range t.Records {
			if r.ID == "" {
				p.App, p.State, p.Kind, p.Says, p.Since = r.App, r.State, r.Kind, r.Says, r.Since
			} else if r.State == Working {
				p.Steps = append(p.Steps, r.Title)
			}
		}

		programs[i] = p
	}

	return programs, nil
}

// Close closes a tab, and ends its program. A tab that is closed already is no error.
func (s *Server) Close(ctx context.Context, block string) error {
	_, err := s.runOnTab(ctx, block, "block", "close", "-s", block, block)
	if errors.Is(err, ErrGone) {
		return nil
	}

	return err
}

// EndIfEmpty ends a Rex session that has no tab left, and reports whether the session is gone. Rex itself keeps a
// session whose last tab closed.
func (s *Server) EndIfEmpty(ctx context.Context, place string) (gone bool, err error) {
	out, err := s.ask(ctx, "clear "+place)
	return string(out) == "true", err
}

// Exists reports whether a Rex session is there. A Rex that does not answer is an error. [Server.Runs] is for a tab.
func (s *Server) Exists(ctx context.Context, place string) (bool, error) {
	out, err := s.ask(ctx, "exists "+place)
	return string(out) == "true", err
}

// Fit gives a tab room for some columns and rows, and returns once its program had time to draw itself anew. Rex sizes
// a tab only by the window that shows it, so one that nobody opened stays as it started. Fit makes no tab smaller than
// that, since a question of Claude Code's may need it. A tab that the Rex app shows keeps its size.
func (s *Server) Fit(ctx context.Context, block string, columns, rows int) error {
	out, err := s.ask(ctx, fmt.Sprintf("fit %s %d %d", block, max(columns, startColumns), max(rows, startRows)))
	if err != nil || string(out) != "true" {
		return err
	}

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(redrawTime):
		return nil
	}
}

// Focus shows the tab to the developer. "rex focus" picks the pane of a split tab, but only on the server, and the Rex
// app does not follow. The app has to be told as well, which takes its Remote Control setting.
func (s *Server) Focus(ctx context.Context, block string) error {
	programs, err := s.All(ctx)
	if err != nil {
		return err
	}

	at := slices.IndexFunc(programs, func(p Program) bool { return p.Block == block })
	if at < 0 {
		return ErrGone
	}

	if _, err := s.runOnTab(ctx, block, "focus", "-s", block, block); err != nil {
		return err
	}

	tab := programs[at]
	_, err = s.runOnTab(ctx, block, "do", "session.select", "session_id="+tab.Place, "window_id="+tab.window)

	switch {
	case err == nil || errors.Is(err, ErrGone):
		return err
	// Rex has no exit code of its own for either of these.
	case strings.Contains(err.Error(), "Remote Control"):
		err = errors.New("Rex's Remote Control is off")
	case strings.Contains(err.Error(), "no app client is connected"):
		err = errors.New("no Rex app is connected")
	}

	// The reason comes first, since a narrow board cuts off the end.
	return fmt.Errorf("%w. The tab is open in the Rex session %s", err, cmp.Or(tab.Session, tab.Place))
}

// Instance tells one run of Rex's server from the next. A restart closes each tab, or opens it again by itself. Where
// no server runs, it is an error, and starts none.
func (s *Server) Instance(ctx context.Context) (string, error) {
	out, err := s.run(ctx, "server", "status", "--json", "--autostart=false")
	if err != nil {
		return "", err
	}

	var status struct {
		Instance string `json:"instance_id"`
	}

	err = json.Unmarshal(out, &status)

	return status.Instance, err
}

// IsOpen is whether a tab is open, whatever runs there. A Rex that does not answer is an error, and no closed tab.
func (s *Server) IsOpen(ctx context.Context, block string) (bool, error) {
	programs, err := s.All(ctx)

	return slices.ContainsFunc(programs, func(p Program) bool { return p.Block == block }), err
}

// Key presses a key in the tab, such as "enter" or "2".
func (s *Server) Key(ctx context.Context, block, key string) error {
	_, err := s.runOnTab(ctx, block, "send-key", "-s", block, "-b", block, key)
	return err
}

// Open opens a tab in the background, and returns its ID.
func (s *Server) Open(ctx context.Context, tab Tab) (block string, err error) {
	_, block, err = s.open(ctx, tab, "run", "-s", tab.Place, "--label", tab.Label, "--focus=false")
	return block, err
}

// OpenInNewSession opens a tab in a Rex session of its own, which gets the name. It returns the IDs of both.
func (s *Server) OpenInNewSession(ctx context.Context, name string, tab Tab) (place, block string, err error) {
	return s.open(ctx, tab, "new", name, "--window", tab.Label)
}

// Paste pastes text into the tab, as the developer would. A program may take a key that is typed, such as a digit, for
// an answer to what it asks. What is pasted stays text.
func (s *Server) Paste(ctx context.Context, block, text string) error {
	_, err := s.runOnTab(ctx, block, "send", "-s", block, "-b", block, pasteStart+text+pasteEnd)
	return err
}

// Runs is whether a tab is open, and still runs what [Server.Open] started there. A Rex that does not answer is an
// error, and no closed tab.
func (s *Server) Runs(ctx context.Context, block string) (bool, error) {
	programs, err := s.All(ctx)

	return slices.ContainsFunc(programs, func(p Program) bool { return p.Block == block && !p.Restored }), err
}

// Screen returns all that the tab shows and showed, with its colors as escape sequences. [Server.Text] is the
// same without colors.
func (s *Server) Screen(ctx context.Context, block string) (string, error) {
	out, err := s.ask(ctx, "screen "+block)
	if errors.Is(err, coprocess.ErrMissing) {
		return "", ErrGone
	}

	return cursorMovesToSpaces(string(out)), err
}

// Text returns all that the tab showed, without colors.
func (s *Server) Text(ctx context.Context, block string) (string, error) {
	out, err := s.runOnTab(ctx, block, "capture", "-s", block, "-b", block, "--trim")
	return string(out), err
}

// Same is whether both say the same, whenever they did. The steps within the program are left out.
func (s Status) Same(as Status) bool {
	return s.State == as.State && s.Kind == as.Kind && s.Says == as.Says
}

// CommandHere returns a command that does in the terminal of this process what [Server.Open] would do in a new tab. It
// uses neither Place nor Label, and adds Env to env.
func (t Tab) CommandHere(env []string) *exec.Cmd {
	cmd := exec.Command("sh", "-c", t.Command)
	cmd.Dir, cmd.Env = t.Dir, slices.Clone(env)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr

	for name, value := range t.Env {
		cmd.Env = append(cmd.Env, name+"="+value)
	}

	return cmd
}

// IsBlock is whether a word is the ID of a tab.
func IsBlock(id string) bool { return strings.HasPrefix(id, "block:") }

// serve is a script that answers the requests of [Server], as package coprocess has it. Where Rex refuses or does not
// answer, the script ends with Rex's error, and the next request starts it again.
const serve = `
-- What Rex answers, or nil for a session or a tab that is closed, as it may be since the script heard of it. Any other
-- error says nothing of the tab, so it must not pass for a closed one.
local function call(method, args)
  local got, err = rex.call(method, args)
  if err == nil then return got end
  local code = tostring(err):match("code=([%w_]+)")
  if code ~= "not_found" and code ~= "session_not_found" then error(err, 0) end
end

local function ask(session, block, method, args)
  return call("block.method", { session_id = session, block_id = block, method = method, args = args })
end

-- The terminals of a session. Its other blocks, such as a tunnel, have no program.
local function terminals(session)
  local found = {}
  for _, b in ipairs((call("session.list_blocks", { session_id = session }) or {}).blocks or {}) do
    if b.creator_name == "com.superlogical.terminal" then found[#found + 1] = b end
  end
  return found
end

-- The session that a tab is in, or nil for a tab that is closed.
local function home(block)
  for _, s in ipairs(call("session.list").sessions or {}) do
    for _, b in ipairs(terminals(s.session_id)) do
      if b.block_id == block then return s.session_id end
    end
  end
end

-- Rex answers for a session only once it is attached to it, or to all. This joins none, and brings no tab's output.
call("session.attach_all", { event_scope = "session" })

local answers = {}

-- What runs in each tab of each session. A tab that closes meanwhile is left out. Rex starts a command as the tab's own
-- process, whatever the developer's shell is. In a tab that it brings back after a restart, that process is a login
-- shell, whose name starts with a dash, or on macOS login, which starts the shell.
function answers.all()
  local tabs = {}
  for _, s in ipairs(call("session.list").sessions or {}) do
    local id = s.session_id
    local labels = {}
    for _, w in ipairs((call("session.view", { session_id = id }) or {}).windows or {}) do
      labels[w.window_id] = w.label
    end
    for _, b in ipairs(terminals(id)) do
      local status = ask(id, b.block_id, "program_status")
      if status ~= nil then
        local tab = { block = b.block_id, place = id, session = s.label, window = b.window_id }
        tab.label = labels[b.window_id]
        local process = ask(id, b.block_id, "process") or {}
        local first = process.child or {}
        tab.dir = (process.foreground or {}).cwd
        -- Rex cannot read the folder of root's programs. For a moment after each command ends, it names no program.
        if not tab.dir then tab.told = (ask(id, b.block_id, "pwd") or {}).pwd end
        tab.restored = first.name == "login" or (first.argv0 or ""):sub(1, 1) == "-"
        -- An empty table would become an object, and not a list.
        if status.records and #status.records > 0 then
          tab.records = status.records
          tab.title = (ask(id, b.block_id, "title") or {}).title
        end
        tabs[#tabs + 1] = tab
      end
    end
  end
  return #tabs > 0 and rex.json.encode(tabs) or ""
end

-- The room that each tab got last. A tab gets the same room only once, so two boards do not take turns to resize it.
local given = {}

-- Gives a tab some room, and returns whether that changed its size. A tab with an owner has the size that fits the Rex
-- app which shows it.
function answers.fit(args)
  local block, columns, rows = args:match("^(%S+) (%d+) (%d+)$")
  columns, rows = tonumber(columns), tonumber(rows)
  local session = home(block)
  local size = session and ask(session, block, "size")
  if not size or size.owner then
    given[block] = nil
    return "false"
  end
  if given[block] == args then return "false" end
  if size.columns ~= columns or size.rows ~= rows then
    ask(session, block, "resize", { columns = columns, rows = rows })
  end
  given[block] = args
  return tostring(size.columns ~= columns or size.rows ~= rows)
end

-- What a tab shows and showed, with its colors, or nil for a tab that is closed. Rex hands out a long text in parts.
function answers.screen(block)
  local session = home(block)
  local most = 960 * 1024
  local got = session and ask(session, block, "format", { format = "vt", max_bytes = most })
  if not got then return nil end
  local parts, size, id = { got.content }, #got.content, got.id
  while id do
    local part = ask(session, block, "blob_read", { id = id, offset = size, max_bytes = most })
    if part == nil then error("Rex no longer holds the rest of the screen", 0) end
    parts[#parts + 1], size = part.data, size + #part.data
    if part.eof then id = nil end
  end
  return table.concat(parts)
end

-- Returns whether a session is there, with a tab or without.
function answers.exists(place)
  for _, s in ipairs(call("session.list").sessions or {}) do
    if s.session_id == place then return "true" end
  end
  return "false"
end

-- Ends a session with no tab, and returns whether the session is gone. Nothing comes between the look and the end, so
-- that a tab which the developer opens has no time to.
function answers.clear(place)
  for _, s in ipairs(call("session.list").sessions or {}) do
    if s.session_id == place then
      local here = call("session.view", { session_id = place }) or {}
      if #(here.windows or {}) > 0 then return "false" end
      call("session.destroy", { session_id = place })
    end
  end
  return "true"
end

for line in io.lines() do
  local what, id = line:match("^(%S+) ?(.*)$")
  local text = answers[what](id)
  if text then
    io.write(what, " ", #text, "\n", text, "\n")
  else
    io.write(what, " missing\n")
  end
  io.stdout:flush()
end
`

// These are the most that rex may take, or all that kiln does with it would hang with it. A command that is cut off may
// have opened a tab all the same. rex itself gives up on a request after 10 seconds, so a command gets longer, and only
// one that hangs is cut off. A test shortens both.
var (
	answerTime  = 10 * time.Second
	commandTime = time.Minute
)

// The size of a tab that no window has shown yet.
const (
	startColumns = 80
	startRows    = 24
)

// redrawTime is how long a program gets to draw itself in a new size.
const redrawTime = 200 * time.Millisecond

// These stand around text that is pasted, for a program that asked for bracketed paste.
const (
	pasteStart = "\x1b[200~"
	pasteEnd   = "\x1b[201~"
)

// forward moves the cursor to the right.
var forward = regexp.MustCompile("\x1b\\[[0-9]*C")

// record is one part of what a program reports. The one without an ID is on the program as a whole.
type record struct {
	Status

	ID    string `json:"id"`
	App   string `json:"app"`
	Title string `json:"title"`
}

func (s *Server) ask(ctx context.Context, request string) (out []byte, err error) {
	err = within(ctx, answerTime, func(ctx context.Context) error {
		_, out, err = s.process.Ask(ctx, request)
		return err
	})

	return out, err
}

// open runs the command of rex that opens a tab. Only the one that makes a session says which.
func (s *Server) open(ctx context.Context, tab Tab, args ...string) (place, block string, err error) {
	args = append(args, "--json", "-c", tab.Dir)
	for name, value := range tab.Env {
		args = append(args, "--env", name+"="+value)
	}

	out, err := s.run(ctx, append(args, "--", "sh", "-c", tab.Command)...)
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

func (s *Server) run(ctx context.Context, args ...string) ([]byte, error) {
	var out, failed bytes.Buffer

	err := within(ctx, commandTime, func(ctx context.Context) error {
		cmd := exec.CommandContext(ctx, s.program, args...)

		cmd.Stdout, cmd.Stderr = &out, &failed
		cmd.WaitDelay = time.Second
		if err := cmd.Run(); !errors.Is(err, exec.ErrWaitDelay) {
			return err
		}

		return nil // it did well, and left a program running that holds on to its output, such as Rex's server
	})
	if err != nil {
		return nil, fmt.Errorf("rex %s: %w: %s", args[0], err, strings.TrimSpace(failed.String()))
	}

	return out.Bytes(), nil
}

// runOnTab is run for a command on a tab. Where the command fails and the tab is closed, the error is [ErrGone].
func (s *Server) runOnTab(ctx context.Context, block string, args ...string) ([]byte, error) {
	out, err := s.run(ctx, args...)
	if err == nil {
		return out, nil
	}

	if open, lookErr := s.IsOpen(ctx, block); lookErr == nil && !open {
		return nil, ErrGone
	}

	return nil, err
}

// cursorMovesToSpaces writes spaces where a program moved the cursor over them. Text that is cut or put beside
// other text would lose them.
func cursorMovesToSpaces(text string) string {
	return forward.ReplaceAllStringFunc(text, func(move string) string {
		n, err := strconv.Atoi(move[2 : len(move)-1])
		if err != nil {
			n = 1 // without a number, it moves by one
		}

		return strings.Repeat(" ", n)
	})
}

// folder is the path of a folder that a program told Rex, which may be a file URL.
func folder(told string) string {
	if at, err := url.Parse(told); err == nil && at.Scheme == "file" {
		return at.Path
	}

	return told
}

// within runs do, and returns an error that says Rex gave no answer if it takes longer than limit.
func within(ctx context.Context, limit time.Duration, do func(context.Context) error) error {
	soon, cancel := context.WithTimeout(ctx, limit)
	defer cancel()

	err := do(soon)
	if err != nil && soon.Err() != nil && ctx.Err() == nil {
		return fmt.Errorf("Rex gave no answer within %s", limit)
	}

	return err
}
