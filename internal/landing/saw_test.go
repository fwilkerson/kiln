package landing

import (
	"reflect"
	"testing"

	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/settings"
)

// TestKilnSeesWhatLands checks what kiln notes of work as it lands: which reviews ran, and how many commits each of them
// did not see, by when it began. The work is on a newer main by then. What lands after more words is told of alone.
func TestKilnSeesWhatLands(t *testing.T) {
	t.Parallel()

	w, id := shop(t, settings.Config{Gate: []string{"true"},
		Review: []settings.Review{"/read", "/look medium"}, Rounds: 5}, "")
	tree := w.worktree(id).Dir

	begins := func(skill, args string) {
		if err := w.ReviewBegins(t.Context(), id, skill, args); err != nil {
			t.Fatal(err)
		}
	}
	ends := func(skill string) {
		if err := w.RanSkill(t.Context(), id, skill, ""); err != nil {
			t.Fatal(err)
		}
	}
	lands := func(want job.Saw) {
		t.Helper()

		tell, j := finish(t, w, id, false)
		if j.State != job.Landed {
			t.Fatalf("the job is %s (%s), and its session is told %q", j.State, j.Note, tell)
		}

		saw := *j.Saw
		saw.Base, saw.Range, saw.GateSeconds = "", "", 0

		if !reflect.DeepEqual(saw, want) {
			t.Errorf("kiln saw\n%+v, want\n%+v", saw, want)
		}
	}

	commit(t, tree, fixed)
	begins("read", "main...HEAD")
	commit(t, tree, map[string]string{"tax/a.go": "a\nb\nc\n"}) // while the review runs
	ends("read")
	begins("look", "medium main...HEAD")
	ends("look")
	commit(t, tree, map[string]string{"tax/b.go": "b\n"})
	commit(t, w.git.Top, map[string]string{"other.go": "other\n"})
	mustGit(t, tree, "rebase", "--quiet", "main")

	lands(job.Saw{Commits: 3, Files: 4, Added: 5, Deleted: 1, Folders: []string{"tax", ".", "bugs"},
		Reviews: []job.RanReview{{Review: "read", Later: 2}, {Review: "look medium", Later: 1}}})

	if err := w.Told(t.Context(), id, true); err != nil {
		t.Fatal(err)
	}

	commit(t, tree, map[string]string{"tax/c.go": "c\n"})
	begins("look", "low")
	ends("look")
	begins("read", "")
	ends("read")

	lands(job.Saw{Commits: 1, Files: 1, Added: 1, Folders: []string{"tax"},
		Reviews: []job.RanReview{{Review: "look"}, {Review: "read"}}})
}
