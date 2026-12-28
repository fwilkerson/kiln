package kiln

import (
	"strings"
	"testing"
)

// TestWhySessionDidNotStartQuotesTheTab checks that a tab that shows three backticks does not end the quote of it.
func TestWhySessionDidNotStartQuotesTheTab(t *testing.T) {
	if got := new(Repo).whySessionDidNotStart("```\nboom"); !strings.HasSuffix(got, "\n````") {
		t.Errorf("whySessionDidNotStart = %q, want a fence longer than the one in the tab", got)
	}
}
