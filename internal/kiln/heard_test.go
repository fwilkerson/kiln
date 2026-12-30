package kiln

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fwilkerson/kiln/internal/await"
	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/claude/claudetest"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/job/jobtest"
	"github.com/fwilkerson/kiln/internal/rex"
	"github.com/fwilkerson/kiln/internal/settings"
)

// TestASessionHearsAfterAKill checks that a session hears once why its work was refused where kiln was killed as it was
// about to say so, and that the developer is not asked for anything until the session had its chance.
func TestASessionHearsAfterAKill(t *testing.T) {
	t.Parallel()

	for name, tab := range map[string]string{
		"an open tab":  tabThat(`"state":"idle",` + stamped(time.Hour)),
		"a closed tab": "[]",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r, id := shop(t, settings.Config{Gate: []string{"echo page.go:7 is wrong; exit 1"}, Rounds: 5}, "")
			commit(t, r.Tree(id), fixed)

			work, err := r.worktree(id).Head(t.Context())
			if err != nil {
				t.Fatal(err)
			}

			change(t, r, id, func(j *job.Facts) { j.Block, j.Session, j.Lands = "block:1", "mine", work })

			// The first call to Rex is the one that tells the session.
			killed, busy := filepath.Join(t.TempDir(), "killed"), filepath.Join(t.TempDir(), "busy")
			log := playRex(t, r, `[ -e '`+killed+`' ] || {
	: >'`+killed+`'; kill -9 $PPID
	while kill -0 $PPID 2>/dev/null; do :; done
	exit
}
case "$1" in
all) if [ -e '`+busy+`' ]; then . '`+busy+`'; else echo '`+tab+`'; fi ;;
screen) printf '`+claudetest.Input("%s")+`' "$(cat "$0.typed" 2>/dev/null)" ;;
send) printf %s "$6" | tr -d '\033' | sed 's/\[20[01]~//g' >"$0.typed" ;;
run|new) echo '{"block_ids":["block:2"]}' ;;
esac`)
			heard := func() int {
				ran, err := os.ReadFile(log)
				if err != nil {
					t.Fatal(err)
				}

				if strings.Contains(string(ran), cutOff) {
					t.Errorf("the session hears that it was cut off. Rex ran:\n%s", ran)
				}

				return strings.Count(string(ran), voice+"The gate failed")
			}

			self, err := os.Executable()
			if err != nil {
				t.Fatal(err)
			}

			ctx, cancel := await.Context(t)
			defer cancel()

			land := exec.CommandContext(ctx, self, "land", id)
			land.Dir, land.Env = r.Top, r.env

			if err := land.Run(); err == nil || land.ProcessState.Exited() || ctx.Err() != nil {
				t.Fatalf("kiln ended by itself or hung (%v), want it killed as it calls Rex", err)
			}

			tick(t, r)

			if heard() != 0 {
				t.Error("another kiln told the session while the first might still be at it")
			}

			change(t, r, id, func(j *job.Facts) { j.Changed = j.Changed.Add(-2 * lingerTime) })

			if jobs, _, err := r.jobs(t.Context()); err != nil || jobs[0].Waits() {
				t.Errorf("the job needs the developer for %q (%v), want kiln to go on with it", jobs[0].Needs(), err)
			}

			// Kiln's words would be the answer to a question, and Rex may take a while after a restart.
			for _, all := range []string{"echo '" + tabThat(`"state":"`+rex.Blocked+`"`) + "'", "exit 1"} {
				if err := os.WriteFile(busy, []byte(all), 0o600); err != nil {
					t.Fatal(err)
				}

				_ = r.Settle(t.Context()) // which says that Rex fails

				r.AwaitDetached()

				if j, err := r.Job(id); err != nil || j.State != job.Working || heard() != 0 {
					t.Errorf("where Rex runs %s, the job is %s (%v), or its session heard kiln", all, j.State, err)
				}
			}

			if err := os.Remove(busy); err != nil {
				t.Fatal(err)
			}

			tick(t, r)
			tick(t, r)

			if n := heard(); n != 1 {
				t.Errorf("the session heard %d times why its work was refused, want once", n)
			}

			if err := r.Hook(t.Context(), id, strings.NewReader(claudetest.Stops("done").In("mine").String()), new(bytes.Buffer)); err != nil {
				t.Fatal(err)
			}

			if j, err := r.Job(id); err != nil || j.State != job.Stuck {
				t.Errorf("after a turn with no fix, the job is %s (%v), want it to wait for the developer", j.State, err)
			}
		})
	}
}

// TestOneKilnTellsTheSession checks that a session hears once why its work was refused, however long Rex takes to open
// its tab. Meanwhile the board looks each second for what a killed kiln left unsaid.
func TestOneKilnTellsTheSession(t *testing.T) {
	t.Parallel()
	r, id := shop(t, settings.Config{Gate: []string{"true"}}, "")
	change(t, r, id, func(j *job.Facts) {
		j.Session, j.Unsaid, j.Changed = "mine", &job.Unsaid{Tell: "Mend it."}, time.Now().Add(-2*lingerTime)
	})

	slow, goOn := filepath.Join(t.TempDir(), "slow"), filepath.Join(t.TempDir(), "go")
	log := playRex(t, r, `if mkdir '`+slow+`' 2>/dev/null; then until [ -e '`+goOn+`' ]; do sleep 0.01; done; fi
case "$1" in
all) echo '[]' ;;
run|new) echo '{"block_ids":["block:2"]}' ;;
esac`)
	told := make(chan error, 1)

	go func() { told <- r.Land(t.Context(), id) }()

	await.Until(t, "the first kiln's call of Rex", func() bool { _, err := os.Stat(slow); return err == nil })

	board := opened(t, r.Top)
	board.env, board.rex = r.env, rex.NewServerOf(filepath.Join(filepath.Dir(log), "rex"))
	if err := board.Settle(t.Context()); err != nil {
		t.Error(err)
	}

	board.AwaitDetached()
	put(t, filepath.Dir(goOn), "go", "")

	if err := <-told; err != nil {
		t.Error(err)
	}

	if ran, err := os.ReadFile(log); err != nil || strings.Count(string(ran), "Mend it.") != 1 {
		t.Errorf("want the session told once (%v). Rex ran:\n%s", err, ran)
	}
}

// change puts a job in another state.
func change(t *testing.T, r *Repo, id string, to func(*job.Facts)) {
	t.Helper()

	err := r.book.Update(t.Context(), func(b *book.Book) error {
		jobtest.Set(t, jobIn(t, b, id), to)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// tick has another kiln look, and returns once all that it started is done.
func tick(t *testing.T, r *Repo) {
	t.Helper()

	if err := r.Tick(t.Context()); err != nil {
		t.Error(err)
	}

	r.AwaitDetached()
}
