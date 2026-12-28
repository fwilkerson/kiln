package claude

import (
	"os"
	"path/filepath"
	"testing"
)

// TestOwnStatusLine checks that the developer's own status line is found where Claude Code would take it from, and that
// kiln does not run it less often than they set. Nothing in a file of theirs may keep a session from starting.
func TestOwnStatusLine(t *testing.T) {
	const (
		user, shared, local = "user/settings.json", "tree/.claude/settings.json", "top/.claude/settings.local.json"
		mine                = `{"statusLine": {"type": "command", "command": "mine", "refreshInterval": 1}}`
		theirs              = `{"statusLine": {"type": "command", "command": "theirs", "refreshInterval": 60}}`
	)

	const five = `{"statusLine":{"type":"command","command":"kiln","refreshInterval":5}}`

	for _, c := range []struct {
		name          string
		files         map[string]string
		own, settings string
	}{
		{"none", nil, "", five},
		{"the user's", map[string]string{user: mine}, "mine",
			`{"statusLine":{"type":"command","command":"kiln","refreshInterval":1}}`},
		{"the project's", map[string]string{user: mine, shared: theirs}, "theirs", five},
		{"the local one of the main checkout", map[string]string{shared: theirs,
			local: `{"statusLine": {"command": "local"}}`}, "local", five},
		{"settings with nothing on it", map[string]string{user: theirs, shared: `{"model": "opus"}`}, "theirs", five},
		{"broken settings", map[string]string{user: theirs, shared: "{", local: `{"statusLine": 5}`}, "theirs", five},
	} {
		t.Run(c.name, func(t *testing.T) {
			dir := t.TempDir()
			t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(dir, "user"))

			for name, text := range c.files {
				file := filepath.Join(dir, name)
				if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
					t.Fatal(err)
				}

				if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}

			top, tree := filepath.Join(dir, "top"), filepath.Join(dir, "tree")
			if got := OwnStatusLine(top, tree); got != c.own {
				t.Errorf("their own line is %q, want %q", got, c.own)
			}

			if got := StatusLineSettings(top, tree, "kiln"); got != c.settings {
				t.Errorf("Claude Code gets\n%s, want\n%s", got, c.settings)
			}
		})
	}
}
