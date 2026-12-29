package kiln

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/fwilkerson/kiln/internal/launchd/launchdtest"
	"github.com/fwilkerson/kiln/internal/settings"
)

// TestOnMakesItLook checks that a monitor which the developer turns on looks by itself, that no other then does, and
// that kiln says so of each. The names offered for kiln on and kiln off go by the same. Where launchd does not run kiln, none is on, and the developer hears why. A script stands
// in for launchctl. It holds what launchd would run in a file, and runs it once, as launchd does.
func TestOnMakesItLook(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only macOS has launchd")
	}

	r, _ := shop(t, settings.Config{Gate: []string{"true"}}, "")
	commit(t, r.Top, map[string]string{settings.Monitors + "/lint.md": "---\ncheck: true\n---\nFix it.\n"})
	playRex(t, r, "echo '[]'")
	t.Setenv("PATH", r.env.get("PATH")) // from which the kiln that launchd starts takes its rex
	home := launchdtest.Fake(t)
	loaded := filepath.Join(home, "loaded")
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

		var on, off []string

		for _, m := range now.Monitors {
			if m.On {
				on = append(on, m.Name)
			} else {
				off = append(off, m.Name)
			}
		}

		if !slices.Equal(on, want) {
			t.Errorf("after %s, kiln shows %q as on, want %q", after, on, want)
		}

		for command, c := range map[string]struct {
			names func(context.Context) ([]Choice, error)
			want  []string
		}{"on": {r.CanTurnOn, off}, "off": {r.CanTurnOff, on}} {
			can, err := c.names(t.Context())

			var got []string
			for _, choice := range can {
				got = append(got, choice.Name)
			}

			if err != nil || !slices.Equal(got, c.want) {
				t.Errorf("after %s, kiln %s is offered %q (%v), want %q", after, command, got, err, c.want)
			}
		}

		if _, err := os.Stat(loaded); len(want) > 0 && err != nil {
			t.Errorf("after %s, launchd does not run kiln: %v", after, err)
		}
	}

	left := func(after string) {
		t.Helper()

		files, err := filepath.Glob(filepath.Join(home, "Library", "LaunchAgents", "*"))
		if err != nil || len(files) > 0 {
			t.Errorf("after %s, launchd would still run kiln at the next login: %q, %v", after, files, err)
		}
	}

	check("a refusal")
	left("a refusal")

	if err := os.Rename(filepath.Join(home, "refuse"), filepath.Join(home, "broken")); err != nil {
		t.Fatal(err)
	}

	if err := r.On(t.Context(), ""); err == nil || !strings.Contains(err.Error(), "no such option") {
		t.Errorf("the shell does not run kiln, and kiln on says %v, not what the shell printed", err)
	}

	check("a shell that does not run kiln")
	left("a shell that does not run kiln")

	if _, err := os.Stat(loaded); err == nil {
		t.Error("launchd still runs a shell that does not run kiln")
	}

	if err := os.Remove(filepath.Join(home, "broken")); err != nil {
		t.Fatal(err)
	}

	for _, c := range []struct {
		do   func() error
		name string
		on   string
	}{
		{func() error { return r.On(t.Context(), "bugs") }, "kiln on bugs", "bugs"},
		{func() error { return os.Remove(loaded) }, "launchd lost kiln", ""},
		{func() error { return r.On(t.Context(), "lint") }, "kiln on lint, where launchd lost kiln", "bugs lint"},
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

	put(t, home, "refuse", "")
	t.Setenv("SHELL", "/bin/sh")

	if err := r.On(t.Context(), "bugs"); err == nil {
		t.Error("launchd keeps the kiln of before, and kiln on does not say so")
	}

	check("a kiln on that launchd refuses", "lint")

	if files, _ := filepath.Glob(filepath.Join(home, "Library", "LaunchAgents", "*")); len(files) != 1 {
		t.Errorf("launchd still runs kiln, but would not at the next login: %q", files)
	}

	t.Setenv("SHELL", filepath.Join(home, "shell"))

	if err := r.Off(t.Context(), ""); err == nil {
		t.Error("launchd still runs kiln, and kiln off does not say so")
	}

	left("a kiln off that launchd refuses")

	if err := errors.Join(os.Remove(filepath.Join(home, "refuse")), r.Off(t.Context(), "")); err != nil {
		t.Fatal(err)
	}

	failed := make(chan error, 2)

	for _, name := range []string{"bugs", "lint"} {
		go func() { failed <- r.On(t.Context(), name) }()
	}

	if err := errors.Join(<-failed, <-failed); err != nil {
		t.Errorf("two kiln on at once: %v", err)
	}

	check("two kiln on at once", "bugs", "lint")

	put(t, r.Top, ".git/kiln/book.json", "{")

	if err := r.Off(t.Context(), ""); err == nil {
		t.Error("kiln off does not say that it cannot read the book")
	}

	if _, err := os.Stat(loaded); err == nil {
		t.Error("launchd still runs kiln after kiln off, which could not read the book")
	}

	left("kiln off, which could not read the book")
}
