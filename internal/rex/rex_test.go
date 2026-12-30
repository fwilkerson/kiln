package rex

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fwilkerson/kiln/internal/rex/rextest"
)

// TestARexThatHangsIsAnError checks that no call waits for good on a rex that does not answer. Once rex does, the next
// call gets its answer.
func TestARexThatHangsIsAnError(t *testing.T) {
	answer, command := answerTime, commandTime
	answerTime, commandTime = 200*time.Millisecond, 200*time.Millisecond

	t.Cleanup(func() { answerTime, commandTime = answer, command })
	dir := t.TempDir()
	put := func(script string) {
		if err := os.WriteFile(filepath.Join(dir, "rex"), []byte("#!/bin/sh\n"+script), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	put("exec sleep 20\n")

	server := NewServer()

	_, all := server.All(t.Context())
	_, here := server.Exists(t.Context(), "session:1")
	for _, err := range []error{all, here} {
		if err == nil || !strings.Contains(err.Error(), "no answer") {
			t.Errorf("a rex that hangs fails with %v", err)
		}
	}

	answerTime = answer

	put("read -r all && printf 'all 0\\n\\n'\n")

	if _, err := server.All(t.Context()); err != nil {
		t.Errorf("once rex answers, the next look fails with %v", err)
	}
}

// TestFocus checks that the Rex app is told which tab to show, whichever Rex session it shows. When the app refuses, or
// there is none, the developer reads where the tab is.
func TestFocus(t *testing.T) {
	const (
		off   = "Error: Rex.app is not accepting actions. Turn on Remote Control in its Settings under General."
		none  = "Error: client target default not found: no app client is connected"
		where = ". The tab is open in the Rex session kiln-shop"
	)

	for _, c := range []struct{ name, selects, want string }{
		{"allowed", "", ""},
		{"refused", "echo '" + off + "' >&2; exit 1", "Rex's Remote Control is off" + where},
		{"without an app", "echo '" + none + "' >&2; exit 3", "no Rex app is connected" + where},
		{"failed", "echo 'Error: it broke' >&2; exit 1", "rex do: exit status 1: Error: it broke" + where},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir, log := rextest.Fake(t, `case "$1" in
all) echo '[{"block":"block:there","place":"session:2","session":"kiln-shop","window":"window:7"}]' ;;
do) `+c.selects+` ;;
esac`)

			got := ""
			if err := NewServerOf(filepath.Join(dir, "rex")).Focus(t.Context(), "block:there"); err != nil {
				got = err.Error()
			}

			if got != c.want {
				t.Errorf("Focus fails with %q, want %q", got, c.want)
			}

			ran, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}

			want := "do session.select session_id=session:2 window_id=window:7\n"
			if !strings.Contains(string(ran), want) {
				t.Errorf("Focus ran:\n%swant:\n%s", ran, want)
			}
		})
	}
}

// TestOnlyALookTellsThatATabIsClosed checks that a command which finds something else missing than the tab does not
// pass for a closed tab. Rex exits with 3 for whatever it does not find.
func TestOnlyALookTellsThatATabIsClosed(t *testing.T) {
	for _, c := range []struct {
		name, looks string
		gone        bool
	}{
		{"open", `echo '[{"block":"block:1"}]'`, false},
		{"closed", "", true},
		{"unknown, since the look fails", "exit 1", false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			dir, _ := rextest.Fake(t, `case "$1" in
all) `+c.looks+` ;;
*) echo 'Error: something not found' >&2; exit 3 ;;
esac`)
			server := NewServerOf(filepath.Join(dir, "rex"))

			if err := server.Paste(t.Context(), "block:1", "2"); err == nil || errors.Is(err, ErrGone) != c.gone {
				t.Errorf("a paste fails with %v, want %q: %t", err, ErrGone, c.gone)
			}

			if err := server.Close(t.Context(), "block:1"); (err == nil) != c.gone {
				t.Errorf("a close fails with %v, want no error: %t", err, c.gone)
			}
		})
	}
}

// TestPaste checks that text arrives as a paste. Claude Code takes a digit that is typed for a choice's number.
func TestPaste(t *testing.T) {
	dir := t.TempDir()

	log := filepath.Join(dir, "log")
	script := "#!/bin/sh\necho \"$*\" >> '" + log + "'\n"
	if err := os.WriteFile(filepath.Join(dir, "rex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	if err := NewServer().Paste(t.Context(), "block:1", "2"); err != nil {
		t.Fatal(err)
	}

	ran, err := os.ReadFile(log)
	want := "send -s block:1 -b block:1 \x1b[200~2\x1b[201~\n"
	if err != nil || string(ran) != want {
		t.Errorf("Paste ran %q (%v), want %q", ran, err, want)
	}
}

func TestSpaced(t *testing.T) {
	for text, want := range map[string]string{
		"rather\x1b[1Cthan\x1b[Crun":       "rather than run",
		"a\x1b[12Cb":                       "a            b",
		"\x1b[38;2;177;185;249mrun\x1b[0m": "\x1b[38;2;177;185;249mrun\x1b[0m",
	} {
		if got := cursorMovesToSpaces(text); got != want {
			t.Errorf("cursorMovesToSpaces(%q) = %q, want %q", text, got, want)
		}
	}
}
