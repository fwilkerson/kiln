package kiln

import (
	"strings"
	"testing"

	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/settings"
)

// TestFirst checks that a session that never started is still told its job, whatever opens its tab again.
func TestFirst(t *testing.T) {
	for _, c := range []struct{ session, words, want string }{
		{"", "", "Fix it."},
		{"", cutOff, "Fix it."},
		{"", "Hurry.", "Fix it.\n\nHurry."},
		{"abc", "", ""},
		{"abc", cutOff, cutOff},
	} {
		j := job.Facts{Prompt: "Fix it.", Session: c.session}
		if got := openingPrompt(&j, c.words); got != c.want {
			t.Errorf("the session %q, opened with %q, is told %q, want %q", c.session, c.words, got, c.want)
		}
	}
}

// TestReview checks that a session is asked for the review that kiln.json names.
func TestReview(t *testing.T) {
	c := settings.Config{Review: "/code-review medium"}
	build := job.Task{From: "checkout", Spec: true, Source: settings.Specs + "/checkout.md"}
	fix := job.Task{From: "bugs"}

	got, want := askReview(c, "abc", fix), "`code-review` on it with the args `medium abc...HEAD`."
	if !strings.Contains(got, want) {
		t.Errorf("a fix is told %q, want %q in it", got, want)
	}

	if got, want := askReview(c, "abc", build), settings.Specs+"/checkout.md"; !strings.Contains(got, want) {
		t.Errorf("a build is told %q, want its spec %s in it", got, want)
	}
}
