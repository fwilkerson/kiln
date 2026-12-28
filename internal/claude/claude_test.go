package claude

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// TestASessionTellsItsCost checks that Claude Code gets the settings by which it tells kiln what a session costs.
func TestASessionTellsItsCost(t *testing.T) {
	t.Parallel()

	const settings = `{"statusLine": {"command": "a b"}}`

	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "claude"), []byte("#!/bin/sh\nprintf '%s\\n' \"$@\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	tab := exec.CommandContext(t.Context(), "sh", "-c", InTab(Session))
	tab.Env = []string{"PATH=" + dir + ":/usr/bin:/bin", "KILN=" + dir + "/kiln", "KILN_SETTINGS=" + settings}

	out, err := tab.Output()
	if err != nil || !strings.Contains(string(out), "\n--settings\n"+settings+"\n") {
		t.Errorf("Claude Code gets %q (%v), want --settings with %s", out, err, settings)
	}
}

// TestInTab checks what a session gets of its tab. By REX_BLOCK, it would rename the developer's Rex session. By the
// token, Rex would go on with it after a restart by itself, without all that kiln sets up here.
func TestInTab(t *testing.T) {
	t.Parallel()

	tab := exec.CommandContext(t.Context(), "sh", "-c", InTab("env"))
	tab.Env = []string{"PATH=/usr/bin:/bin", "KILN=/opt/kiln", "KILN_JOB=a", "REX_BLOCK=block:7", "OSC7577_TOKEN=secret"}

	out, err := tab.Output()
	if err != nil {
		t.Fatal(err)
	}

	got := strings.Split(string(out), "\n")
	for _, want := range []string{"KILN_BLOCK=block:7", "PATH=/opt:/usr/bin:/bin",
		"CLAUDE_CODE_ENABLE_PROMPT_SUGGESTION=false", "CLAUDE_CODE_SESSIONEND_HOOKS_TIMEOUT_MS=10000"} {
		if !slices.Contains(got, want) {
			t.Errorf("the session gets %q, want %s among it", got, want)
		}
	}

	for _, v := range got {
		if strings.HasPrefix(v, "REX_BLOCK=") || strings.HasPrefix(v, "OSC7577_TOKEN=") {
			t.Errorf("the session gets %s", v)
		}
	}
}
