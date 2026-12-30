package rex

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	lua "github.com/yuin/gopher-lua"
)

// TestATabGetsTheRoomThereIs checks that a tab which no app shows takes the size that the board has for it. Any other
// tab stays as it is, and none gets smaller than Rex opens it.
func TestATabGetsTheRoomThereIs(t *testing.T) {
	playRex(t, "", "")

	server := NewServer()
	for _, c := range []struct {
		block         string
		columns, rows int
		want          string
	}{
		{"block:2", 137, 35, "137x35"},
		{"block:2", 117, 35, "117x35"},
		{"block:2", 39, 8, "80x24"},
		{shown, 137, 35, "80x24"},
	} {
		if err := server.Fit(t.Context(), c.block, c.columns, c.rows); err != nil {
			t.Fatal(err)
		}

		screen, err := server.Screen(t.Context(), c.block)
		if err != nil || !strings.HasSuffix(screen, " in "+c.want) {
			t.Errorf("with room for %dx%d, there is %q (%v), want it in %s", c.columns, c.rows, screen, err, c.want)
		}
	}

	// Two boards of different sizes show the same tab, and each looks again.
	other := NewServer()
	for _, s := range []struct {
		*Server
		columns int
	}{{server, 137}, {other, 117}, {server, 137}} {
		if err := s.Fit(t.Context(), "block:2", s.columns, 35); err != nil {
			t.Fatal(err)
		}
	}

	if screen, err := server.Screen(t.Context(), "block:2"); err != nil || !strings.HasSuffix(screen, " in 117x35") {
		t.Errorf("two boards take turns to resize a tab: %q (%v)", screen, err)
	}

	if err := server.Fit(t.Context(), "block:3", 137, 35); err != nil {
		t.Errorf("a tab that closed meanwhile fails with %v", err)
	}
}

// TestExists checks that kiln finds a Rex session by its ID.
func TestExists(t *testing.T) {
	playRex(t, "", "")

	for place, want := range map[string]bool{"session:2": true, "session:3": false, "": false} {
		if got, err := NewServer().Exists(t.Context(), place); err != nil || got != want {
			t.Errorf("the session %q is there: %t (%v), want %t", place, got, err, want)
		}
	}
}

// TestFolder checks that kiln knows the folder of a tab also while Rex cannot read that of the program there. Rex names
// no program for a moment after each command ends, and no folder of one that runs as root.
func TestFolder(t *testing.T) {
	const root = `{"foreground":{"name":"sudo"}}`

	for _, c := range []struct{ name, process, reported, want string }{
		{"a program", `{"foreground":{"cwd":"/shop/cart"}}`, "file://mac.local/shop", "/shop/cart"},
		{"a command that just ended", `{"child":{"name":"login"}}`, "file://mac.local/my%20shop", "/my shop"},
		{"a program of root's", root, "/100% shop", "/100% shop"},
		{"a shell that starts", root, "", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			playRex(t, "", "")
			t.Setenv(process, c.process)
			t.Setenv(reported, c.reported)

			programs, err := NewServer().All(t.Context())
			if err != nil || len(programs) == 0 || programs[0].Dir != c.want {
				t.Errorf("the tabs are %+v (%v), want the first in %q", programs, err, c.want)
			}
		})
	}
}

// TestMain has the test binary play rex where [playRex] starts it.
func TestMain(m *testing.M) {
	if os.Getenv("PLAY_REX") == "" {
		os.Exit(m.Run())
	}

	if err := play(os.Args[3]); err != nil { // after do -e
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

// TestOnlyAClosedTabIsLeftOut checks that a look leaves out a tab or a session that closes meanwhile. Anything
// else that Rex refuses is an error, since the tab would otherwise pass for a closed one.
func TestOnlyAClosedTabIsLeftOut(t *testing.T) {
	for _, method := range []string{"session.view", "session.list_blocks", "program_status"} {
		want := []string{"block:1"}
		if method == "session.view" {
			want = append(want, "block:2") // the view only names the tabs
		}

		playRex(t, "", method+" session:2 not_found")

		if got, err := blocks(t, NewServer()); err != nil || !slices.Equal(got, want) {
			t.Errorf("where %s finds nothing, kiln sees the tabs %q (%v), want %q", method, got, err, want)
		}

		playRex(t, "", method+" session:2 conflict")

		if got, err := blocks(t, NewServer()); err == nil || !strings.Contains(err.Error(), "code=conflict") {
			t.Errorf("where Rex refuses %s, kiln sees the tabs %q (%v), want Rex's error", method, got, err)
		}
	}

	// Rex keeps what is left of a long screen for some minutes, so that can be gone while the tab is open.
	for _, refused := range []string{"session.list_blocks session:2 conflict", "format session:2 conflict",
		"blob_read session:2 conflict", "blob_read session:2 not_found"} {
		playRex(t, "", refused)

		if _, err := NewServer().Screen(t.Context(), "block:2"); err == nil || errors.Is(err, ErrGone) {
			t.Errorf("with %q, the screen of an open tab fails with %v, want another error", refused, err)
		}
	}
}

// TestOnlyAShellIsRestored checks that kiln tells a tab that Rex brought back with a shell in it from one that still
// runs what it was opened for. A session at work must not pass for a shell, or a second one would start beside it.
func TestOnlyAShellIsRestored(t *testing.T) {
	for _, c := range []struct {
		name, process string
		want          bool
	}{
		{"kiln's command", `{"child":{"name":"bash","argv0":"sh"},"foreground":{"name":"claude"}}`, false},
		{"a shell on macOS", `{"child":{"name":"login"},"foreground":{"name":"zsh","argv0":"-zsh"}}`, true},
		{"a shell elsewhere", `{"child":{"name":"zsh","argv0":"-zsh"}}`, true},
		{"what Rex cannot tell", `{}`, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			playRex(t, "", "")
			t.Setenv(process, c.process)

			server := NewServer()

			programs, err := server.All(t.Context())
			if err != nil || len(programs) == 0 || programs[0].Restored != c.want {
				t.Fatalf("the tabs are %+v (%v), want the first restored: %t", programs, err, c.want)
			}

			if runs, err := server.Runs(t.Context(), "block:1"); err != nil || runs == c.want {
				t.Errorf("the tab still runs what it was opened for: %t (%v), want %t", runs, err, !c.want)
			}
		})
	}
}

// TestTabsOfEverySession checks that kiln sees the tabs of each Rex session from wherever it runs, and their screens.
func TestTabsOfEverySession(t *testing.T) {
	for _, from := range []string{"block:1", ""} { // in a tab of the first session, or in none, as from launchd
		playRex(t, from, "")

		server := NewServer()
		if got, err := blocks(t, server); err != nil || !slices.Equal(got, []string{"block:1", "block:2"}) {
			t.Errorf("from the tab %q, kiln sees the tabs %q (%v), want one in each session", from, got, err)
		}

		want := "the screen of block:2 in 80x24"
		if screen, err := server.Screen(t.Context(), "block:2"); err != nil || screen != want {
			t.Errorf("from the tab %q, the other session's tab shows %q (%v)", from, screen, err)
		}

		if _, err := server.Screen(t.Context(), "block:3"); !errors.Is(err, ErrGone) {
			t.Errorf("the screen of a closed tab fails with %v, want %v", err, ErrGone)
		}
	}
}

// shown is the tab that an app shows.
const shown = "block:1"

// process holds what Rex answers a test of the processes in each tab.
const process = "PROCESS"

// reported holds the folder that a program in each tab told Rex last, in a test.
const reported = "REPORTED"

// refuse names what Rex refuses to a test, as "<method> <session> <code>".
const refuse = "REFUSE"

// sizes names the folder with the size of each tab that got one. All that play rex in a test share it.
const sizes = "SIZES"

func blocks(t *testing.T, server *Server) ([]string, error) {
	t.Helper()

	programs, err := server.All(t.Context())

	var ids []string
	for _, p := range programs {
		ids = append(ids, p.Block)
	}

	return ids, err
}

func fromLua(v lua.LValue) any {
	table, ok := v.(*lua.LTable)
	switch {
	case !ok && v == lua.LNil:
		return nil
	case v.Type() == lua.LTBool:
		return lua.LVAsBool(v)
	case !ok:
		return v.String()
	case table.Len() > 0:
		var list []any

		table.ForEach(func(_, item lua.LValue) { list = append(list, fromLua(item)) })

		return list
	}

	object := map[string]any{}

	table.ForEach(func(key, item lua.LValue) { object[key.String()] = fromLua(item) })

	return object
}

// play runs a script beside two sessions with a tab each. As Rex does, it answers for a session only once the script's
// connection is attached to it, or to all. It starts attached to the session of its own tab.
func play(script string) error {
	attached := map[string]bool{"session:" + strings.TrimPrefix(os.Getenv("REX_BLOCK"), "block:"): true}
	all := false
	sizeOf := func(n string) []byte {
		if size, err := os.ReadFile(os.Getenv(sizes) + n); err == nil {
			return size
		}

		return []byte(`{"columns":80,"rows":24}`)
	}

	answer := func(method string, args map[string]any) (string, string) {
		id, _ := args["session_id"].(string)
		n := strings.TrimPrefix(id, "session:")

		if of, ok := args["method"].(string); ok {
			method = of // that of the block
		}

		code, refused := strings.CutPrefix(os.Getenv(refuse), method+" "+id+" ")
		switch {
		case method == "session.list":
			return `{"sessions":[{"session_id":"session:1"},{"session_id":"session:2"}]}`, ""
		case method == "session.attach_all":
			all = true
			return "{}", ""
		case !all && !attached[id]:
			return "", "stream is not attached to session " + id + " (status=409 code=conflict)"
		case refused:
			return "", "refused (status=400 code=" + code + ")"
		case method == "session.view":
			return `{"windows":[{"window_id":"window:` + n + `"}]}`, ""
		case method == "session.list_blocks":
			return `{"blocks":[{"block_id":"block:` + n + `","window_id":"window:` + n +
				`","creator_name":"com.superlogical.terminal"}]}`, ""
		case method == "size" && "block:"+n == shown:
			return `{"columns":80,"rows":24,"owner":"client:1"}`, ""
		case method == "size":
			return string(sizeOf(n)), ""
		case method == "resize":
			to, _ := args["args"].(map[string]any)

			size := fmt.Sprintf(`{"columns":%s,"rows":%s}`, to["columns"], to["rows"])
			if err := os.WriteFile(os.Getenv(sizes)+n, []byte(size), 0o600); err != nil {
				return "", err.Error()
			}

			return "{}", ""
		case method == "process" && os.Getenv(process) != "":
			return os.Getenv(process), ""
		case method == "pwd" && os.Getenv(reported) != "":
			return `{"pwd":"` + os.Getenv(reported) + `"}`, ""
		case method == "format":
			return `{"content":"the screen of ","id":"rest"}`, ""
		case method == "blob_read":
			var size struct{ Columns, Rows int }

			_ = json.Unmarshal(sizeOf(n), &size)

			return fmt.Sprintf(`{"data":"block:%s in %dx%d","eof":"true"}`, n, size.Columns, size.Rows), ""
		}

		return "{}", ""
	}

	l := lua.NewState()
	defer l.Close()

	rex, encoder := l.NewTable(), l.NewTable()
	l.SetGlobal("rex", rex)
	rex.RawSetString("json", encoder)
	encoder.RawSetString("encode", l.NewFunction(func(l *lua.LState) int {
		text, err := json.Marshal(fromLua(l.CheckAny(1)))
		if err != nil {
			l.RaiseError("%v", err)
		}

		l.Push(lua.LString(text))

		return 1
	}))

	rex.RawSetString("call", l.NewFunction(func(l *lua.LState) int {
		args, _ := fromLua(l.Get(2)).(map[string]any)
		text, refused := answer(l.CheckString(1), args)
		if refused != "" {
			l.Push(lua.LNil)
			l.Push(lua.LString(refused))

			return 2
		}

		var got any
		if err := json.Unmarshal([]byte(text), &got); err != nil {
			l.RaiseError("%v", err)
		}

		l.Push(toLua(l, got))

		return 1
	}))

	return l.DoString(script)
}

// playRex has rex run a script as Rex does, for a kiln in the tab from.
func playRex(t *testing.T, from, refused string) {
	t.Helper()

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	dir := t.TempDir()
	script := "#!/bin/sh\nPLAY_REX=1 exec '" + self + "' \"$@\"\n"
	if err := os.WriteFile(filepath.Join(dir, "rex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("REX_BLOCK", from)
	t.Setenv(refuse, refused)
	t.Setenv(sizes, dir+"/size-")
}

func toLua(l *lua.LState, v any) lua.LValue {
	table := l.NewTable()

	switch v := v.(type) {
	case []any:
		for _, item := range v {
			table.Append(toLua(l, item))
		}
	case map[string]any:
		for key, item := range v {
			table.RawSetString(key, toLua(l, item))
		}
	case float64:
		return lua.LNumber(v)
	default:
		return lua.LString(fmt.Sprint(v))
	}

	return table
}
