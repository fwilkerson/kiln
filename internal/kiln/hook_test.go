package kiln

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestHook checks which events of a session's tab end in an answer. Another Claude Code that the session runs there
// gives kiln events too. A command that never ends would keep the work from being judged, so kiln asks about it once.
func TestHook(t *testing.T) {
	t.Parallel()
	r, id := shop(t, Config{Gate: []string{"true"}}, "")
	commit(t, r.Tree(id), fixed)
	const server = `"background_tasks":[{"id":"b1","type":"shell","status":"running","description":"npm run dev"}]`
	for _, c := range []struct{ name, event, want string }{
		{"the session starts", `"SessionStart","session_id":"mine","source":"startup"`, ""},
		{"another one starts", `"SessionStart","session_id":"other","source":"startup"`, ""},
		{"the other one ends its turn", `"Stop","session_id":"other"`, ""},
		{"a server runs", `"Stop","session_id":"mine",` + server, "npm run dev"},
		{"it still runs", `"Stop","session_id":"mine",` + server, ""},
	} {
		var out bytes.Buffer
		if err := r.Hook(t.Context(), id, strings.NewReader(`{"hook_event_name":`+c.event+"}"), &out); err != nil {
			t.Fatal(err)
		}

		if got := out.String(); !strings.Contains(got, c.want) || c.want == "" && got != "" {
			t.Errorf("%s: kiln answers %q, want %q in it", c.name, got, c.want)
		}
	}

	b, err := r.read()
	if err != nil {
		t.Fatal(err)
	}

	if j := b.Jobs[id]; j.Session != "mine" || j.State != Working {
		t.Errorf("the job is %s, and its session is %q", j.State, j.Session)
	}
}

// TestHookNamesTheTab checks that the commands of a session know its tab. Without that, rex acts on a tab of the
// developer's.
func TestHookNamesTheTab(t *testing.T) {
	r, id := shop(t, Config{Gate: []string{"true"}}, "")
	env := filepath.Join(t.TempDir(), "env")
	t.Setenv("CLAUDE_ENV_FILE", env)
	t.Setenv("KILN_BLOCK", "block:7")
	event := strings.NewReader(`{"hook_event_name":"SessionStart","session_id":"mine","source":"startup"}`)
	if err := r.Hook(t.Context(), id, event, new(bytes.Buffer)); err != nil {
		t.Fatal(err)
	}

	if text, err := os.ReadFile(env); err != nil || string(text) != "export REX_BLOCK='block:7'\n" {
		t.Errorf("the session's commands run after %q (%v)", text, err)
	}
}
