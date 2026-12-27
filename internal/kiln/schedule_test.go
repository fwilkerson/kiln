package kiln

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// TestOnMakesItLook checks that a monitor which the developer turns on looks by itself, that no other then does, and
// that kiln says so of each. A script stands in for launchctl, and holds what launchd would run in a file.
func TestOnMakesItLook(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only macOS has launchd")
	}

	r, _ := shop(t, Config{Gate: []string{"true"}}, "")
	commit(t, r.Top, map[string]string{monitors + "/lint.md": "---\ncheck: true\n---\nFix it.\n"})
	fakeRex(t, "echo '[]'")
	home := t.TempDir()
	if err := os.MkdirAll(filepath.Join(home, "Library", "LaunchAgents"), 0o755); err != nil {
		t.Fatal(err)
	}

	loaded := filepath.Join(home, "loaded")
	put(t, home, "launchctl", `#!/bin/sh
case "$1" in
print) [ -e '`+loaded+`' ] ;;
bootout) rm '`+loaded+`' ;;
bootstrap) [ ! -e '`+home+`/refuse' ] && cp "$3" '`+loaded+`' ;;
esac
`)
	if err := os.Chmod(filepath.Join(home, "launchctl"), 0o755); err != nil {
		t.Fatal(err)
	}

	t.Setenv("HOME", home)
	t.Setenv("PATH", home+string(os.PathListSeparator)+os.Getenv("PATH"))
	put(t, home, "refuse", "")
	if err := r.On(t.Context(), ""); err == nil {
		t.Error("launchd refuses to run kiln, and kiln on does not say so")
	}

	check := func(after string, want ...string) {
		t.Helper()
		now, err := r.Now(t.Context())
		if err != nil {
			t.Fatal(err)
		}

		var on []string
		for _, m := range now.Monitors {
			if m.On {
				on = append(on, m.Name)
			}
		}

		if !slices.Equal(on, want) {
			t.Errorf("after %s, kiln shows %q as on, want %q", after, on, want)
		}

		if _, err := os.Stat(loaded); len(want) > 0 && err != nil {
			t.Errorf("after %s, launchd does not run kiln: %v", after, err)
		}
	}

	check("a refusal")
	if err := os.Remove(filepath.Join(home, "refuse")); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		do   func() error
		name string
		on   string
	}{
		{func() error { return r.On(t.Context(), "bugs") }, "kiln on bugs", "bugs"},
		{func() error { return errors.Join(os.Remove(loaded), r.On(t.Context(), "lint")) },
			"kiln on lint, where launchd lost kiln", "bugs lint"},
		{func() error { return r.Off(t.Context(), "bugs") }, "kiln off bugs", "lint"},
		{func() error { return r.On(t.Context(), "") }, "kiln on", "bugs lint"},
		{func() error { return r.Off(t.Context(), "") }, "kiln off", ""},
		{func() error { return r.On(t.Context(), "lint") }, "kiln on lint, after kiln off", "lint"},
	} {
		if err := c.do(); err != nil {
			t.Errorf("%s: %v", c.name, err)
		}

		check(c.name, strings.Fields(c.on)...)
	}

	put(t, r.dir, "book.json", "{")
	if err := r.Off(t.Context(), ""); err == nil {
		t.Error("kiln off does not say that it cannot read the book")
	}

	if _, err := os.Stat(loaded); err == nil {
		t.Error("launchd still runs kiln after kiln off, which could not read the book")
	}
}
