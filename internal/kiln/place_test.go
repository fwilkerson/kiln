package kiln

import (
	"os"
	"strings"
	"testing"

	"github.com/fwilkerson/kiln/internal/rex/rextest"
	"github.com/fwilkerson/kiln/internal/settings"
)

// TestNothingIsLeftInRex checks that kiln has the Rex session that it made end after the last tab in it closed, and
// forgets it only then. Rex says whether another tab is left there.
func TestNothingIsLeftInRex(t *testing.T) {
	for _, c := range []struct{ name, made, gone, left string }{
		{"the last tab", "session:made", "true", ""},
		{"another tab beside it", "session:made", "false", "session:made"},
		{"a session of the developer's", "", "true", ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			r, id := repoWithJob(t)
			log := rextest.Fake(t, `[ "$1" != clear ] || printf `+c.gone)

			err := r.update(t.Context(), func(b *book) error {
				b.Jobs[id].Block, b.Place = "block:1", c.made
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

			if b, err := r.read(); err != nil || b.Place != c.left {
				t.Errorf("kiln holds %q for the session it made (%v), want %q", b.Place, err, c.left)
			}
		})
	}
}

// TestPlace checks that a job's tab opens in the Rex session where the developer has the repository open, else where
// its other jobs are. Sessions are told apart by ID, since anything may rename them.
func TestPlace(t *testing.T) {
	r, other := shop(t, settings.Config{Gate: []string{"true"}}, "")
	tab := func(place, block, dir string) string {
		return `{"place":"session:` + place + `","block":"block:` + block + `","dir":"` + dir + `"}`
	}

	board := `{"place":"session:board","block":"block:board","dir":"` + r.Top + `","records":[{"app":"kiln"}]}`
	far, job, mine := tab("far", "far", t.TempDir()), tab("jobs", "job", r.Tree(other)), tab("mine", "mine", r.Top)
	for _, c := range []struct {
		name string
		tabs []string
		made string // the session that kiln made earlier
		want string
	}{
		{"nothing open", []string{far}, "", "new kiln-" + r.Name() + " "},
		{"other jobs", []string{far, job}, "", "run -s session:jobs "},
		{"the developer's own work", []string{far, job, mine}, "", "run -s session:mine "},
		{"both in one of the developer's", []string{mine, tab("both", "job", r.Tree(other)), tab("both", "own", r.Top)}, "",
			"run -s session:both "},
		{"the board", []string{mine, board}, "", "run -s session:board "},
		{"a tab that a job opened", []string{job, tab("jobs", "more", r.Tree(other)), mine}, "", "run -s session:mine "},
		{"an empty session of kiln's", []string{far}, "session:made", "run -s session:made "},
	} {
		t.Run(c.name, func(t *testing.T) {
			log := rextest.Fake(t, `case "$1 $3" in
"all "*) echo '[`+strings.Join(c.tabs, ",")+`]' ;;
"session session:made") echo '{"session_id":"session:made"}' ;;
session*) exit 3 ;;
new*) echo '{"session_id":"session:new","initial_windows":[{"block_ids":["block:new"]}]}' ;;
run*) echo '{"block_ids":["block:new"]}' ;;
esac`)

			err := r.update(t.Context(), func(b *book) error {
				b.Jobs[other].Block, b.Place = "block:job", c.made
				b.Jobs["one"] = &Job{ID: "one", State: Working}

				return nil
			})
			if err != nil {
				t.Fatal(err)
			}

			if err := r.open(t.Context(), &Job{ID: "one"}, ""); err != nil {
				t.Fatal(err)
			}

			if ran, err := os.ReadFile(log); err != nil || !strings.Contains(string(ran), "\n"+c.want) {
				t.Errorf("kiln ran this in Rex (%v), want %q in it:\n%s", err, c.want, ran)
			}

			b, err := r.read()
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
