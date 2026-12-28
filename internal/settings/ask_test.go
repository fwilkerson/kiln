package settings

import (
	"os/exec"
	"slices"
	"strings"
	"testing"

	"github.com/fwilkerson/kiln/internal/git"
)

// TestSensitiveInAnySpelling checks that no file gets past the developer by the spelling of its name. A Mac's disk takes
// .Claude/ for .claude/, and é for e with a combining accent.
func TestSensitiveInAnySpelling(t *testing.T) {
	t.Parallel()

	for file, name := range map[string]string{
		".Claude/settings.json":    ".claude",
		"billing/tax.go":           "Billing/",
		"caf\xc3\xa9/tax.go":       "cafe\xcc\x81/", // both are shown as café
		"CAF\xc3\x89/tax.go":       "cafe\xcc\x81/",
		"\xc5\xbfrc/tax.go":        "src/", // a long s
		"stra\xc3\x9fe/tax.go":     "STRASSE/",
		"\xe1\x8e\xa0/tax.go":      "\xea\xad\xb0/",      // one Cherokee letter in both cases
		"a\xcd\x85\xcc\x81/tax.go": "a\xcc\x81\xce\xb9/", // two accents, one of which has a letter as its other case
	} {
		if !Under(file, name) {
			t.Errorf("%+q is not under %+q", file, name)
		}
	}

	for file, name := range map[string]string{"cafe/tax.go": "caf\xc3\xa9/", "billings/tax.go": "billing/"} {
		if Under(file, name) {
			t.Errorf("%+q is under %+q", file, name)
		}
	}
}

// TestSymlinksInTwoSpellingsBothLead checks that work waits behind each of two symlinks whose names a Mac's disk takes
// for the same. git holds both, such as where they were committed on Linux.
func TestSymlinksInTwoSpellingsBothLead(t *testing.T) {
	t.Parallel()

	top := t.TempDir()
	run := func(stdin string, args ...string) {
		cmd := exec.CommandContext(t.Context(), "git", args...)
		cmd.Dir, cmd.Stdin = top, strings.NewReader(stdin)

		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %s: %v\n%s", args, err, out)
		}
	}

	run("", "init", "--quiet", "-b", "main")
	run("commit refs/heads/main\ncommitter Test <test@example.com> 0 +0000\ndata 0\n"+
		"M 120000 inline stra\xc3\x9fe\ndata 5\nrates\nM 120000 inline strasse\ndata 7\nbilling\n",
		"fast-import", "--quiet")

	repo, err := git.Find(t.Context(), top)
	if err != nil {
		t.Fatal(err)
	}

	names, err := Config{Ask: []string{"strasse/tax.go"}}.Sensitive(t.Context(), repo, "main")
	if err != nil || !slices.Contains(names, "rates/tax.go") || !slices.Contains(names, "billing/tax.go") {
		t.Errorf("work waits where it changes %q (%v), want what both symlinks lead to", names, err)
	}
}
