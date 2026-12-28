package plain

import (
	"errors"
	"testing"
)

// TestQuotesHoldAnyText checks that no text can end the quote that it stands in.
func TestQuotesHoldAnyText(t *testing.T) {
	for _, c := range []struct{ got, want string }{
		{Fence("sh", "ls"), "```sh\nls\n```"},
		{Fence("", "a\n````\nb"), "`````\na\n````\nb\n`````"},
		{CodeSpan("ls *"), "`ls *`"},
		{CodeSpan("echo `date`"), "`` echo `date` ``"},
		{ErrorNote("It failed", errors.New("git: *a*")), "It failed: `git: *a*`"},
		{ErrorNote("It failed", errors.New("git:\n*a*")), "It failed: `git:`\n\n```text\ngit:\n*a*\n```"},
	} {
		if c.got != c.want {
			t.Errorf("got %q, want %q", c.got, c.want)
		}
	}
}
