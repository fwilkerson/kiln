package kiln

import (
	"errors"
	"strings"
	"testing"
)

// TestQuotesHoldAnyText checks that no text can end the quote that it stands in.
func TestQuotesHoldAnyText(t *testing.T) {
	for _, c := range []struct{ got, want string }{
		{Fence("sh", "ls"), "```sh\nls\n```"},
		{Fence("", "a\n````\nb"), "`````\na\n````\nb\n`````"},
		{span("ls *"), "`ls *`"},
		{span("echo `date`"), "`` echo `date` ``"},
		{quoted("It failed", errors.New("git: *a*")), "It failed: `git: *a*`"},
		{quoted("It failed", errors.New("git:\n*a*")), "It failed: `git:`\n\n```text\ngit:\n*a*\n```"},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
}

// TestWhySessionDidNotStartQuotesTheTab checks that a tab that shows three backticks does not end the quote of it.
func TestWhySessionDidNotStartQuotesTheTab(t *testing.T) {
	if got := new(Repo).whySessionDidNotStart("```\nboom"); !strings.HasSuffix(got, "\n````") {
		t.Errorf("whySessionDidNotStart = %q, want a fence longer than the one in the tab", got)
	}
}
