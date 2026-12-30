package kiln

import (
	"os"
	"strings"
	"testing"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/job/jobtest"
	"github.com/fwilkerson/kiln/internal/rex"
	"github.com/fwilkerson/kiln/internal/settings"
)

// TestNothingIsLeftInRex checks that kiln has the Rex session that it made end after the last tab in it closed, and
// forgets it only then. Rex says whether another tab is left there.
func TestNothingIsLeftInRex(t *testing.T) {
	t.Parallel()

	for _, c := range []struct{ name, made, gone, left string }{
		{"the last tab", "session:made", "true", ""},
		{"another tab beside it", "session:made", "false", "session:made"},
		{"a session of the developer's", "", "true", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			r, id := repoWithJob(t)
			log := playRex(t, r, `[ "$1" != clear ] || printf `+c.gone)

			err := r.book.Update(t.Context(), func(b *book.Book) error {
				jobtest.Set(t, jobIn(t, b, id), func(j *job.Facts) { j.Block = "block:1" })
				b.Place = c.made

				return nil
			})
			if err != nil {
				t.Fatal(err)
			}

			j, err := r.Job(id)
			if err != nil {
				t.Fatal(err)
			}

			if err := r.Drop(t.Context(), j); err != nil {
				t.Fatal(err)
			}

			ran, err := os.ReadFile(log)
			if err != nil {
				t.Fatal(err)
			}

			_, after, closed := strings.Cut(string(ran), "block close -s block:1 block:1\n")
			if ends := strings.Contains(after, "clear session:made"); !closed || ends != (c.made != "") {
				t.Errorf("kiln ran this in Rex, want the tab closed, and then an end of %q:\n%s", c.made, ran)
			}

			if b, err := r.book.Read(); err != nil || b.Place != c.left {
				t.Errorf("kiln holds %q for the session it made (%v), want %q", b.Place, err, c.left)
			}
		})
	}
}

// TestPlace checks that a job's tab opens in the Rex session where the developer has the repository open, else where
// its other jobs are. The tab in which kiln runs counts as on the repository where Rex knows no folder of it, as
// while its shell starts. Sessions are told apart by ID, since anything may rename them.
func TestPlace(t *testing.T) {
	t.Parallel()
	r, other := shop(t, settings.Config{Gate: []string{"true"}}, "")
	tab := func(place, block, dir string) string {
		return `{"place":"session:` + place + `","block":"block:` + block + `","dir":"` + dir + `"}`
	}

	board := `{"place":"session:board","block":"block:board","dir":"` + r.Top + `","records":[{"app":"kiln"}]}`
	far, ours, mine := tab("far", "far", t.TempDir()), tab("jobs", "job", r.Tree(other)), tab("mine", "mine", r.Top)
	for _, c := range []struct {
		name string
		tabs []string // kiln runs in block:here
		made string   // the session that kiln made earlier
		want string
	}{
		{"nothing open", []string{far}, "", "new kiln-" + r.name() + " "},
		{"other jobs", []string{far, ours}, "", "run -s session:jobs "},
		{"the developer's own work", []string{far, ours, mine}, "", "run -s session:mine "},
		{"both in one of the developer's", []string{mine, tab("both", "job", r.Tree(other)), tab("both", "own", r.Top)}, "",
			"run -s session:both "},
		{"the tab where kiln runs", []string{far, ours, tab("here", "here", "")}, "", "run -s session:here "},
		{"a tab elsewhere, which tmux or an agent passed on", []string{tab("here", "here", t.TempDir()), ours}, "",
			"run -s session:jobs "},
		{"the board", []string{tab("here", "here", ""), mine, board}, "", "run -s session:board "},
		{"a tab that a job opened", []string{ours, tab("jobs", "more", r.Tree(other)), mine}, "", "run -s session:mine "},
		{"an empty session of kiln's", []string{far}, "session:made", "run -s session:made "},
	} {
		t.Run(c.name, func(t *testing.T) {
			log := playRex(t, r, `case "$1 $3" in
"all "*) echo '[`+strings.Join(c.tabs, ",")+`]' ;;
"session session:made") echo '{"session_id":"session:made"}' ;;
session*) exit 3 ;;
new*) echo '{"session_id":"session:new","initial_windows":[{"block_ids":["block:new"]}]}' ;;
run*) echo '{"block_ids":["block:new"]}' ;;
esac`)
			r.setenv(rex.EnvBlock, "block:here")

			err := r.book.Update(t.Context(), func(b *book.Book) error {
				jobtest.Set(t, jobIn(t, b, other), func(j *job.Facts) { j.Block = "block:job" })
				b.Place = c.made
				b.Add(jobtest.New(t, job.Facts{ID: "one", State: job.Working}))

				return nil
			})
			if err != nil {
				t.Fatal(err)
			}

			if err := r.open(t.Context(), &job.Facts{ID: "one"}, ""); err != nil {
				t.Fatal(err)
			}

			if ran, err := os.ReadFile(log); err != nil || !strings.Contains(string(ran), "\n"+c.want) {
				t.Errorf("kiln ran this in Rex (%v), want %q in it:\n%s", err, c.want, ran)
			}

			b, err := r.book.Read()
			if err != nil {
				t.Fatal(err)
			}

			made := c.made
			if strings.HasPrefix(c.want, "new ") {
				made = "session:new"
			}

			if b.Place != made {
				t.Errorf("kiln holds %q for the session it made, want %q", b.Place, made)
			}
		})
	}
}
