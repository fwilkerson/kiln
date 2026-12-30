package board

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/claude/claudetest"
	"github.com/fwilkerson/kiln/internal/cost"
	"github.com/fwilkerson/kiln/internal/fixture"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/kiln"
)

// TestCostIsShown checks that each place which tells of a job says what it cost, and what it ran with where there is
// room. A cost that is not known is no $0.
func TestCostIsShown(t *testing.T) {
	t.Parallel()

	const ran = "$3.40 with claude-opus-5-6 at high"

	run := cost.Run{Model: "claude-opus-5-6", Effort: "high"}
	m := newModel(t.Context(), nil)

	for _, usd := range []float64{3.4, 0} {
		j := kiln.JobNow{ID: "a", State: job.Working, USD: usd, Run: run}
		e := book.Event{What: string(job.Landed), Job: "a", Reports: []string{"It is there."}, JobTotalUSD: usd, Run: run}

		var status strings.Builder
		Print(&status, kiln.Now{Jobs: []kiln.JobNow{j}})

		for place, c := range map[string]struct{ text, want string }{
			"the row of a job at work":    {ansi.Strip(m.row(row{job: &j}, 80)), " $3.40"},
			"the row of one that is over": {ansi.Strip(m.row(row{event: &e}, 80)), " $3.40"},
			"kiln status":                 {status.String(), "at work, " + ran},
			"kiln wait":                   {Text(e), "kiln saw: $3.40"},
		} {
			if usd > 0 && !strings.Contains(c.text, c.want) || usd == 0 && strings.Contains(c.text, "$") {
				t.Errorf("at $%v, %s says %q, want %q in it only where the cost is known", usd, place, c.text, c.want)
			}
		}
	}
}

// TestStatusListsSessionsThatAreNoJob checks that a session which the developer started is listed while it asks or
// works, and the coordinator at any time. It may do so in the main checkout or in any worktree. Nothing else in Rex is
// listed. A script stands in for rex.
func TestStatusListsSessionsThatAreNoJob(t *testing.T) {
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	shop, tree, other := filepath.Join(dir, "shop"), filepath.Join(dir, "tree"), filepath.Join(dir, "other")
	for _, args := range [][]string{
		{"init", "-q", "-b", "main", shop},
		{"-C", shop, "-c", "user.name=a", "-c", "user.email=a@b", "commit", "-q", "--allow-empty", "-m", "first"},
		{"-C", shop, "worktree", "add", "-q", tree},
		{"init", "-q", other},
	} {
		cmd := exec.CommandContext(t.Context(), "git", args...)
		// A commit hook runs the tests with GIT_DIR set, and git would then change the repository of the commit.
		cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "GIT_") })
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v: %s", args, err, out)
		}
	}

	const app = `"app":"` + claude.App + `"`

	tabs := []string{
		`{"block":"block:1","title":"Round a discount","dir":"` + shop + `","records":[{"state":"blocked",` +
			`"kind":"question","msg":"` + claudetest.AskingStatus("Half up? (Yes · No)") + `",` + app + `}]}`,
		`{"block":"block:2","title":"` + claude.Untitled + `","window":"window:0a10febea7","label":"Window 10febea7",` +
			`"session":"cart","dir":"` + tree + `","records":[{"state":"idle",` + app + `},` +
			`{"id":"a","state":"working","title":"Run the tests",` + app + `},{"id":"b","state":"working"}]}`,
		`{"block":"block:3","title":"` + claude.Untitled + `","label":"mine","dir":"` + tree + `","records":[` +
			`{"state":"working",` + app + `}]}`,
		`{"block":"block:4","title":"idle","dir":"` + shop + `","records":[{"state":"idle",` + app + `}]}`,
		`{"block":"block:5","title":"elsewhere","dir":"` + other + `","records":[{"state":"blocked",` + app + `}]}`,
		`{"block":"block:6","title":"no folder","records":[{"state":"blocked",` + app + `}]}`,
		`{"block":"block:7","title":"cargo","dir":"` + shop + `","records":[{"state":"working","app":"cargo"}]}`,
		`{"block":"block:8"}`,
		`{"block":"block:9","title":"any","dir":"` + shop + `","records":[{"state":"idle",` + app + `}]}`,
	}

	held := filepath.Join(shop, ".git/kiln/book.json")
	if err := os.MkdirAll(filepath.Dir(held), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(held, []byte(`{"coordinator":{"block":"block:9"}}`), 0o600); err != nil {
		t.Fatal(err)
	}

	answer := "[" + strings.Join(tabs, ",") + "]"
	script := fmt.Sprintf("#!/bin/sh\nread -r all && cat <<'EOF'\nall %d\n%s\nEOF\n", len(answer), answer)
	if err := os.WriteFile(filepath.Join(dir, "rex"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	link := filepath.Join(dir, "link")
	if err := os.Symlink(shop, link); err != nil {
		t.Fatal(err)
	}

	repo, err := kiln.Open(t.Context(), link)
	if err != nil {
		t.Fatal(err)
	}

	now, err := repo.Now(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	var out strings.Builder
	Print(&out, now)

	var got []string

	for l := range strings.Lines(out.String()) {
		if strings.HasPrefix(l, "tab ") {
			got = append(got, strings.TrimSpace(l))
		}
	}

	want := []string{
		"tab block:1: Round a discount, waits on you: Half up? (Yes · No)",
		"tab block:2: cart, at work: Run the tests",
		"tab block:3: mine, at work: at work",
		"tab block:9: shop-c, idle: coordinates, and is idle",
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("kiln status lists the tabs\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// TestTheCoordinatorGetsTheReport checks that what a session reports below its first line reaches the coordinator, which
// goes by nothing else, in full. Claude Code cuts a line after 500 characters, and the whole after 3000.
func TestTheCoordinatorGetsTheReport(t *testing.T) {
	t.Parallel()

	event := func(rest string) book.Event {
		return book.Event{What: string(job.Landed), Job: "a", Reports: []string{"It prints.\n\n- left: " +
			strings.Repeat("word ", 200) + rest}}
	}

	news := heardOf(t, event("Why: the tax was wrong before."))
	if !strings.HasPrefix(news, "a landed: It prints.\n") || !strings.Contains(news, "the tax was wrong before") {
		t.Errorf("the coordinator hears %q, want how the job ended, and the surprise", news)
	}

	long := event(strings.Repeat("\n- left: word", 2000))
	for _, text := range []string{news, heardOf(t, long), heardOf(t, long, long, long, long, long, long)} {
		for line := range strings.Lines(text) {
			if len(line) > 500 {
				t.Errorf("a line has %d characters: %s", len(line), line)
			}
		}

		if len(text) > 3000 {
			t.Errorf("the news has %d characters", len(text))
		}
	}
}

// TestWhatMainLacksIsShown checks that the board and kiln status name each file of kiln's that main does not hold as
// the checkout does.
func TestWhatMainLacksIsShown(t *testing.T) {
	t.Parallel()

	const own = "cp .kiln/monitors/bugs.md .kiln/monitors/own.md; "
	for _, c := range []struct{ name, script, want string }{
		{"nothing", "echo new > page.go; echo new > .claude/settings.json; echo new > .kiln/notes", ""},
		{"a new monitor", own, ".kiln/monitors/own.md"},
		{"one that is staged", own + "git add .", ".kiln/monitors/own.md"},
		{"changed settings", "echo >> .kiln/kiln.json", ".kiln/kiln.json"},
		{"a monitor that is deleted", "rm .kiln/monitors/bugs.md", ".kiln/monitors/bugs.md"},
		{"a monitor with another name", "git mv .kiln/monitors/bugs.md .kiln/monitors/z.md",
			".kiln/monitors/bugs.md .kiln/monitors/z.md"},
		{"a name with a space", "echo new > '.kiln/specs/gift cards.md'", ".kiln/specs/gift cards.md"},
		{"an agent", "mkdir .claude/agents; echo new > .claude/agents/own.md", ".claude/agents/own.md"},
		{"another version of the plugin", "echo >> .claude/skills/kiln/agents/fixer.md; echo new > .claude/skills/kiln/b",
			".claude/skills/kiln"},
		{"the version of the plugin alone", "echo v1.0.0 > .claude/skills/kiln/.version", ".claude/skills/kiln"},
		{"a commit on another branch", "git checkout -q -b other; " + own + "git add .; git commit -q -m own",
			".kiln/monitors/own.md"},
		{"commits that main has too", "git checkout -q -b other; " + own + "git add .; git commit -q -m own; " +
			"git checkout -q main; git commit -q --allow-empty -m more; git cherry-pick other; git checkout -q other", ""},
		{"main's version on an older branch", "echo >> .kiln/kiln.json; git commit -q -a -m more; " +
			"git checkout -q -b other HEAD^; git checkout main -- .kiln/kiln.json", ""},
		{"a monitor that another branch deleted", "git checkout -q -b other; git rm -q .kiln/monitors/bugs.md; " +
			"git commit -q -m less", ".kiln/monitors/bugs.md"},
		{"a monitor that main gave another name", "git branch other; git mv .kiln/monitors/bugs.md .kiln/monitors/z.md; " +
			"git commit -q -m name; git checkout -q other", ""},
		{"a sparse checkout", "git sparse-checkout set --no-cone /sub/", ""},
		{"a link to agents", "mkdir more; echo a > more/a.md; ln -s ../more .claude/agents; git add .; git commit -q -m a",
			""},
		{"settings that are put back", "echo >> .kiln/kiln.json; git commit -q -a -m more; " +
			"git show HEAD^:.kiln/kiln.json > .kiln/kiln.json", ".kiln/kiln.json"},
		{"the same file, not committed on an older branch", own + "git add .; git commit -q -m own; " +
			"git checkout -q -b other HEAD^; " + own, ""},
		{"a change in a merge", "git checkout -q -b other; git commit -q --allow-empty -m a; git checkout -q main; " +
			"git commit -q --allow-empty -m b; git checkout -q other; git merge -q --no-commit main; " +
			"echo >> .kiln/kiln.json; git commit -q -a -m merge", ".kiln/kiln.json"},
		{"a branch that shares nothing with main", "git checkout -q --orphan pages; git rm -q -r -f .", ""},
		{"a monitor that git ignores", "mkdir .git/info; echo .kiln/ > .git/info/exclude; " + own, ".kiln/monitors/own.md"},
		{"a branch that is behind main", own + "git add .; git commit -q -m own; git checkout -q -b other HEAD^", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			top := t.TempDir()
			fixture.Copy(t, top, "shop", makeShop)

			cmd := exec.CommandContext(t.Context(), "sh", "-ec", c.script)

			cmd.Dir = top
			cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "GIT_") })
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}

			repo, err := kiln.Open(t.Context(), top)
			if err != nil {
				t.Fatal(err)
			}

			now, err := repo.Now(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			if now.Wrong != nil {
				t.Error(now.Wrong)
			}

			var out strings.Builder
			Print(&out, now)

			var got []string

			for l := range strings.Lines(out.String()) {
				if rest, ok := strings.CutPrefix(l, "file "); ok {
					name, _, _ := strings.Cut(rest, ":")
					got = append(got, name)
				}
			}

			if strings.Join(got, " ") != c.want {
				t.Errorf("kiln status names %q, want %q:\n%s", got, c.want, out.String())
			}

			spec := strings.Contains(c.want, "specs/")
			if strings.Contains(out.String(), "kiln build gift cards") != spec {
				t.Errorf("kiln status names kiln build: %t, want %t:\n%s", !spec, spec, out.String())
			}

			m := newModel(t.Context(), nil)
			m.w, m.h = 100, 40
			next, _ := m.showLook(looked{now: now})

			text := ansi.Strip(next.(model).draw())
			for _, name := range got {
				if !strings.Contains(text, name) {
					t.Errorf("the board does not show %s:\n%s", name, text)
				}
			}

			if strings.Contains(text, "NOT ON MAIN") != (c.want != "") {
				t.Errorf("the board does not tell whether main lacks something:\n%s", text)
			}
		})
	}
}

// heardOf is what the coordinator hears of some events. A test fails where what is cut off is not kept whole.
func heardOf(t *testing.T, events ...book.Event) string {
	t.Helper()

	kept := ""

	news, err := News(events, 2900, func(all string) error { kept = all; return nil })
	if err != nil {
		t.Fatal(err)
	}

	if cut := strings.Contains(news, newsFile); cut != (len(kept) > len(news)) {
		t.Errorf("the coordinator hears %d characters, and %d are kept, want it to hear all or where all is", len(news),
			len(kept))
	}

	return news
}
