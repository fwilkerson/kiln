package claude

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fwilkerson/kiln/internal/fixture"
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
				fixture.Write(t, file, text)
			}

			top, tree := filepath.Join(dir, "top"), filepath.Join(dir, "tree")
			if got := OwnStatusLine(top, tree); got != c.own {
				t.Errorf("their own line is %q, want %q", got, c.own)
			}

			if got := Settings(top, tree, "kiln", nil, ""); got != c.settings {
				t.Errorf("Claude Code gets\n%s, want\n%s", got, c.settings)
			}
		})
	}
}

// TestSettingsRefuse checks that the hook which answers for the developer refuses, in the words that it was given.
// Claude Code would ask them where it cannot read the answer. Where they switched to a mode that asks, it says nothing.
func TestSettingsRefuse(t *testing.T) {
	t.Parallel()

	const why = "It's \"no\", 100%.\nGo on \\ without `it` or $HOME."

	var passed flagSettings
	if err := json.Unmarshal([]byte(Settings(t.TempDir(), t.TempDir(), "kiln", nil, why)), &passed); err != nil {
		t.Fatal(err)
	}

	answers := func(mode string) []byte {
		hook := exec.CommandContext(t.Context(), "sh", "-c", passed.Hooks[permissionRequest][0].Hooks[0].Command)
		hook.Stdin = strings.NewReader(`{"permission_mode":"` + mode + `","tool_name":"Bash"}`)

		out, err := hook.Output()
		if err != nil {
			t.Fatal(err)
		}

		return out
	}

	if out := answers("default"); len(out) > 0 {
		t.Errorf("in manual mode, the hook answers %s, want it to leave that to the developer", out)
	}

	out := answers("auto")

	var got permissionReply
	if err := json.Unmarshal(out, &got); err != nil || got.Output.Name != permissionRequest ||
		got.Output.Decision.Behavior != "deny" || got.Output.Decision.Message != why {
		t.Errorf("the hook answers %s (%v), want it to deny with %q", out, err, why)
	}
}
