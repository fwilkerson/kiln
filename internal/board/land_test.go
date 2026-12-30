package board

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/fwilkerson/kiln/internal/await"
	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/claude/claudetest"
	"github.com/fwilkerson/kiln/internal/fixture"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/kiln"
	"github.com/fwilkerson/kiln/internal/rex/rextest"
	"github.com/fwilkerson/kiln/internal/settings"
	"github.com/fwilkerson/kiln/plugin"
)

// TestABuildThatBuiltNothingWaits checks that a build whose commits come to no more than words in a spec or a report
// waits for the developer. Its spec stays on main and its tab open, until there is something to land.
func TestABuildThatBuiltNothingWaits(t *testing.T) {
	t.Parallel()

	for name, work := range map[string]func(*shop){
		"it changed its spec": func(s *shop) {
			s.commit("docs: a test cannot hold", map[string]string{theSpec: "# It cannot hold\n"})
		},
		"it deleted its spec": func(s *shop) {
			s.commit("docs: it cannot be built", map[string]string{theSpec: ""})
		},
		"it filed a bug": func(s *shop) {
			s.commit("docs(bugs): report what is in the way", map[string]string{"bugs/in-the-way.md": "# No cart\n"})
		},
		"it took its work back": func(s *shop) {
			s.commit("feat: list carts", map[string]string{"cart.go": "package cart\n"})
			s.in(s.tree(), "revert", "--no-edit", "HEAD")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := build(t)
			before := s.git("rev-parse", "main")
			work(s)
			s.turn()
			s.later()

			if err := s.repo.Settle(t.Context()); err != nil {
				t.Fatal(err)
			}

			if s.git("rev-parse", "main") != before || !s.open() {
				t.Fatal("main moved, or the tab closed on what the session said")
			}

			s.look()
			s.shows(waiting)
			s.commit("feat: list carts anew", map[string]string{"cart.go": "package cart // new\n"})
			s.turn()

			if !s.holds("main", "cart.go", "new") || s.holds("main", theSpec, "") {
				t.Error("once the spec is built, main lacks the work, or still holds the spec")
			}
		})
	}
}

// TestAMonitorThatLeadsOutStopsNoOther checks that a monitor which is a symlink out of the repository is trouble that
// the board shows, while the work of another monitor lands.
func TestAMonitorThatLeadsOutStopsNoOther(t *testing.T) {
	t.Parallel()
	s := newShop(t)

	if err := os.Symlink("../../../shared/a.md", filepath.Join(s.repo.Top, ".kiln/monitors/a.md")); err != nil {
		t.Fatal(err)
	}

	s.change("chore: share a monitor", nil)

	if _, err := s.repo.Run(t.Context(), "bugs"); err != nil {
		t.Fatal(err)
	}

	s.job = "bugs-lost-page"
	s.look()
	s.shows(".kiln/monitors/a.md")
	s.commit("fix: list carts", map[string]string{"cart.go": "package cart\n", theBug: ""})
	s.turn()

	if !s.holds("main", "cart.go", "") {
		t.Error("the work did not land")
	}
}

// TestANameThatGuardsNothingIsTrouble checks that the developer sees which name in "ask" matches nothing. A name that
// lies in another is no trouble, nor is one in another spelling that a Mac's disk takes for the same. Work goes on
// landing.
func TestANameThatGuardsNothingIsTrouble(t *testing.T) {
	t.Parallel()
	s := build(t)

	if err := os.Symlink("billing", filepath.Join(s.repo.Top, "taxes")); err != nil {
		t.Fatal(err)
	}

	s.change("chore: ask", map[string]string{
		"caf\xc3\xa9/eu/tax.go": tax("5"),
		".kiln/kiln.json": kilnJSON("biling/", "billing", "billing/tax.go", "taxes/", "taxes/tax.go", "Billing/TAX.go",
			"cafe\xcc\x81/EU/tax.go")})
	s.look()

	const want = `biling/ in "ask" matches nothing on main`
	if text := s.text(); !strings.Contains(text, want) || strings.Count(text, "matches nothing") != 1 {
		t.Errorf("the board does not show %q alone:\n%s", want, text)
	}

	var out strings.Builder
	Print(&out, s.now)

	if text := out.String(); !strings.Contains(text, want) || strings.Count(text, "matches nothing") != 1 {
		t.Errorf("kiln status does not show %q alone:\n%s", want, text)
	}

	s.commit("feat: list carts", map[string]string{"cart.go": "package cart\n"})
	s.turn()

	if !s.holds("main", "cart.go", "") {
		t.Error("the work did not land")
	}
}

// TestAQuestionAfterALandingWaits checks that a session which was given more to do once its work landed can ask about
// that. Its tab stays open, and the board shows the question.
func TestAQuestionAfterALandingWaits(t *testing.T) {
	t.Parallel()

	for name, more := range map[string]func(*shop){
		"words in its tab": func(s *shop) {
			s.hook(claudetest.Prompted("Also wrap gifts."))
		},
		"a changed spec": func(s *shop) {
			s.change("docs: ask for gifts", map[string]string{theSpec: "# Checkout, with gifts\n"})

			if _, err := s.repo.Build(s.Context(), s.job, kiln.Order{}); err != nil {
				s.Fatal(err)
			}

			s.prompt()
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := build(t)
			s.commit("feat: list carts", map[string]string{"cart.go": "package cart\n"})
			s.turn()
			more(s)
			s.hook(claudetest.Stops("Paper or ribbon?"))
			s.later()
			s.look()

			if err := s.repo.Settle(t.Context()); err != nil {
				t.Fatal(err)
			}

			if !s.open() {
				t.Error("the tab closed on the session's question")
			}

			s.shows(waiting, "Paper or ribbon?")
		})
	}
}

// TestAnAcceptLandsOnlyWhatIsShown checks that a lands nothing where the session finished another version than the one
// on the screen. The board says so, and shows the new version from its top. That one lands with the next a.
func TestAnAcceptLandsOnlyWhatIsShown(t *testing.T) {
	t.Parallel()

	for name, sheet := range map[string]string{"the diff": "enter", "the report": "esc"} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := build(t)
			s.commit("feat: tax", map[string]string{"billing/tax.go": tax("7")})
			s.turn()
			s.look()
			s.press("e")
			s.press(sheet) // which closes the list of files

			if sheet == "esc" {
				s.press("esc")
			}

			s.from = 1
			s.commit("feat: tax more", map[string]string{"billing/tax.go": tax("99")})
			s.turn()
			m, look := s.model.look()
			next, _ := m.Update(look()) // the new text is still on its way
			next, do := next.Update(tea.KeyPressMsg{Text: "a"})
			next, _ = next.Update(do())

			s.model = next.(model)
			if s.holds("main", "billing/tax.go", "99") {
				t.Fatal("the accept landed a version that was not on the screen")
			}

			s.shows("nothing was done, since checkout changed")
			s.look()

			if s.from != 0 || sheet == "enter" && !strings.Contains(s.text(), "Rate = 99") {
				t.Errorf("the board does not show the new version from its top:\n%s", s.text())
			}

			s.press("a")

			if !s.holds("main", "billing/tax.go", "99") {
				t.Error("the version on the screen did not land")
			}
		})
	}
}

// TestAnAcceptOutlivesARebase checks that the developer accepts a change once, though a commit on main changed a line
// right beside it, where the work still passes.
func TestAnAcceptOutlivesARebase(t *testing.T) {
	t.Parallel()
	s := build(t)
	s.commit("feat: tax a cart", map[string]string{"billing/tax.go": tax("7")})
	s.turn()

	beside := strings.Replace(tax("5"), "in percent", "a percentage", 1)
	s.change("docs: say what a rate is", map[string]string{"billing/tax.go": beside})
	s.look()
	s.press("a")
	s.look()

	if !s.holds("main", "billing/tax.go", "a percentage") || !s.holds("main", "billing/tax.go", "7") {
		t.Errorf("main lacks one of the two changes:\n%s", s.text())
	}
}

// TestAnAcceptOutlivesARepair checks that the developer accepts a change once, though main moved and the session had to
// repair the work. It has them look again once their change became another by that, or is gone. Their next accept lands
// what is left.
func TestAnAcceptOutlivesARepair(t *testing.T) {
	t.Parallel()

	const mains = "// Package billing taxes.\n"

	for name, c := range map[string]struct{ repaired, says string }{
		"the same change": {"", ""},
		"another change":  {tax("8"), "is another by now"},
		"no change":       {mains + tax("5"), "No longer changes billing/tax.go"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := build(t)
			s.commit("feat: tax a cart", map[string]string{"billing/tax.go": tax("7"), "cart.go": "package cart\n"})
			s.turn()
			s.change("feat: list carts", map[string]string{"cart.go": "package carts\n",
				"billing/tax.go": mains + tax("5")})
			before := s.git("rev-parse", "main")
			s.look()
			s.press("a")

			if s.git("rev-parse", "main") != before || !strings.Contains(s.told(), "cart.go") {
				t.Fatalf("main moved, or the session is not told of the conflict: %q", s.told())
			}

			s.prompt()

			if _, err := os.Stat(filepath.Join(s.tree(), theSpec)); err != nil {
				t.Errorf("the session has to repair its work without the spec: %v", err)
			}

			if _, err := s.try("rebase", "main"); err == nil {
				t.Fatal("the rebase met no conflict")
			}

			files := map[string]string{"cart.go": "package carts // with tax\n"}
			if c.repaired != "" {
				files["billing/tax.go"] = c.repaired
			}

			s.put(s.tree(), files)
			s.in(s.tree(), "add", "--all")
			s.in(s.tree(), "-c", "core.editor=true", "rebase", "--continue")
			s.turn()
			s.look()

			if landed := s.holds("main", "cart.go", "with tax"); landed != (c.says == "") {
				t.Fatalf("the work landed: %t, want %t", landed, !landed)
			}

			if c.says == "" {
				return
			}

			s.shows(waiting, c.says)
			s.hook(claudetest.Prompted("Why is that?"))
			s.turn()
			s.look()

			if s.holds("main", "cart.go", "with tax") {
				t.Fatal("a question to the session landed the work")
			}

			s.shows(waiting)
			s.press("a")

			if !s.holds("main", "cart.go", "with tax") {
				t.Errorf("the next accept does not land what is left:\n%s", s.text())
			}
		})
	}
}

// TestAnAcceptOutlivesTheBoard checks that accepted work lands though the board is closed at once, and that a board
// opened meanwhile shows it. What the session commits by itself in that time stays on its branch.
func TestAnAcceptOutlivesTheBoard(t *testing.T) {
	t.Parallel()
	s := build(t)
	ends := filepath.Join(t.TempDir(), "ends")

	text, err := json.Marshal(settings.Config{Gate: []string{"until [ -e '" + ends + "' ]; do sleep 0.01; done"},
		Ask: []string{"billing/"}, Rounds: 5})
	if err != nil {
		t.Fatal(err)
	}

	s.commit("feat: tax", map[string]string{"billing/tax.go": tax("7")})
	s.turn()

	first := s.job
	if _, err := s.repo.Run(t.Context(), "bugs"); err != nil {
		t.Fatal(err)
	}

	s.job = "bugs-lost-page"
	s.commit("fix: tax pages", map[string]string{"billing/page.go": "package billing\n", theBug: ""})
	s.turn()
	s.change("chore: change the gate", map[string]string{".kiln/kiln.json": string(text)})

	defer write(t, ends, "") // or the gates would run on where the test fails

	ctx, quit := context.WithCancel(t.Context())
	defer quit()

	var accepts sync.WaitGroup

	for _, id := range []string{first, s.job} {
		j, err := s.repo.Job(id)
		if err != nil || j.State != job.Ready {
			t.Fatalf("%s is %s (%v)", id, j.State, err)
		}

		accepts.Go(func() {
			if err := s.repo.Accept(ctx, j); err == nil {
				t.Errorf("the accept of %s did not end with its board", id)
			}
		})
	}

	for _, id := range []string{first, s.job} {
		await.Until(t, "the accept of "+id, func() bool {
			j, err := s.repo.Job(id)
			return err == nil && j.Landing()
		})
	}

	quit()
	accepts.Wait()

	s.job = first
	s.look()

	if n := strings.Count(s.text(), "its work is landing"); n != 2 {
		t.Errorf("the board shows %d jobs that land, want 2:\n%s", n, s.text())
	}

	s.commit("feat: tax rent", map[string]string{"rent.go": "package cart\n"})
	write(t, ends, "")

	await.Until(t, "the accepted work on main", func() bool {
		return s.holds("main", "billing/tax.go", "7") && s.holds("main", "billing/page.go", "")
	})

	if s.holds("main", "rent.go", "") || !s.holds("kiln/"+s.job, "rent.go", "") {
		t.Error("main got what nobody accepted, or the session's branch lost it")
	}
}

// TestFinishedWorkIsOver checks that work which touches nothing sensitive asks nothing of the developer. Its spec or
// report goes from main with it, its tab closes, and one line leads to all that landed.
func TestFinishedWorkIsOver(t *testing.T) {
	t.Parallel()

	for source, start := range map[string]func(*testing.T) *shop{theSpec: build, theBug: fix} {
		t.Run(source, func(t *testing.T) {
			t.Parallel()
			s := start(t)
			s.commit("feat: list carts", map[string]string{"cart.go": "package cart\n", theBug: ""})
			s.commit("test: list no cart", map[string]string{"cart_test.go": "package cart\n"})
			s.turn()

			if !s.holds("main", "cart.go", "") || s.holds("main", source, "") {
				t.Errorf("main lacks the work, or still holds %s", source)
			}

			s.look()

			text := s.text()
			if strings.Contains(text, waiting) || source == theSpec && strings.Contains(text, drafts) {
				t.Errorf("something is left for the developer:\n%s", text)
			}

			past := s.lately()
			if len(past) != 1 {
				t.Fatalf("LATELY lists the job %d times", len(past))
			}

			s.h = 60
			s.selection = selection{key: past[0].key}
			s.read()
			s.shows("Carts are listed.", "feat: list carts", "cart.go", "test: list no cart", "cart_test.go",
				source)
			s.later()

			if err := s.repo.Settle(t.Context()); err != nil {
				t.Fatal(err)
			}

			if s.open() {
				t.Error("the tab is still open after more than a minute")
			}
		})
	}
}

// TestMain is kiln where kiln has itself started, since here that is this test. It lands what the developer accepted,
// and ends at once where it would close a tab later.
func TestMain(m *testing.M) {
	switch {
	case len(os.Args) > 1 && os.Args[1] == "tick":
		return
	case len(os.Args) == 3 && os.Args[1] == "hook":
		repo, err := kiln.Open(context.Background(), ".")
		if err == nil {
			err = repo.Hook(context.Background(), os.Args[2], os.Stdin, os.Stdout)
			repo.AwaitDetached()
		}

		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}

		return
	case len(os.Args) == 3 && os.Args[1] == "land":
		repo, err := kiln.Open(context.Background(), ".")
		if err == nil {
			err = repo.Land(context.Background(), os.Args[2])
		}

		if err != nil {
			fmt.Println(err)
		}

		return
	}

	os.Exit(withRex(m.Run))
}

// TestNoAcceptOutlivesItsLanding checks that sensitive work waits for another accept where the first did not land it.
// Either main refused the work, or the job got stuck, or the developer said more to the session.
func TestNoAcceptOutlivesItsLanding(t *testing.T) {
	t.Parallel()

	wait := func(s *shop) {
		s.hook(claudetest.Prompted("kiln: do not land this"))
	}

	refused := func(s *shop) {
		write(s.T, filepath.Join(s.repo.Top, "billing/tax.go"), tax("1"))

		if err := s.accept(); err == nil {
			s.Fatal("the work landed over a change of the developer's")
		}

		s.git("checkout", "--", "billing/tax.go")
	}

	conflicts := func(s *shop) {
		s.change("feat: list carts", map[string]string{"cart.go": "package carts\n"})

		if err := s.accept(); err == nil {
			s.Fatal("the work landed in spite of a conflict")
		}
	}

	repair := func(s *shop) {
		s.in(s.tree(), "reset", "--quiet", "--hard", "main")
		s.commit("feat: tax", map[string]string{"billing/tax.go": tax("7")})
	}

	for name, accept := range map[string]func(*shop){
		"its session was closed while it was repaired": func(s *shop) {
			conflicts(s)
			s.prompt()
			s.hook(claudetest.Closes())
			repair(s)
		},
		"main refused it":                     refused,
		"main refused it, and they said more": func(s *shop) { refused(s); wait(s) },
		"they said more while it was repaired": func(s *shop) {
			conflicts(s)
			s.prompt()
			repair(s)
			wait(s)
		},
		"they said more while the gate ran": func(s *shop) {
			runs, ends := filepath.Join(s.TempDir(), "runs"), filepath.Join(s.TempDir(), "ends")
			gate := fmt.Sprintf(": >'%s'; until [ -e '%s' ]; do sleep 0.01; done", runs, ends)

			text, err := json.Marshal(settings.Config{Gate: []string{gate}, Ask: []string{"billing/"}, Rounds: 5})
			if err != nil {
				s.Fatal(err)
			}

			s.change("chore: change the gate", map[string]string{".kiln/kiln.json": string(text)})
			defer write(s.T, ends, "") // or the gate would run on where the test fails

			failed := make(chan error, 1)
			go func() { failed <- s.accept() }()

			await.Until(s.T, "the gate", func() bool {
				select {
				case err := <-failed:
					s.Fatalf("the accept ended before its gate: %v", err)
				default:
				}

				_, err := os.Stat(runs)

				return err == nil
			})

			s.look()
			s.shows(working, "its work is landing")
			wait(s)
			s.commit("feat: tax rent", map[string]string{"rent.go": "package cart\n"})
			s.in(s.tree(), "commit", "--quiet", "--amend", "-m", "feat: tax rents")
			head := s.in(s.tree(), "rev-parse", "HEAD")
			write(s.T, filepath.Join(s.tree(), "cart.go"), "package cart // half done\n")
			write(s.T, filepath.Join(s.tab, "works"), "")
			s.look()
			s.shows(working, "you told its session more")
			write(s.T, ends, "")

			if err := <-failed; err == nil || !strings.Contains(err.Error(), "told its session more") {
				s.Errorf("the accept says %v, want why the work did not land", err)
			}

			if now := s.in(s.tree(), "rev-parse", "HEAD"); now != head {
				s.Errorf("the session's branch moved from %s to %s", head, now)
			}

			if left := s.in(s.tree(), "status", "--porcelain"); left != "M cart.go" {
				s.Errorf("the session's worktree holds the changes %q, want its own", left)
			}

			s.in(s.tree(), "commit", "--quiet", "--all", "-m", "feat: list carts")
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := build(t)
			s.commit("feat: tax", map[string]string{"billing/tax.go": tax("7"), "cart.go": "package cart\n"})
			s.turn()
			accept(s)
			s.turn()

			if s.holds("main", "billing/tax.go", "7") {
				t.Fatal("the work landed, and nobody accepted it again")
			}

			if err := s.accept(); err != nil || !s.holds("main", "billing/tax.go", "7") {
				t.Errorf("the next accept does not land the work: %v", err)
			}
		})
	}
}

// TestNothingIsDoneToWorkThatIsNotShown checks that no key ends a job before the text of its row is there.
func TestNothingIsDoneToWorkThatIsNotShown(t *testing.T) {
	t.Parallel()
	s := build(t)
	s.commit("feat: tax", map[string]string{"billing/tax.go": tax("7")})
	s.turn()
	s.look()

	next, _ := s.Update(tea.KeyPressMsg{Text: "e"})
	for _, key := range []string{"a", "x"} {
		next, do := next.Update(tea.KeyPressMsg{Text: key})
		if m := next.(model); do != nil || m.sure != nil || !strings.Contains(m.line, "not on the screen yet") {
			t.Errorf("before the diff is there, %s does something, or the foot does not say why not: %q", key, m.line)
		}
	}
}

// TestOneAcceptEndsAJob checks that an accept, on the board or with kiln accept, is all that a job asks for.
func TestOneAcceptEndsAJob(t *testing.T) {
	t.Parallel()

	for name, accept := range map[string]func(*shop){
		"on the board": func(s *shop) { s.press("a") },
		"twice at once": func(s *shop) {
			j, err := s.repo.Job(s.job)
			if err != nil {
				s.Fatal(err)
			}

			ctx, cancel := await.Context(s.T)
			defer cancel()

			failed := make(chan error, 2)

			for range 2 {
				go func() { failed <- s.repo.Accept(ctx, j) }()
			}

			second, first := <-failed, <-failed // since the first waits until the work landed
			if want := s.job + " was accepted already, and its work is landing"; second == nil || second.Error() != want {
				s.Errorf("the second accept gives %v, want %s", second, want)
			}

			if first != nil {
				s.Errorf("the first accept gives %v, want it to land the work", first)
			}
		},
		"in a shell": func(s *shop) {
			if err := s.accept(); err != nil {
				s.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := build(t)
			s.commit("feat: tax a cart", map[string]string{"billing/tax.go": tax("7"), "cart.go": "package cart\n"})
			s.turn()
			s.look()
			accept(s)
			s.look()

			if !s.holds("main", "billing/tax.go", "7") || s.holds("main", theSpec, "") {
				t.Error("main lacks the work, or still holds the spec")
			}

			if s.open() {
				t.Error("the tab is still open")
			}

			text := s.text()
			if strings.Contains(text, waiting) || strings.Contains(text, working) || len(s.lately()) != 1 {
				t.Errorf("the job is not over, or LATELY does not list it once:\n%s", text)
			}
		})
	}
}

// TestReadyWorkIsReadOnTheBoard checks that the developer can judge work on a small terminal before it lands. They
// see why it waits, the report, the diff from the sensitive file to its end, and the spec or the bug.
func TestReadyWorkIsReadOnTheBoard(t *testing.T) {
	t.Parallel()

	for source, start := range map[string]func(*testing.T) *shop{theSpec: build, theBug: fix} {
		t.Run(source, func(t *testing.T) {
			t.Parallel()
			s := start(t)
			hidden := "// \x1b[8mhidden " + string(rune(0x202e)) + "turned\n"

			files := map[string]string{"billing/tax.go": tax("7") + hidden, theBug: ""}
			for i := range 9 {
				files[fmt.Sprintf("a%d.go", i)] = "package cart\n"
			}

			s.commit("feat: tax a cart", files)
			s.turn()
			s.look()

			text := s.text()
			for _, want := range []string{"which you want to see first", "Carts are listed."} {
				if strings.Count(text, want) != 1 {
					t.Errorf("the board shows %q %d times, want once:\n%s", want, strings.Count(text, want), text)
				}
			}

			if strings.Contains(text, "the screen of the session") {
				t.Errorf("the board shows the session's screen:\n%s", text)
			}

			report := text

			s.press("e")

			if text = s.text(); strings.Contains(text, waiting) {
				t.Errorf("the list still takes room from the diff:\n%s", text)
			}

			if at := strings.Index(text, "◆   tax.go"); at < 0 || at > strings.Index(text, "a0.go") {
				t.Errorf("the list of files does not start with the sensitive one, or does not mark it:\n%s", text)
			}

			s.press("enter")

			if text = s.text(); !strings.HasPrefix(s.shown.diff.files[0].Name, "billing/tax.go") ||
				!strings.Contains(text, "you want to see it first") {
				t.Errorf("the diff does not start with the sensitive file:\n%s", text)
			}

			for range 200 {
				s.press("down")
				text += s.text()
			}

			for _, want := range []string{"␛[8mhidden ◌turned", "a0.go", "a8.go"} {
				if !strings.Contains(text, want) {
					t.Errorf("the arrows never show %q in the diff, and end at:\n%s", want, s.text())
				}
			}

			s.press("esc")

			if s.text() != report {
				t.Errorf("esc does not go back to the report:\n%s", s.text())
			}

			s.press("s")
			s.shows("What the developer asked for.")
			s.shows("Not ◌turned.")

			if text := s.text(); strings.Contains(text, waiting) {
				t.Errorf("the list still takes room from %s:\n%s", source, text)
			}
		})
	}
}

// TestTheRowNamesTheSensitiveFile checks that the list tells the developer which file is why work waits for them.
func TestTheRowNamesTheSensitiveFile(t *testing.T) {
	t.Parallel()
	s := build(t)
	s.commit("feat: tax a cart", map[string]string{"billing/tax.go": tax("7"), "cart.go": "package cart\n"})
	s.turn()
	s.look()

	row := ""

	for _, r := range s.rows {
		if r.part == waiting {
			row += ansi.Strip(s.row(r, s.w-3)) + "\n"
		}
	}

	if !strings.Contains(row, "billing/tax.go") || strings.Contains(row, "cart.go") {
		t.Errorf("what waits is %q, want it to name billing/tax.go alone", row)
	}
}

// TestWordsSendReadyWorkBack checks that the developer can have work changed that waits. What comes of it waits for
// them only where it still touches something sensitive.
func TestWordsSendReadyWorkBack(t *testing.T) {
	t.Parallel()

	for name, waits := range map[string]bool{"billing/tax.go": true, "cart.go": false} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := build(t)
			before := s.git("rev-parse", "main")
			s.commit("feat: tax a cart", map[string]string{"billing/tax.go": tax("7")})
			s.turn()
			s.look()
			s.press("e")

			for _, key := range []string{"m", "n", "o", "enter"} {
				s.press(key)
			}

			if s.told() != "no" {
				t.Fatalf("the session is told %q", s.told())
			}

			s.prompt()
			s.look()

			if text := s.text(); !strings.Contains(text, working) || s.git("rev-parse", "main") != before {
				t.Errorf("the job is not at work, or main moved:\n%s", text)
			}

			s.in(s.tree(), "reset", "--quiet", "--hard", "main")
			s.commit("feat: tax a cart anew", map[string]string{name: tax("8")})
			s.turn()
			s.look()

			if got := strings.Contains(s.text(), waiting); got != waits || s.holds("main", name, "8") == waits {
				t.Errorf("the new version waits: %t, want %t:\n%s", got, waits, s.text())
			}
		})
	}
}

// TestWorkOnAnUndoneSpecWaits checks that work waits too where no commit on main tells that the spec was there.
func TestWorkOnAnUndoneSpecWaits(t *testing.T) {
	t.Parallel()
	s := newShop(t)
	s.job = "gifts"
	s.put(s.repo.Top, map[string]string{".kiln/specs/gifts.md": "# Gifts\n\nWrap them.\n"})

	if _, err := s.repo.Build(t.Context(), s.job, kiln.Order{}); err != nil { // which commits the spec
		t.Fatal(err)
	}

	s.commit("feat: wrap gifts", map[string]string{"gift.go": "package cart\n"})
	s.git("reset", "--quiet", "--hard", "HEAD~1")
	s.turn()

	if s.holds("main", "gift.go", "") {
		t.Fatal("the work landed, though its spec is gone")
	}

	s.look()
	s.shows(waiting)
	s.press("s")
	s.shows("Wrap them.")

	if err := s.accept(); err != nil || !s.holds("main", "gift.go", "") {
		t.Errorf("the accepted work did not land: %v", err)
	}
}

// TestWorkThatMainHasAlreadyIsOver checks that a job is over too where the developer brought its work to main, and is
// news once. Its spec goes, unless they deleted that themselves. If they ask the session something before its tab
// closes, the answer waits for them, and the landing is no news again.
func TestWorkThatMainHasAlreadyIsOver(t *testing.T) {
	t.Parallel()

	picked := func(s *shop) {
		s.change("chore: other", map[string]string{"other.go": "package cart\n"})
		s.git("cherry-pick", "kiln/"+s.job)
	}

	for name, c := range map[string]struct {
		start  func(*testing.T) *shop
		source string
		bring  func(*shop)
	}{
		"a fix": {fix, theBug, picked},
		"a build whose spec is gone": {build, theSpec, func(s *shop) {
			picked(s)
			s.change("chore: gone", map[string]string{theSpec: ""})
		}},
		"a fix that they reverted": {fix, theBug, func(s *shop) {
			picked(s)
			s.git("revert", "--no-edit", "HEAD")
			s.change("chore: ask nothing", map[string]string{".kiln/kiln.json": kilnJSON()})
		}},
		"a merge of main alone": {fix, "", func(s *shop) {
			s.in(s.tree(), "reset", "--quiet", "--hard", "HEAD^")
			s.change("fix: tax", map[string]string{"billing/tax.go": tax("7")})
			s.in(s.tree(), "merge", "--quiet", "--no-ff", "--no-edit", "main")
			s.change("chore: gone", map[string]string{theBug: ""})
		}},
		"a merge of work that waited": {build, theSpec, func(s *shop) {
			s.turn()
			s.git("merge", "--quiet", "kiln/"+s.job)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := c.start(t)
			s.commit("feat: tax a cart", map[string]string{"billing/tax.go": tax("7"), theBug: ""})
			c.bring(s)

			for _, waits := range []bool{false, true} {
				if said := s.turn(); strings.Contains(said, "block") {
					t.Errorf("the session is told %q", said)
				}

				s.look()

				landed := 0

				for _, e := range s.now.Log {
					if e.What == string(job.Landed) {
						landed++
					}
				}

				if text := s.text(); landed != 1 || len(s.lately()) != 1 || strings.Contains(text, waiting) != waits {
					t.Errorf("the job landed %d times, LATELY does not list it once, or that it waits is not %t:\n%s",
						landed, waits, text)
				}

				s.prompt()
			}

			if !s.holds("main", "billing/tax.go", "7") || c.source != "" && s.holds("main", c.source, "") {
				t.Errorf("main lacks the work, or still holds %s", c.source)
			}
		})
	}
}

// TestWorkThatTheDeveloperMergedIsOver checks that a job is over too where the developer merged its branch themselves.
func TestWorkThatTheDeveloperMergedIsOver(t *testing.T) {
	t.Parallel()
	s := build(t)
	s.commit("feat: tax a cart", map[string]string{"billing/tax.go": tax("7")})
	s.turn()
	s.git("merge", "--quiet", "kiln/"+s.job)

	if err := s.accept(); err != nil {
		t.Fatal(err)
	}

	s.look()

	if s.holds("main", theSpec, "") || s.open() || len(s.lately()) != 1 {
		t.Errorf("main holds the spec, the tab is open, or LATELY does not list the job once:\n%s", s.text())
	}
}

// TestWorkWhoseSourceIsGoneWaits checks that work waits for the developer once they took its spec or its report from
// main, also just before their accept. The board names the file as it was, and still shows it. One more accept lands
// the work. Where kiln itself deleted the spec with work that landed, what the session adds lands by itself.
func TestWorkWhoseSourceIsGoneWaits(t *testing.T) {
	t.Parallel()

	for name, c := range map[string]struct {
		start  func(*testing.T) *shop
		source string
		file   string // what the work changes
		gone   map[string]string
		late   bool // the work waits already as its source goes
	}{
		"a deleted spec":             {build, theSpec, "cart.go", map[string]string{theSpec: ""}, false},
		"a renamed spec":             {build, theSpec, "cart.go", map[string]string{theSpec: "", ".kiln/specs/till.md": "# Till\n"}, false},
		"a spec deleted as it waits": {build, theSpec, "billing/cart.go", map[string]string{theSpec: ""}, true},
		"a deleted report":           {fix, theBug, "cart.go", map[string]string{theBug: ""}, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := c.start(t)
			files := map[string]string{c.file: "package cart\n"}

			if c.source == theBug {
				files[theBug] = ""
			}

			s.commit("feat: list carts", files)

			if c.late {
				s.turn()
			}

			s.change("docs: call it off", c.gone)

			if c.late {
				if err := s.accept(); err == nil {
					t.Error("the accept says that the work landed")
				}
			} else if said := s.turn(); strings.Contains(said, "block") {
				t.Errorf("the session is told %q", said)
			}

			if s.holds("main", c.file, "") {
				t.Fatal("the work landed, though its source is gone")
			}

			s.look()
			s.shows(waiting)

			if j, err := s.repo.Job(s.job); err != nil || !strings.Contains(j.Note, "no longer holds `"+c.source+"`") ||
				strings.Contains(j.Note, "another by now") {
				t.Errorf("the job says %q (%v), want that %s is gone", j.Note, err, c.source)
			}

			s.press("s")
			s.shows("What the developer asked for.")

			if err := s.accept(); err != nil || !s.holds("main", c.file, "") {
				t.Fatalf("the accepted work did not land: %v", err)
			}
		})
	}

	t.Run("a renamed report that the work deletes", func(t *testing.T) {
		t.Parallel()
		s := fix(t)
		s.commit("fix: list carts", map[string]string{"cart.go": "package cart\n", theBug: ""})
		s.git("mv", theBug, "bugs/other.md")
		s.change("docs: name it better", nil)

		if said := s.turn(); !strings.Contains(said, "Main no longer holds "+theBug) {
			t.Errorf("the session has a conflict to resolve, and is told %q", said)
		}

		if _, err := s.try("rebase", "--quiet", "main"); err == nil {
			t.Fatal("the rebase met no conflict")
		}

		s.in(s.tree(), "add", "--all") // git left the report there under its new name
		s.in(s.tree(), "-c", "core.editor=true", "rebase", "--continue")
		s.turn()
		s.look()
		s.shows(waiting)

		if s.holds("main", "cart.go", "") {
			t.Error("the work landed, though its report is gone")
		}
	})

	t.Run("a spec that kiln deleted, and one built anew", func(t *testing.T) {
		t.Parallel()
		s := build(t)
		s.commit("feat: list carts", map[string]string{"cart.go": "package cart\n"})
		s.turn()
		s.commit("feat: sort carts", map[string]string{"sort.go": "package cart\n"})
		s.turn()

		if !s.holds("main", "sort.go", "") {
			t.Error("what the session added did not land, though kiln itself deleted the spec")
		}

		s.hook(claudetest.Prompted("Gifts come next.")) // kiln build waits for no session that is at work
		s.change("docs: ask for gifts", map[string]string{theSpec: "# Checkout, with gifts\n"})

		if _, err := s.repo.Build(s.Context(), s.job, kiln.Order{}); err != nil {
			t.Fatal(err)
		}

		s.prompt()
		s.commit("feat: wrap gifts", map[string]string{"gift.go": "package cart\n"})
		s.change("docs: no gifts", map[string]string{theSpec: ""})
		s.turn()

		if s.holds("main", "gift.go", "") {
			t.Error("the work landed, though its spec is gone")
		}
	})
}

// playRex stands in for rex. Each tab has a folder, which holds open while the tab is. It holds works while the tab's
// session does, what stands in its input, and what it was told last. All tests look at all tabs, so a new one is open
// only once it is whole.
var playRex = `#!/bin/sh
cd "${0%/*}" || exit 1
LC_ALL=C # so that ${#text} counts bytes
all() {
	sep=[
	for tab in block:*; do
		[ -e "$tab/open" ] || continue
		state=idle
		[ ! -e "$tab/works" ] || state=working
		printf '%s{"block": "%s", "records": [{"app": "` + claude.App + `", "state": "%s"}]}' "$sep" "$tab" "$state"
		sep=,
	done
	[ "$sep" = [ ] || echo ]
}
screen() { printf 'the screen of the session
` + claudetest.Input("%s") + `' "$(cat "$1/input" 2>/dev/null)"; }
clear() { echo false; }
fit() { echo false; }
case "$1" in
new) mkdir -p "block:$2"; : >"block:$2/works"; : >"block:$2/open"; echo "{\"block_ids\": [\"block:$2\"]}" ;;
block) rm -f "$5/open" ;;
do)
	while read -r what id; do
		text=$("$what" "$id")
		printf '%s %d\n%s\n' "$what" ${#text} "$text"
	done ;;
send) text=${6#?"[200~"}; printf %s "${text%?"[201~"}" >"$3/input" ;;
send-key) mv "$3/input" "$3/told"; : >"$3/works" ;;
esac
`

// theBug and theSpec are what the jobs of a [shop] are for.
const (
	theBug  = "bugs/lost-page.md"
	theSpec = ".kiln/specs/checkout.md"
)

// These find the times in what kiln keeps, and the tab of its one job.
var (
	moment = regexp.MustCompile(`"20\d\d-[^"]*T[^"]*"`)
	aTab   = regexp.MustCompile(`"block:[^"]*"`)
)

// rexDir holds the stand-in for rex. One serves all tests, so that they run side by side.
var rexDir string

// shop is a project with a job, its session, and the board of its developer.
type shop struct {
	*testing.T
	model

	repo *kiln.Repo
	job  string
	tab  string // the folder of its session's tab, as playRex keeps it
}

// accept does what kiln accept does.
func (s *shop) accept() error {
	j, err := s.repo.Job(s.job)
	if err != nil {
		return err
	}

	ctx, cancel := await.Context(s.T)
	defer cancel()

	return s.repo.Accept(ctx, j)
}

// change commits files to main, as the developer does.
func (s *shop) change(message string, files map[string]string) {
	s.Helper()
	s.put(s.repo.Top, files)

	s.git("add", "--all")
	s.git("commit", "--quiet", "-m", message)
}

// commit commits files in the job's worktree, as its session does.
func (s *shop) commit(message string, files map[string]string) {
	s.Helper()
	s.put(s.tree(), files)
	s.in(s.tree(), "add", "--all")
	s.in(s.tree(), "commit", "--quiet", "-m", message)
}

func (s *shop) git(args ...string) string {
	s.Helper()
	return s.in(s.repo.Top, args...)
}

// holds is whether a commit holds a file with some text in it.
func (s *shop) holds(commit, file, text string) bool {
	s.Helper()

	if s.git("ls-tree", commit, "--", file) == "" {
		return false
	}

	return strings.Contains(s.git("show", commit+":"+file), text)
}

// hook gives kiln an event of the job's session, in a process of its own, as Claude Code does. So the tests beside this
// one do not wait for it either: a process starts only one other at a time, and kiln starts many a git to land work.
func (s *shop) hook(event claudetest.Event) string {
	s.Helper()

	self, err := os.Executable()
	if err != nil {
		s.Fatal(err)
	}

	ctx, cancel := await.Context(s.T)
	defer cancel()

	cmd := exec.CommandContext(ctx, self, "hook", s.job)
	cmd.Dir, cmd.Stdin = s.repo.Top, strings.NewReader(event.String())

	var failed strings.Builder

	cmd.Stderr = &failed

	out, err := cmd.Output()
	if err != nil {
		s.Fatalf("kiln hook: %v: %s", err, failed.String())
	}

	return string(out)
}

func (s *shop) in(dir string, args ...string) string {
	s.Helper()

	out, err := runGit(s.T, dir, args...)
	if err != nil {
		s.Fatalf("git %s: %v: %s", args, err, out)
	}

	return out
}

// lately is the rows of the job under LATELY.
func (s *shop) lately() []row {
	return slices.DeleteFunc(slices.Clone(s.rows), func(r row) bool { return r.part != past || r.name() != s.job })
}

// later has a minute pass for each job.
func (s *shop) later() {
	s.Helper()
	file := filepath.Join(s.repo.Top, ".git/kiln/book.json")

	text, err := os.ReadFile(file)
	if err != nil {
		s.Fatal(err)
	}

	var book map[string]any
	if err := json.Unmarshal(text, &book); err != nil {
		s.Fatal(err)
	}

	for _, j := range book["jobs"].(map[string]any) {
		j.(map[string]any)["changed"] = "2026-01-02T03:04:05Z"
	}

	if text, err = json.Marshal(book); err != nil {
		s.Fatal(err)
	}

	write(s.T, file, string(text))
}

// look has the board look at the project, and read what is selected.
func (s *shop) look() {
	s.looking, s.clearing = false, false // those that began before are not run here
	m, clear := s.model.clearEnded()
	next, _ := m.Update(clear())
	m, look := next.(model).look()
	next, _ = m.Update(look())
	s.model = next.(model)
	s.read()
}

// open is whether the tab of the job's session is open.
func (s *shop) open() bool {
	_, err := os.Stat(filepath.Join(s.tab, "open"))
	return err == nil
}

// press presses a key on the board, and waits for what it does.
func (s *shop) press(key string) {
	k := tea.Key{Text: key}
	switch key {
	case "enter":
		k = tea.Key{Code: tea.KeyEnter}
	case "esc":
		k = tea.Key{Code: tea.KeyEscape}
	case "down":
		k = tea.Key{Code: tea.KeyDown}
	}

	next, do := s.Update(tea.KeyPressMsg(k))
	if s.model = next.(model); do != nil && s.to == nil { // on the line for words, it only has the cursor blink
		next, _ = s.Update(do())
		s.model = next.(model)
	}

	if !s.upToDate() {
		s.read()
	}
}

// prompt has the session take what it was told.
func (s *shop) prompt() {
	s.Helper()
	s.hook(claudetest.Prompted(s.told()))
}

// put writes files in a checkout. It deletes those with no text.
func (s *shop) put(dir string, files map[string]string) {
	s.Helper()

	for name, text := range files {
		if text != "" {
			write(s.T, filepath.Join(dir, name), text)
		} else if err := os.Remove(filepath.Join(dir, name)); err != nil {
			s.Fatal(err)
		}
	}
}

func (s *shop) read() {
	s.reading = false // one that began before is not run here
	m, read := s.readSelected()
	if s.model = m; read != nil {
		next, _ := s.Update(read())
		s.model = next.(model)
	}
}

// shows checks that the board shows each text.
func (s *shop) shows(texts ...string) {
	s.Helper()

	for _, want := range texts {
		if text := s.text(); !strings.Contains(text, want) {
			s.Errorf("the board does not show %q:\n%s", want, text)
		}
	}
}

func (s *shop) text() string { return ansi.Strip(s.draw()) }

// told is what the session was told last.
func (s *shop) told() string {
	text, _ := os.ReadFile(filepath.Join(s.tab, "told"))
	return string(text)
}

func (s *shop) tree() string { return s.repo.Tree(s.job) }

func (s *shop) try(args ...string) (string, error) { return runGit(s.T, s.tree(), args...) }

// turn ends the turn of the job's session, and returns what it is told.
func (s *shop) turn() string {
	s.Helper()

	if err := os.Remove(filepath.Join(s.tab, "works")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		s.Fatal(err)
	}

	return s.hook(claudetest.Stops("Carts are listed."))
}

// begun is a shop with a job, which begin starts. The tests share what kiln did for that, and each has the job as if it
// began now, in a tab of its own.
func begun(t *testing.T, job string, begin func(*kiln.Repo) error) *shop {
	t.Helper()

	s := shopOf(t, job, func(t *testing.T, top string) {
		t.Helper()
		fixture.Copy(t, top, "shop", makeShop)

		r, err := kiln.Open(t.Context(), top)
		if err == nil {
			err = begin(r)
		}

		if err != nil {
			t.Fatal(err)
		}

		r.AwaitDetached()
	})
	s.job = job

	for _, name := range []string{"open", "works"} {
		write(t, filepath.Join(s.tab, name), "")
	}

	for _, name := range []string{"book.json", "log.jsonl"} {
		file := filepath.Join(s.repo.Top, ".git/kiln", name)

		text, err := os.ReadFile(file)
		if err != nil {
			t.Fatal(err)
		}

		now := moment.ReplaceAllLiteral(text, []byte(time.Now().Format(`"`+time.RFC3339Nano+`"`)))
		write(t, file, string(aTab.ReplaceAllLiteral(now, []byte(`"`+filepath.Base(s.tab)+`"`))))
	}

	return s
}

// build is a shop where a session builds a spec.
func build(t *testing.T) *shop {
	t.Helper()

	return begun(t, "checkout", func(r *kiln.Repo) error {
		_, err := r.Build(t.Context(), "checkout", kiln.Order{})
		return err
	})
}

// fix is a shop where a session fixes a bug.
func fix(t *testing.T) *shop {
	t.Helper()

	return begun(t, "bugs-lost-page", func(r *kiln.Repo) error {
		_, err := r.Run(t.Context(), "bugs")
		return err
	})
}

// kilnJSON is a kiln.json that names what is sensitive.
func kilnJSON(ask ...string) string {
	text, _ := json.Marshal(settings.Config{Gate: []string{"true"}, Ask: ask, Rounds: 5, Session: "true"})
	return string(text) + "\n"
}

// makeShop makes the repository of a [shop], as its developer has it before any job.
func makeShop(t *testing.T, top string) {
	t.Helper()

	s := &shop{T: t, repo: &kiln.Repo{Top: top}}
	s.git("init", "--quiet", "--template=", "-b", "main")

	for key, value := range map[string]string{"user.name": "Test", "user.email": "test@example.com",
		"commit.gpgsign": "false", "maintenance.auto": "false", "core.pager": "less"} {
		s.git("config", key, value)
	}

	if err := os.CopyFS(filepath.Join(top, ".claude/skills/kiln"), plugin.Files); err != nil {
		t.Fatal(err)
	}

	s.change("feat: sell things", map[string]string{
		".kiln/kiln.json":          kilnJSON("billing/"),
		".kiln/monitors/bugs.md":   "---\ncheck: git ls-files 'bugs/*.md'\neach: line\n---\nFix {{found}}.\n",
		theSpec:                    "# Checkout\n\nWhat the developer asked for.\n\nNot \u202eturned.\n",
		theBug:                     "# A page is lost\n\nWhat the developer asked for.\n\nNot \u202eturned.\n",
		"billing/tax.go":           tax("5"),
		"internal/auth/session.go": "package auth // old\n",
	})
}

// newShop is a project that names billing/ as sensitive.
func newShop(t *testing.T) *shop {
	t.Helper()
	return shopOf(t, "shop", makeShop)
}

func runGit(t *testing.T, dir string, args ...string) (string, error) {
	t.Helper()
	cmd := exec.CommandContext(t.Context(), "git", args...)
	cmd.Dir = dir
	// A commit hook runs the tests with GIT_DIR set, and git would then change the repository of the commit.
	cmd.Env = slices.DeleteFunc(os.Environ(), func(v string) bool { return strings.HasPrefix(v, "GIT_") })
	out, err := cmd.CombinedOutput()

	return strings.TrimSpace(string(out)), err
}

// shopOf is a shop with a copy of the repository that build makes, as [fixture.Copy] has it.
func shopOf(t *testing.T, kind string, build func(t *testing.T, top string)) *shop {
	t.Helper()

	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}

	// kiln names the tab's session after the folder.
	name := "shop-" + filepath.Base(filepath.Dir(dir))

	top := filepath.Join(dir, name)
	if err := os.Mkdir(top, 0o755); err != nil {
		t.Fatal(err)
	}

	fixture.Copy(t, top, kind, build)

	s := &shop{T: t, tab: filepath.Join(rexDir, "block:kiln-"+name)}
	if s.repo, err = kiln.Open(t.Context(), top); err != nil {
		t.Fatal(err)
	}

	t.Cleanup(s.repo.AwaitDetached)

	s.model = newModel(t.Context(), s.repo)
	s.w, s.h = 80, 24

	return s
}

// tax is a file in which one line holds the rate, two lines below the comment on it.
func tax(rate string) string {
	return "package billing\n\n\n\n// Rate is in percent.\n\nconst Rate = " + rate + "\n"
}

// withRex runs something while playRex stands in for rex.
func withRex(run func() int) int {
	dir, err := os.MkdirTemp("", "kiln-board-")
	if err != nil {
		panic(err)
	}

	defer os.RemoveAll(dir)

	rexDir = dir

	err = errors.Join(os.WriteFile(filepath.Join(dir, "rex"), []byte(playRex), 0o755),
		os.Unsetenv("KILN_BLOCK")) // the tests may run in the tab of a job
	if err != nil {
		panic(err)
	}

	return rextest.FirstOnPath(dir, run)
}

func write(t *testing.T, file, text string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(file, []byte(text), 0o755); err != nil {
		t.Fatal(err)
	}
}
