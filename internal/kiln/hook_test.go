package kiln

import (
	"bytes"
	"context"
	"fmt"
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

// TestHookLeavesTheReportToTheSession checks that kiln says why work waits, and not what the session just said in the
// same tab. The board still shows both.
func TestHookLeavesTheReportToTheSession(t *testing.T) {
	t.Parallel()
	r, id := shop(t, Config{Gate: []string{"true"}}, "")
	if err := r.update(t.Context(), func(b *book) error { b.Jobs[id].Spec = true; return nil }); err != nil {
		t.Fatal(err)
	}

	commit(t, r.Tree(id), fixed)
	commit(t, r.Tree(id), map[string]string{".claude/settings.json": "{}\n"})
	var out bytes.Buffer
	event := `{"hook_event_name":"Stop","last_assistant_message":"` + said + `"}`
	if err := r.Hook(t.Context(), id, strings.NewReader(event), &out); err != nil {
		t.Fatal(err)
	}

	got := out.String()
	if !strings.Contains(got, "kiln accept "+id) || !strings.Contains(got, ".claude/settings.json") {
		t.Errorf("kiln answers %q, want why the work waits and how it lands", got)
	}

	if strings.Contains(got, said) {
		t.Errorf("kiln answers %q, which repeats the session", got)
	}

	j, err := r.Job(id)
	if err != nil {
		t.Fatal(err)
	}

	if text := j.Report(); !strings.Contains(text, ".claude/settings.json") || !strings.Contains(text, said) {
		t.Errorf("the job reports %q, want why it waits and what its session said", text)
	}

	put(t, r.Top, "page.go", "package mine\n")
	err = r.Accept(t.Context(), j)
	if err == nil || !strings.Contains(err.Error(), "page.go") || strings.Contains(err.Error(), said) {
		t.Errorf("the accept fails with %v, want only that page.go is in the way", err)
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

// TestHookRefusesAnEarlyReview checks that a session hears why the review that it owes cannot start yet, before it
// spends one that would miss its work. Any other skill, and a review that it does not owe, start at once.
func TestHookRefusesAnEarlyReview(t *testing.T) {
	t.Parallel()
	settings := Config{Gate: []string{"true"}, Review: "/code-review medium"}
	fix := func(t *testing.T, tree string) { commit(t, tree, fixed) }
	for _, c := range []struct {
		name, keys, skill string
		work              func(t *testing.T, tree string)
		want              string
	}{
		{"no commit", "", "code-review", func(*testing.T, string) {}, "no commit"},
		{"a commit that was refused", "", "code-review", func(t *testing.T, tree string) {
			fix(t, tree)
			put(t, tree, "notes.txt", "to do\n")
		}, "notes.txt"},
		{"work on another branch", "", "code-review", func(t *testing.T, tree string) {
			run(t, tree, "switch", "--quiet", "-c", "fix")
			fix(t, tree)
		}, "git checkout -B kiln/bugs-gone"},
		{"committed work", "", "code-review", fix, ""},
		{"another skill", "", "simplify", func(*testing.T, string) {}, ""},
		{"no review owed", "review: false\n", "code-review", func(*testing.T, string) {}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r, id := shop(t, settings, c.keys)
			c.work(t, r.Tree(id))
			var out bytes.Buffer
			event := `{"hook_event_name":"PreToolUse","tool_name":"Skill","tool_input":{"skill":"` + c.skill + `"}}`
			if err := r.Hook(t.Context(), id, strings.NewReader(event), &out); err != nil {
				t.Fatal(err)
			}

			got := out.String()
			if c.want == "" && got != "" {
				t.Errorf("kiln answers %q, want the skill to start", got)
			}

			denied := strings.Contains(got, `"permissionDecision":"deny"`)
			if c.want != "" && (!denied || !strings.Contains(got, c.want)) {
				t.Errorf("kiln answers %q, want a refusal with %q in it", got, c.want)
			}
		})
	}
}

// TestHookWaitsUntilTheSessionHears checks that work is judged only once its session has heard from each agent and
// workflow that it started. A review counts only once the session has what it found. Claude Code no longer names an
// agent that ended, also where the session has yet to hear so.
func TestHookWaitsUntilTheSessionHears(t *testing.T) {
	t.Parallel()
	const (
		stop   = `"Stop"`
		skill  = `"PostToolUse","tool_name":"Skill","tool_input":{"skill":"code-review"}`
		review = skill + `,"tool_response":{"status":"forked","background":true,"agentId":"a1"}`
		agent  = `"PostToolUse","tool_name":"Agent","tool_response":{"status":"async_launched","agentId":"a2"}`
		more   = `"PostToolUse","tool_name":"SendMessage","tool_response":{"success":true,"resumedAgentId":"a2"}`
		flow   = `"PostToolUse","tool_name":"Workflow","tool_response":{"status":"async_launched","taskId":"w3"}`
	)
	ended := func(id, status string) string {
		return `"UserPromptSubmit","prompt":"<task-notification>\n<task-id>` + id + `</task-id>\n<status>` + status +
			`</status>\n<result>Two <status>completed</status> tasks.</result>\n</task-notification>"`
	}

	for _, c := range []struct {
		name   string
		events []string
		lands  bool
		tells  bool // whether the session is told that it owes a review
	}{
		{"a review here", []string{skill, stop}, true, false},
		{"another skill", []string{strings.Replace(skill, "code-review", "simplify", 1), stop}, false, true},
		{"a review that the session has not heard from", []string{review, stop}, false, false},
		{"one that it has", []string{review, stop, ended("a1", "completed"), stop}, true, false},
		{"one that was stopped", []string{review, ended("a1", "killed"), stop}, false, true},
		{"one that a closed tab ended", []string{review, `"SessionStart","source":"resume"`, stop}, false, true},
		{"one that goes on as the session is compacted", []string{review, `"SessionStart","source":"compact"`, stop},
			false, false},
		{"one that an agent of the session ran", []string{skill + `,"agent_id":"a4"`, stop}, false, true},
		{"an agent", []string{skill, agent, stop}, false, false},
		{"an agent of an agent", []string{skill, agent + `,"agent_id":"a4"`, stop}, true, false},
		{"an agent that is done", []string{skill, agent, ended("a2", "completed"), stop}, true, false},
		{"an agent that goes on once more", []string{skill, agent, ended("a2", "completed"), more, stop}, false, false},
		{"a workflow beside an agent that is done", []string{skill, agent, flow, ended("a2", "completed"), stop}, false,
			false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r, id := shop(t, Config{Gate: []string{"true"}, Review: "/code-review"}, "")
			commit(t, r.Tree(id), fixed)
			var out bytes.Buffer
			for _, event := range c.events {
				out.Reset()
				in := strings.NewReader(`{"hook_event_name":` + event + "}")
				if err := r.Hook(t.Context(), id, in, &out); err != nil {
					t.Fatal(err)
				}
			}

			j, err := r.Job(id)
			if err != nil {
				t.Fatal(err)
			}

			if lands := j.State == Landed; lands != c.lands || !lands && j.State != Working {
				t.Errorf("the job is %s, want it to land: %t", j.State, c.lands)
			}

			if tells := strings.Contains(out.String(), `"decision":"block"`); tells != c.tells {
				t.Errorf("kiln answers %q, want it to ask for the review: %t", out.String(), c.tells)
			}
		})
	}
}

// TestMain is kiln where kiln has itself started, since here that is this test. It ticks as launchd has it do, lands
// what the developer accepted, and ends at once where it would close a tab later.
func TestMain(m *testing.M) {
	switch {
	case len(os.Args) == 2 && os.Args[1] == "tick":
		r, err := Open(context.Background(), ".")
		if err == nil {
			err = r.Tick(context.Background())
		}

		if err != nil {
			fmt.Println(err)
		}

		return
	case len(os.Args) > 1 && os.Args[1] == "tick":
		return
	case len(os.Args) == 3 && os.Args[1] == "land":
		r, err := Open(context.Background(), ".")
		if err == nil {
			err = r.Land(context.Background(), os.Args[2])
		}

		if err != nil {
			fmt.Println(err)
		}

		return
	}

	os.Exit(m.Run())
}
