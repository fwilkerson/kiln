package kiln

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/fwilkerson/kiln/internal/await"
	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/job/jobtest"
	"github.com/fwilkerson/kiln/internal/settings"
)

// TestLandingGoesOnAfterAKill checks that work lands once where kiln was killed in its gate, and that whoever waits for
// the job hears so with no other kiln about. Nothing that this gate started still runs in the next one. The session's
// worktree stays as it was throughout.
func TestLandingGoesOnAfterAKill(t *testing.T) {
	t.Parallel()
	first := filepath.Join(t.TempDir(), "first")
	// The program is in a group of its own, as mise puts each task. What started it prints for as long as that runs,
	// and so ends by itself where the test stops too soon.
	// One that ended has its number until the system has taken note, and is a Z to ps until then.
	gate := fmt.Sprintf("if [ -e '%[1]s' ]; then ! ps -o stat= -p $(cat '%[1]s') | grep -qv '^Z'; exit; fi; set -m; sleep 60 & "+
		"echo $! >'%[1]s.new'; mv '%[1]s.new' '%[1]s'; while kill -0 $!; do echo; sleep 0.01; done", first)
	r, id := shop(t, settings.Config{Gate: []string{gate}}, "")
	commit(t, r.Tree(id), fixed)

	work, err := tryGit(t.Context(), r.Tree(id), "rev-parse", "HEAD")
	if err != nil {
		t.Fatal(err)
	}

	err = r.book.Update(t.Context(), func(b *book.Book) error {
		jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) { j.Lands = work })
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}

	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}

	killed := exec.CommandContext(t.Context(), self, "land", id)
	killed.Dir = r.Top
	if err := killed.Start(); err != nil {
		t.Fatal(err)
	}

	await.Until(t, "the gate", func() bool { _, err := os.Stat(first); return err == nil })

	if err := killed.Process.Kill(); err != nil {
		t.Fatal(err)
	}

	_ = killed.Wait()

	// Only the one who waits for the job is left to look.
	ctx, cancel := await.Context(t)
	defer cancel()

	e, err := r.Wait(ctx, id, func(e book.Event) error { return errors.New("the job needs the developer: " + e.What) })
	if err != nil || e.What != string(job.Landed) {
		t.Fatalf("the wait ends with %q (%v), want %s", e.What, err, job.Landed)
	}

	r.AwaitDetached()

	j, err := r.Job(id)
	if err != nil || j.State != job.Landed || len(j.Commits) != 1 {
		t.Errorf("the job is %s with the commits %q (%v): %s", j.State, j.Commits, err, j.Note)
	}

	if now, err := tryGit(t.Context(), r.Tree(id), "rev-parse", "HEAD"); err != nil || now != work {
		t.Errorf("the session's branch is at %s, and it left it at %s (%v)", now, work, err)
	}
}
