package kiln

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/rex/rextest"
	"github.com/fwilkerson/kiln/internal/settings"
)

// TestADropGoesOnAfterAKill checks that another kiln finishes a drop, whichever call to Rex or git the first was killed
// at once it began to take the job away.
func TestADropGoesOnAfterAKill(t *testing.T) {
	t.Parallel()

	const calls = 5 // that a drop makes

	for at := 1; at <= calls+1; at++ {
		t.Run(fmt.Sprintf("at call %d", at), func(t *testing.T) {
			t.Parallel()
			r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
			commit(t, r.Tree(id), fixed)
			change(t, r, id, func(j *job.Facts) { j.Block, j.Session = "block:1", "mine" })

			git, err := exec.LookPath("git")
			if err != nil {
				t.Fatal(err)
			}

			self, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}

			state := t.TempDir()
			// Kiln closes the tab first, so that call to Rex begins the count.
			step := fmt.Sprintf(`[ -e '%[1]s/killed' ] || {
	echo >>'%[1]s/steps'
	[ $(wc -l <'%[1]s/steps') -lt %[2]d ] || {
		: >'%[1]s/killed'; kill -9 $PPID
		while kill -0 $PPID 2>/dev/null; do :; done
		exit
	}
}
`, state, at)
			dir, log := rextest.FakeDir(t, step+`case "$1" in
block) : >'`+state+`/closed' ;;
all) [ -e '`+state+`/closed' ] || echo '`+tabThat(`"state":"working"`)+`' ;;
session) [ ! -e '`+state+`/closed' ] || exit 3; echo '{}' ;;
run|new) echo '{"block_ids":["block:2"]}' ;;
esac`)

			err = os.WriteFile(filepath.Join(dir, "git"),
				[]byte("#!/bin/sh\n[ ! -e '"+state+"/steps' ] || "+step+"exec '"+git+"' \"$@\"\n"), 0o755)
			if err != nil {
				t.Fatal(err)
			}

			kiln := func(args ...string) (string, *os.ProcessState) {
				cmd := exec.CommandContext(t.Context(), self, args...)
				cmd.Dir = r.Top
				cmd.Env = append(os.Environ(), "PATH="+dir+string(os.PathListSeparator)+os.Getenv("PATH"))
				out, _ := cmd.CombinedOutput() // which says why it failed, where it was not killed

				return string(out), cmd.ProcessState
			}

			out, ended := kiln("drop", id)
			if killed := !ended.Exited(); killed != (at <= calls) || out != "" {
				t.Fatalf("the drop is killed: %t, and prints %q. Want it killed at each of its %d calls", killed, out, calls)
			}

			put(t, state, "killed", "")

			if out, _ := kiln("tick"); out != "" {
				t.Error(out)
			}

			if _, err := r.Job(id); err == nil {
				change(t, r, id, func(j *job.Facts) { j.Changed = j.Changed.Add(-2 * lingerTime) })
			}

			if out, _ := kiln("tick"); out != "" {
				t.Error(out)
			}

			if _, err := os.Stat(filepath.Join(state, "closed")); err != nil {
				t.Error("the tab is still open")
			}

			ran, err := os.ReadFile(log)
			if err != nil || strings.Contains(string(ran), "KILN_JOB="+id) {
				t.Errorf("a tab opened for the job (%v). Rex ran:\n%s", err, ran)
			}

			b, err := r.book.Read()
			if err != nil {
				t.Fatal(err)
			}

			if len(b.Jobs()) > 0 || r.worktree(id).Exists() {
				t.Errorf("the jobs are %v, and the worktree is there: %t, want neither", b.Jobs(), r.worktree(id).Exists())
			}

			if _, err := tryGit(t.Context(), r.Top, "rev-parse", "--verify", job.Branch(id)); err == nil {
				t.Error("the branch is still there")
			}

			if left := b.Watch("bugs").Dropped; !slices.Equal(left, []string{"bugs/gone.md"}) {
				t.Errorf("the monitor leaves %q alone, want what the job was for", left)
			}

			events, err := r.book.Log()
			if err != nil {
				t.Fatal(err)
			}

			drops := 0

			for _, e := range events {
				if e.What == string(job.Dropped) {
					drops++
				}
			}

			if drops != 1 {
				t.Errorf("the log tells of %d drops, want one", drops)
			}
		})
	}
}

// TestADroppedJobDoesNothingMore checks that a job which kiln has yet to take away takes no words, such as of a spec
// that changed, and that its session takes no report from main.
func TestADroppedJobDoesNothingMore(t *testing.T) {
	t.Parallel()

	r, id := repoWithJob(t)
	change(t, r, id, func(j *job.Facts) { j.State = job.Dropped })

	if err := r.Say(t.Context(), id, "Go on."); !errors.Is(err, job.ErrDropped) {
		t.Errorf("words to it give %v, want %v", err, job.ErrDropped)
	}

	if err := r.Done(t.Context(), id, "no bug"); !errors.Is(err, job.ErrDropped) {
		t.Errorf("kiln done gives %v, want %v", err, job.ErrDropped)
	}

	if _, err := r.git.MainFile(t.Context(), "bugs/gone.md"); err != nil {
		t.Errorf("main lacks the report: %v", err)
	}
}
