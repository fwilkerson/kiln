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

// TestUnbornQuotesTheTab checks that a tab that shows three backticks does not end the quote of it.
func TestUnbornQuotesTheTab(t *testing.T) {
	if got := new(Repo).unborn("```\nboom"); !strings.HasSuffix(got, "\n````") {
		t.Errorf("unborn = %q, want a fence longer than the one in the tab", got)
	}
}
