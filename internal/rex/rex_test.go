package rex

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestFocusInAnotherSession checks that the Rex app is told which tab to show, and that the developer reads where the
// tab is when the app refuses. A script stands in for rex.
func TestFocusInAnotherSession(t *testing.T) {
	const off = "Error: Rex.app is not accepting actions. Turn on Remote Control in its Settings under General."
	for _, c := range []struct{ name, fails, want string }{
		{"allowed", "", ""},
		{"refused", off, "the tab is in the Rex session kiln-shop, and Rex's Remote Control setting is off"},
		{"failed", "Error: no app", "the tab is in the Rex session kiln-shop: rex do: exit status 1: Error: no app"},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			log := filepath.Join(dir, "log")
			script := `#!/bin/sh
echo "$*" >> "$LOG"
case "$*" in
"block inspect"*block:there*) echo '{"session_id":"session:2","block":{"window_id":"window:7"}}' ;;
"session inspect block:here"*) echo '{"session_id":"session:1","label":"home"}' ;;
"session inspect"*) echo '{"session_id":"session:2","label":"kiln-shop"}' ;;
"do "*) [ -z "$FAILS" ] || { echo "$FAILS" >&2; exit 1; } ;;
esac
`
			if err := os.WriteFile(filepath.Join(dir, "rex"), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}

			t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
			t.Setenv("LOG", log)
			t.Setenv("FAILS", c.fails)
			got := ""
			if err := Focus(t.Context(), "block:there", "block:here"); err != nil {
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

// TestPaste checks that text arrives as a paste. Claude Code takes a digit that is typed for a choice's number.
func TestPaste(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "log")
	script := "#!/bin/sh\necho \"$*\" >> '" + log + "'\n"
	if err := os.WriteFile(filepath.Join(dir, "rex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := Paste(t.Context(), "block:1", "2"); err != nil {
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
		if got := spaced(text); got != want {
			t.Errorf("spaced(%q) = %q, want %q", text, got, want)
		}
	}
}
