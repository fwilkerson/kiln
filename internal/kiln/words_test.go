package kiln

import (
	"slices"
	"strings"
	"testing"

	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/report"
	"github.com/fwilkerson/kiln/internal/settings"
)

// TestFirst checks that a session that never started is still told its job, whatever opens its tab again.
func TestFirst(t *testing.T) {
	for _, c := range []struct{ session, words, want string }{
		{"", "", "Fix it.\n\nCommit it."},
		{"", cutOff, "Fix it.\n\nCommit it."},
		{"", "Hurry.", "Fix it.\n\nCommit it.\n\nHurry."},
		{"abc", "", ""},
		{"abc", cutOff, cutOff},
	} {
		j := job.Facts{Prompt: "Fix it.", Terms: "Commit it.", Session: c.session}
		if got := openingPrompt(&j, c.words); got != c.want {
			t.Errorf("the session %q, opened with %q, is told %q, want %q", c.session, c.words, got, c.want)
		}
	}
}

// TestReportIsReadAsAsked checks that kiln finds each part of a report in the form in which it asks for them.
func TestReportIsReadAsAsked(t *testing.T) {
	var got []string
	for _, i := range report.Read(askReport).Items {
		got = append(got, string(i.Kind)+" "+i.By+" "+i.Why)
	}

	want := []string{"left <review> <reason>", "changed  <reason>", "filed <review> ", "fixed <review> ", "clean <review> ",
		"tried  "}
	if !slices.Equal(got, want) {
		t.Errorf("kiln asks for\n%s\nand finds %q, want %q", askReport, got, want)
	}
}

// TestReviews checks that a session is asked for each review that kiln.json names, in the same order.
func TestReviews(t *testing.T) {
	c := settings.Config{Review: []settings.Review{"/legible", "/code-review medium"}}
	build := job.Task{From: "checkout", Spec: true, Source: settings.Specs + "/checkout.md"}
	fix := job.Task{From: "bugs"}

	got, want := askReviews(c, "abc", fix),
		"1. `legible` with the args `abc...HEAD`\n2. `code-review` with the args `medium abc...HEAD`\n"
	if !strings.Contains(got, want) {
		t.Errorf("a fix is told %q, want %q in it", got, want)
	}

	if got, want := askReviews(c, "abc", build), settings.Specs+"/checkout.md"; !strings.Contains(got, want) {
		t.Errorf("a build is told %q, want its spec %s in it", got, want)
	}
}
