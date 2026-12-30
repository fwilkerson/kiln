package kiln

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/fwilkerson/kiln/internal/await"
	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/claude/claudetest"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/job/jobtest"
	"github.com/fwilkerson/kiln/internal/landing/landingtest"
	"github.com/fwilkerson/kiln/internal/rex/rextest"
	"github.com/fwilkerson/kiln/internal/settings"
	"github.com/fwilkerson/kiln/plugin"
)

// TestALandingNeedsNoSession checks that a landing goes on, and its accept lasts, where a tab opens meanwhile and no
// session starts there.
func TestALandingNeedsNoSession(t *testing.T) {
	t.Parallel()
	r, id := repoWithJob(t)
	playRex(t, r, "")
	r.setenv("KILN_BLOCK", "block:7")

	err := r.book.Update(t.Context(), func(b *book.Book) error {
		jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) {
			j.Starts, j.Lands, j.Accepted = true, "its commit", new(job.Change)
		})

		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	if err := r.Hook(t.Context(), id, strings.NewReader(claudetest.Dies().String()), new(bytes.Buffer)); err != nil {
		t.Fatal(err)
	}

	if j, err := r.Job(id); err != nil || j.State != job.Working || j.Accepted == nil {
		t.Errorf("the job is %s, with the accept %v (%v), want it at work and still accepted", j.State, j.Accepted, err)
	}
}

// TestATrialSessionLeavesTheJobAlone checks that a job stays with its own session, whatever another Claude Code does that
// this one runs. That one gives kiln its events too, for the same job. The job's own goes on under another ID once it is
// cleared.
func TestATrialSessionLeavesTheJobAlone(t *testing.T) {
	t.Parallel()

	r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
	env := filepath.Join(t.TempDir(), "env")
	r.setenv(claude.EnvFile, env)
	r.setenv("KILN_BLOCK", "block:7")

	change(t, r, id, func(j *job.Facts) { j.Starts = true })
	hears(t, r, id, claudetest.Starts(claudetest.New).In("mine"))

	was, err := r.Job(id)
	if err != nil {
		t.Fatal(err)
	}

	r.setenv("KILN_BLOCK", "block:8")

	for _, from := range []string{claudetest.New, claudetest.Resumed, claudetest.Compacted, claudetest.Cleared} {
		for _, e := range []claudetest.Event{claudetest.Starts(from), claudetest.Prompted("Try it."), claudetest.Launches("a1"),
			claudetest.Stops("Tried."), claudetest.Clears(), claudetest.Closes()} {
			hears(t, r, id, e.In("trial"))
		}

		if j, err := r.Job(id); err != nil || !reflect.DeepEqual(j, was) {
			t.Errorf("after a trial that starts from %s, the job is\n%+v (%v), want\n%+v", from, j, err, was)
		}
	}

	if text, err := os.ReadFile(env); err != nil || strings.Contains(string(text), "block:8") {
		t.Errorf("the commands of a trial run after %q (%v), want them to keep their own tab", text, err)
	}

	hears(t, r, id, claudetest.Clears().In("mine"), claudetest.Starts(claudetest.Cleared).In("cleared"))
	commit(t, r.Tree(id), fixed)
	hears(t, r, id, claudetest.Stops("It is back.").In("cleared"))

	if j, err := r.Job(id); err != nil || j.State != job.Landed {
		t.Errorf("once its own session was cleared and did the work, the job is %s (%v), want it landed", j.State, err)
	}
}

// TestDoneHasNewWorkReviewed checks that what a session does after kiln done told it of a changed report needs a
// review, also where one saw work that the session has thrown away since.
func TestDoneHasNewWorkReviewed(t *testing.T) {
	t.Parallel()

	r, id := shop(t, settings.Config{Gate: []string{"true"}, Review: []settings.Review{"/code-review"}, Rounds: 5}, "")
	tree := r.Tree(id)

	commit(t, tree, fixed)
	hears(t, r, id, claudetest.Uses("code-review"))
	commit(t, r.Top, map[string]string{"bugs/gone.md": "# It is gone, and so is the menu\n"})
	mustGit(t, tree, "reset", "--quiet", "--hard", "main")

	if err := r.Done(t.Context(), id, "no bug"); err == nil || !strings.Contains(err.Error(), "have not read") {
		t.Fatalf("kiln done says %v, want it to have the session read the report", err)
	}

	commit(t, tree, map[string]string{"menu.go": "package shop\n", "bugs/gone.md": ""})

	if got := hears(t, r, id, claudetest.Stops("")); !strings.Contains(got, "/code-review") {
		t.Errorf("kiln answers %q, want it to ask for a review", got)
	}
}

// TestEarlyReportsStay checks that what a session reports while something of its own still runs is there as its work
// lands, though its last words are of something else. Words that it waits for an agent are no report.
func TestEarlyReportsStay(t *testing.T) {
	t.Parallel()

	r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")

	const whole = "It is back.\n\n- left: the menu"

	commit(t, r.Tree(id), fixed)
	hears(t, r, id, claudetest.Launches("a2"), claudetest.Stops("I wait for the agent."), claudetest.Stops(whole),
		claudetest.BackgroundEnded("a2", claudetest.Completed),
		claudetest.Stops("It is back, and a server runs.").Running("b1", "npm run dev"),
		claudetest.Stops("I stopped the server."))

	j, err := r.Job(id)
	if want := []string{whole, "It is back, and a server runs.", "I stopped the server."}; err != nil ||
		!slices.Equal(j.Reports, want) {
		t.Errorf("the job is %s, and has the reports %q (%v), want %q", j.State, j.Reports, err, want)
	}
}

// TestHook checks which events of a session's tab end in an answer. A command that never ends would keep the work from
// being judged, so kiln asks about it once.
func TestHook(t *testing.T) {
	t.Parallel()
	r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
	change(t, r, id, func(j *job.Facts) { j.Starts = true })
	commit(t, r.Tree(id), fixed)

	server := claudetest.Stops("").In("mine").Running("b1", "npm run dev")
	for _, c := range []struct {
		name  string
		event claudetest.Event
		want  string
	}{
		{"the session starts", claudetest.Starts(claudetest.New).In("mine"), ""},
		{"a server runs", server, "npm run dev"},
		{"it still runs", server, ""},
	} {
		if got := hears(t, r, id, c.event); !strings.Contains(got, c.want) || c.want == "" && got != "" {
			t.Errorf("%s: kiln answers %q, want %q in it", c.name, got, c.want)
		}
	}

	b, err := r.book.Read()
	if err != nil {
		t.Fatal(err)
	}

	if j := jobIn(t, b, id).Facts(); j.Session != "mine" || j.State != job.Working {
		t.Errorf("the job is %s, and its session is %q", j.State, j.Session)
	}
}

// TestHookHasNewWorkReviewed checks that work which a session is asked for after its review lands only once a review
// has seen it, and that all else goes on without another.
func TestHookHasNewWorkReviewed(t *testing.T) {
	t.Parallel()

	type session struct {
		tree, main string
		hears      func(events ...claudetest.Event) (answer string)
	}

	stop, asked, reviewed := claudetest.Stops(""), claudetest.Prompted("Add a menu."), claudetest.Uses("code-review")
	menu := map[string]string{"menu.go": "package shop\n"}
	spec := settings.Specs + "/checkout.md"
	changes := func(t *testing.T, s session) {
		commit(t, s.main, map[string]string{spec: "# Checkout, with a menu\n"})

		if got := s.hears(stop); !strings.Contains(got, spec) {
			t.Fatalf("kiln answers %q, want it to have the session read %s", got, spec)
		}

		mustGit(t, s.tree, "rebase", "--quiet", "main")
	}

	// The session puts its work on the changed spec by itself, before kiln has it read that.
	rebases := func(t *testing.T, s session) {
		commit(t, s.main, map[string]string{spec: "# Checkout, with a menu\n"})
		mustGit(t, s.tree, "rebase", "--quiet", "main")
	}
	cart := map[string]string{"cart.go": "package shop\n"}

	for name, c := range map[string]struct {
		does func(t *testing.T, s session)
		owes bool
	}{
		"what the developer answers": {func(t *testing.T, s session) {
			s.hears(claudetest.Answered("Small", "Yes, add a menu"))
			commit(t, s.tree, menu)
		}, true},
		"an answer that asks for nothing": {func(_ *testing.T, s session) { s.hears(claudetest.Answered("No")) }, false},
		"a repair for which kiln's own words became an answer": {func(t *testing.T, s session) {
			s.hears(claudetest.Answered(voice + "the gate failed"))
			commit(t, s.tree, menu)
		}, false},
		"what they ask for after a review of the same work": {func(t *testing.T, s session) {
			s.hears(asked, reviewed)
			commit(t, s.tree, menu)
		}, true},
		"what they ask for after such a review in the background": {func(t *testing.T, s session) {
			s.hears(asked, claudetest.LaunchesSkill("code-review", "a1"),
				claudetest.BackgroundEnded("a1", claudetest.Completed))
			commit(t, s.tree, menu)
		}, true},
		"a fix, where an answer came just before the review of new work": {func(t *testing.T, s session) {
			s.hears(asked)
			commit(t, s.tree, cart)
			s.hears(claudetest.Answered("No"), reviewed)
			commit(t, s.tree, menu)
		}, false},
		"what is new in a spec, after a review that came before the session got it": {func(t *testing.T, s session) {
			commit(t, s.main, map[string]string{spec: "# Checkout, with a menu\n"})
			s.hears(stop, reviewed)
			mustGit(t, s.tree, "rebase", "--quiet", "main")
			commit(t, s.tree, menu)
		}, true},
		"what is new in a spec that the session found by itself": {func(t *testing.T, s session) {
			rebases(t, s)
			commit(t, s.tree, menu)
		}, true},
		"the same, after a review that came before it": {func(t *testing.T, s session) {
			rebases(t, s)
			s.hears(reviewed)
			commit(t, s.tree, menu)
		}, true},
		"the same, before the developer says something": {func(t *testing.T, s session) {
			rebases(t, s)
			commit(t, s.tree, menu)
			s.hears(asked)
		}, true},
		"the same, with its review": {func(t *testing.T, s session) {
			rebases(t, s)
			commit(t, s.tree, menu)
			s.hears(reviewed)
			commit(t, s.tree, cart)
		}, false},
		"a fix, and a spec found with nothing new to build": {func(t *testing.T, s session) {
			commit(t, s.tree, menu)
			rebases(t, s)
		}, false},
		"what the developer asks for": {func(t *testing.T, s session) {
			s.hears(asked)
			commit(t, s.tree, menu)
		}, true},
		"what they ask for before they say more": {func(t *testing.T, s session) {
			s.hears(asked)
			commit(t, s.tree, menu)
			s.hears(asked)
		}, true},
		"what they ask for while the review runs": {func(t *testing.T, s session) {
			s.hears(claudetest.LaunchesSkill("code-review", "a1"), asked)
			commit(t, s.tree, menu)
			s.hears(claudetest.BackgroundEnded("a1", claudetest.Completed))
		}, true},
		"what they ask for while the branch has another name": {func(t *testing.T, s session) {
			mustGit(t, s.tree, "branch", "--move", "menu")
			s.hears(asked)
			commit(t, s.tree, menu)
			mustGit(t, s.tree, "branch", "--move", "kiln/bugs-gone")
		}, true},
		"what is new in the spec": {func(t *testing.T, s session) {
			changes(t, s)
			commit(t, s.tree, menu)
		}, true},
		"a spec with nothing new to build": {changes, false},
		"a settled report that only reads better": {func(t *testing.T, s session) {
			commit(t, s.main, map[string]string{"bugs/gone.md": "# It is gone\n"})

			if got := s.hears(stop); !strings.Contains(got, "bugs/gone.md") {
				t.Fatalf("kiln answers %q, want it to have the session read the report", got)
			}

			mustGit(t, s.tree, "reset", "--quiet", "--hard", "main")
			commit(t, s.tree, fixed)
		}, false},
		"a fix of what the review found": {func(t *testing.T, s session) { commit(t, s.tree, menu) }, false},
		"an answer":                      {func(_ *testing.T, s session) { s.hears(asked) }, false},
		"the same work on a newer main": {func(t *testing.T, s session) {
			s.hears(asked)
			commit(t, s.main, map[string]string{"pay.go": "package shop\n"})
			mustGit(t, s.tree, "rebase", "--quiet", "main")
		}, false},
		"a repair after an answer": {func(t *testing.T, s session) {
			s.hears(asked)
			commit(t, s.main, menu)
			put(t, s.main, "fails", "")

			if got := s.hears(stop); !claudetest.GoesOn(got) {
				t.Fatalf("kiln answers %q, want the gate to fail", got)
			}

			mustGit(t, s.main, "clean", "--quiet", "--force", "fails")
			commit(t, s.tree, map[string]string{"page.go": "package shop // repaired\n"})
		}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, id := shop(t, settings.Config{}, "")
			config(t, r, settings.Config{Gate: []string{"! test -e '" + r.Top + "/fails'"}, Review: []settings.Review{"/code-review"}, Rounds: 5})
			commit(t, r.Top, map[string]string{spec: "# Checkout\n"})
			landingtest.AssignSpec(t, r.Top, spec)

			s := session{tree: r.Tree(id), main: r.Top, hears: func(events ...claudetest.Event) string {
				return hears(t, r, id, events...)
			}}

			commit(t, s.tree, fixed)
			s.hears(reviewed)
			c.does(t, s)

			got := s.hears(stop)
			if owes := claudetest.GoesOn(got) && strings.Contains(got, "/code-review"); owes != c.owes {
				t.Fatalf("kiln answers %q, want it to ask for a review: %t", got, c.owes)
			}

			if c.owes {
				put(t, s.tree, "late.go", "package shop\n")

				if got := s.hears(claudetest.Tries("code-review")); !strings.Contains(got, "late.go") {
					t.Errorf("kiln answers %q, want no review before all is committed", got)
				}

				mustGit(t, s.tree, "clean", "--quiet", "--force")
				got = s.hears(claudetest.Tries("code-review"), reviewed, stop)
			}

			if strings.Contains(got, "have not read") {
				s.hears(stop) // with nothing more to build
			}

			if j, err := r.Job(id); err != nil || j.State != job.Landed {
				t.Errorf("the job is %s: %s (%v), want it landed", j.State, j.Note, err)
			}
		})
	}
}

// TestHookLeavesTheReportToTheSession checks that kiln says why work waits, and not what the session just said in the
// same tab. The board still shows both.
func TestHookLeavesTheReportToTheSession(t *testing.T) {
	t.Parallel()

	r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
	if err := r.book.Update(t.Context(), func(b *book.Book) error {
		jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) { j.Spec = true })
		return nil
	}); err != nil {
		t.Fatal(err)
	}

	commit(t, r.Tree(id), fixed)
	commit(t, r.Tree(id), map[string]string{".claude/settings.json": "{}\n"})

	got := hears(t, r, id, claudetest.Stops(said))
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

	ctx, cancel := await.Context(t)
	defer cancel()

	err = r.Accept(ctx, j)
	if err == nil || !strings.Contains(err.Error(), "page.go") || strings.Contains(err.Error(), said) {
		t.Errorf("the accept fails with %v, want only that page.go is in the way", err)
	}
}

// TestHookNamesTheTab checks that the commands of a session know its tab. Without that, rex acts on a tab of the
// developer's.
func TestHookNamesTheTab(t *testing.T) {
	t.Parallel()
	r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
	change(t, r, id, func(j *job.Facts) { j.Starts = true })

	env := filepath.Join(t.TempDir(), "env")
	r.setenv(claude.EnvFile, env)
	r.setenv("KILN_BLOCK", "block:7")

	hears(t, r, id, claudetest.Starts(claudetest.New).In("mine"))

	if text, err := os.ReadFile(env); err != nil || string(text) != "export REX_BLOCK='block:7'\n" {
		t.Errorf("the session's commands run after %q (%v)", text, err)
	}
}

// TestHookRefusesAnEarlyReview checks that a session hears why the review that it owes cannot start yet, before it
// spends one that would miss its work. Any other skill, and a review that it does not owe, start at once.
func TestHookRefusesAnEarlyReview(t *testing.T) {
	t.Parallel()

	project := settings.Config{Gate: []string{"true"}, Review: []settings.Review{"/code-review medium"}}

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
			mustGit(t, tree, "switch", "--quiet", "-c", "fix")
			fix(t, tree)
		}, "git checkout -B kiln/bugs-gone"},
		{"committed work", "", "code-review", fix, ""},
		{"another skill", "", "simplify", func(*testing.T, string) {}, ""},
		{"no review owed", "review: false\n", "code-review", func(*testing.T, string) {}, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r, id := shop(t, project, c.keys)
			c.work(t, r.Tree(id))

			got := hears(t, r, id, claudetest.Tries(c.skill))
			if c.want == "" && got != "" {
				t.Errorf("kiln answers %q, want the skill to start", got)
			}

			denied := claudetest.Refused(got)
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

	stop, skill := claudetest.Stops(""), claudetest.Uses("code-review")
	review := claudetest.LaunchesSkill("code-review", "a1")

	agent, more, flow := claudetest.Launches("a2"), claudetest.Resumes("a2"), claudetest.LaunchesFlow("w3")
	ended := claudetest.BackgroundEnded
	for _, c := range []struct {
		name   string
		events []claudetest.Event
		lands  bool
		tells  bool // whether the session is told that it owes a review
	}{
		{"a review here", []claudetest.Event{skill, stop}, true, false},
		{"another skill", []claudetest.Event{claudetest.Uses("simplify"), stop}, false, true},
		{"a review that the session has not heard from", []claudetest.Event{review, stop}, false, false},
		{"one that it has", []claudetest.Event{review, stop, ended("a1", claudetest.Completed), stop}, true, false},
		{"one that was stopped", []claudetest.Event{review, ended("a1", claudetest.Killed), stop}, false, true},
		{"one that a closed tab ended", []claudetest.Event{review, claudetest.Starts(claudetest.Resumed), stop}, false, true},
		{"one that goes on as the session is compacted", []claudetest.Event{review, claudetest.Starts(claudetest.Compacted), stop},
			false, false},
		{"one that an agent of the session ran", []claudetest.Event{skill.By("a4"), stop}, false, true},
		{"an agent", []claudetest.Event{skill, agent, stop}, false, false},
		{"an agent of an agent", []claudetest.Event{skill, agent.By("a4"), stop}, true, false},
		{"an agent that is done", []claudetest.Event{skill, agent, ended("a2", claudetest.Completed), stop}, true, false},
		{"an agent that goes on once more", []claudetest.Event{skill, agent, ended("a2", claudetest.Completed), more, stop}, false, false},
		{"a workflow beside an agent that is done", []claudetest.Event{skill, agent, flow, ended("a2", claudetest.Completed), stop}, false,
			false},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r, id := shop(t, settings.Config{Gate: []string{"true"}, Review: []settings.Review{"/code-review"}}, "")
			commit(t, r.Tree(id), fixed)

			got := hears(t, r, id, c.events...)

			j, err := r.Job(id)
			if err != nil {
				t.Fatal(err)
			}

			if lands := j.State == job.Landed; lands != c.lands || !lands && j.State != job.Working {
				t.Errorf("the job is %s, want it to land: %t", j.State, c.lands)
			}

			if tells := claudetest.GoesOn(got); tells != c.tells {
				t.Errorf("kiln answers %q, want it to ask for the review: %t", got, c.tells)
			}
		})
	}
}

// TestMain is kiln where kiln has itself started, since here that is this test. It ticks as launchd has it do, lands
// what the developer accepted, starts jobs whose turn has come, and ends at once where it would close a tab later.
func TestMain(m *testing.M) {
	switch {
	case len(os.Args) == 2 && os.Args[1] == "tick":
		r, err := Open(context.Background(), ".")
		if err == nil {
			err = r.Tick(context.Background())
			r.AwaitDetached()
		}

		if err != nil {
			fmt.Println(err)
		}

		return
	case len(os.Args) > 1 && os.Args[1] == "tick":
		return
	case len(os.Args) == 2 && os.Args[1] == "hook":
		r, err := Open(context.Background(), os.Getenv("KILN_REPO"))
		if err == nil {
			err = r.HookCoordinator(context.Background(), os.Stdin, os.Stdout, inBrief)
		}

		if err != nil {
			fmt.Println(err)
		}

		return
	case len(os.Args) == 3 && os.Args[1] == "drop":
		r, err := Open(context.Background(), ".")
		if err == nil {
			var j job.Facts
			if j, err = r.Job(os.Args[2]); err == nil {
				err = r.Drop(context.Background(), j)
			}
		}

		if err != nil {
			fmt.Println(err)
		}

		return
	case len(os.Args) == 3 && (os.Args[1] == "land" || os.Args[1] == "start"):
		r, err := Open(context.Background(), ".")
		if err == nil && os.Args[1] == "land" {
			err = r.Land(context.Background(), os.Args[2])
		} else if err == nil {
			err = r.StartQueued(context.Background(), os.Args[2])
		}

		r.AwaitDetached()

		if err != nil {
			fmt.Println(err)
		}

		return
	}

	// The tests may run in the tab of a job, and a kiln closes the tab that it takes for its job's.
	if err := os.Unsetenv("KILN_BLOCK"); err != nil {
		panic(err)
	}

	os.Exit(rextest.WithoutRex(m.Run))
}

// TestOnlyItsOwnSessionEndsAJob checks that kiln done from another session, or from none, leaves the job alone, and that
// it ends the job for its own session, also once that was cleared.
func TestOnlyItsOwnSessionEndsAJob(t *testing.T) {
	t.Parallel()

	r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
	change(t, r, id, func(j *job.Facts) { j.Starts = true })
	hears(t, r, id, claudetest.Starts(claudetest.New).In("first"), claudetest.Clears().In("first"),
		claudetest.Starts(claudetest.Cleared).In("cleared"))

	was, err := r.Job(id)
	if err != nil {
		t.Fatal(err)
	}

	for _, session := range []string{"trial", ""} {
		r.setenv(claude.SessionID, session)

		if err := r.Done(t.Context(), id, "tried"); err == nil || !strings.Contains(err.Error(), "own session") {
			t.Errorf("to session %q, kiln done says %v, want why it did nothing", session, err)
		}

		if j, err := r.Job(id); err != nil || !reflect.DeepEqual(j, was) {
			t.Fatalf("after kiln done in session %q, the job is\n%+v (%v), want\n%+v", session, j, err, was)
		}
	}

	r.setenv(claude.SessionID, "cleared")

	if err := r.Done(t.Context(), id, "no bug"); err != nil {
		t.Fatal(err)
	}

	if j, err := r.Job(id); err != nil || j.State != job.Done {
		t.Errorf("after kiln done in its own session, the job is %s (%v), want it done", j.State, err)
	}
}

// TestReviewMissesLaterCommits checks that kiln tells of a commit which the session made while a review already ran.
func TestReviewMissesLaterCommits(t *testing.T) {
	t.Parallel()

	r, id := shop(t, settings.Config{Gate: []string{"true"}, Review: []settings.Review{"/code-review low"}}, "")
	commit(t, r.Tree(id), fixed)
	hears(t, r, id, claudetest.Tries("code-review", "low", "main...HEAD"))
	commit(t, r.Tree(id), map[string]string{"menu.go": "package shop\n"})
	hears(t, r, id, claudetest.RunsSkill("code-review"), claudetest.Stops("It is back."))

	j, err := r.Job(id)
	if want := []job.RanReview{{Review: "code-review low", Later: 1}}; err != nil || j.Saw == nil || !slices.Equal(j.Saw.Reviews, want) {
		t.Errorf("the job is %s, and kiln saw %+v (%v), want the reviews %+v", j.State, j.Saw, err, want)
	}
}

// TestReviewOfAChangedReportCounts checks that a session which built what is new in its report, and had that reviewed,
// owes no other review once it deletes the report.
func TestReviewOfAChangedReportCounts(t *testing.T) {
	t.Parallel()

	r, id := shop(t, settings.Config{Gate: []string{"true"}, Review: []settings.Review{"/code-review"}, Rounds: 5}, "")
	tree := r.Tree(id)
	stop := claudetest.Stops("")

	commit(t, tree, map[string]string{"cart.go": "package shop\n"})
	hears(t, r, id, claudetest.Uses("code-review"))
	commit(t, r.Top, map[string]string{"bugs/gone.md": "# It is gone, and so is the menu\n"})
	mustGit(t, tree, "rebase", "--quiet", "main")
	commit(t, tree, map[string]string{"menu.go": "package shop\n"})
	hears(t, r, id, claudetest.Uses("code-review"))
	commit(t, tree, map[string]string{"bugs/gone.md": ""})

	if got := hears(t, r, id, stop); !strings.Contains(got, "have not read") {
		t.Errorf("kiln answers %q, want it to have the session read the report", got)
	}

	hears(t, r, id, stop)

	if j, err := r.Job(id); err != nil || j.State != job.Landed {
		t.Errorf("the job is %s: %s (%v), want it landed", j.State, j.Note, err)
	}
}

// TestWordsCountWhereGitFails checks that a person's words call off a landing also where the session's work shares
// nothing with main, so that git cannot compare the two.
func TestWordsCountWhereGitFails(t *testing.T) {
	t.Parallel()

	r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
	mustGit(t, r.Tree(id), "checkout", "--quiet", "--orphan", "alone")
	mustGit(t, r.Tree(id), "commit", "--quiet", "-m", "chore: start over")

	err := r.book.Update(t.Context(), func(b *book.Book) error {
		jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) { j.Lands = "its commit" })
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	stops := strings.NewReader(claudetest.Prompted("Do not land this.").String())
	if err := r.Hook(t.Context(), id, stops, new(bytes.Buffer)); err == nil {
		t.Error("nobody hears that git failed")
	}

	if j, err := r.Job(id); err != nil || j.Landing() {
		t.Errorf("the work goes on landing (%v)", err)
	}
}

// hears gives kiln some events of the session of a job, as Claude Code does, and returns the answer to the last. kiln
// gets none that the hooks of its plugin do not ask for.
func hears(t *testing.T, r *Repo, id string, events ...claudetest.Event) (answer string) {
	t.Helper()

	var out bytes.Buffer
	for _, event := range events {
		out.Reset()

		if !hooked(t, event) {
			continue
		}

		if err := r.Hook(t.Context(), id, strings.NewReader(event.String()), &out); err != nil {
			t.Fatal(err)
		}
	}

	return out.String()
}

// hooked is whether the hooks of kiln's plugin ask Claude Code for an event.
func hooked(t *testing.T, e claudetest.Event) bool {
	t.Helper()

	text, err := plugin.Files.ReadFile("hooks/hooks.json")
	if err != nil {
		t.Fatal(err)
	}

	var asks struct {
		Hooks map[string][]struct {
			Matcher string `json:"matcher"`
		} `json:"hooks"`
	}
	if err := json.Unmarshal(text, &asks); err != nil {
		t.Fatal(err)
	}

	tool, _ := e["tool_name"].(string)
	for _, h := range asks.Hooks[e["hook_event_name"].(string)] {
		if h.Matcher == "" || slices.Contains(strings.Split(h.Matcher, "|"), tool) {
			return true
		}
	}

	return false
}
