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
	"time"
)

// TestOnMakesItLook checks that a monitor which the developer turns on looks by itself, that no other then does, and
// that kiln says so of each. Where launchd does not run kiln, none is on, and the developer hears why. A script stands
// in for launchctl. It holds what launchd would run in a file, and runs it once, as launchd does.
func TestOnMakesItLook(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only macOS has launchd")
	}

	r, _ := shop(t, Config{Gate: []string{"true"}}, "")
	commit(t, r.Top, map[string]string{monitors + "/lint.md": "---\ncheck: true\n---\nFix it.\n"})
	fakeRex(t, "echo '[]'")
	home := t.TempDir() // which lacks Library/LaunchAgents, as that of a new account may
	loaded := filepath.Join(home, "loaded")
	put(t, home, "launchctl", `#!/bin/sh
case "$1" in
print) [ -e '`+loaded+`' ] ;;
bootout) [ ! -e '`+home+`/refuse' ] && rm '`+loaded+`' ;;
bootstrap)
	[ ! -e '`+home+`/refuse' ] && cp "$3" '`+loaded+`' || exit
	of() { plutil -extract "$1" raw '`+loaded+`'; }
	export KILN="$(of EnvironmentVariables.KILN)"
	cd "$(of WorkingDirectory)"
	"$(of ProgramArguments.0)" "$(of ProgramArguments.1)" "$(of ProgramArguments.2)" > "$(of StandardOutPath)" 2>&1
	exit 0 ;;
esac
`)
	// Like fish, this shell gives the command no $0 of kiln's.
	put(t, home, "shell", `#!/bin/sh
[ ! -e '`+home+`/broken' ] || { echo no such option; exit 1; }
exec /bin/sh -c "$2"
`)
	for _, name := range []string{"launchctl", "shell"} {
		if err := os.Chmod(filepath.Join(home, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}

	t.Setenv("HOME", home)
	t.Setenv("SHELL", filepath.Join(home, "shell"))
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

	left := func(after string) {
		t.Helper()
		files, err := filepath.Glob(filepath.Join(home, "Library", "LaunchAgents", "*"))
		if err != nil || len(files) > 0 {
			t.Errorf("after %s, launchd would still run kiln at the next login: %q, %v", after, files, err)
		}
	}

	// once returns a context that ends as soon as done holds, for what would go on trying.
	once := func(done func() bool) context.Context {
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		t.Cleanup(cancel)
		go func() {
			for ; ctx.Err() == nil && !done(); time.Sleep(10 * time.Millisecond) {
			}

			cancel()
		}()

		return ctx
	}

	check("a refusal")
	left("a refusal")
	if err := os.Rename(filepath.Join(home, "refuse"), filepath.Join(home, "broken")); err != nil {
		t.Fatal(err)
	}

	printed := func() bool { text, _ := os.ReadFile(r.path("tick.log")); return len(text) > 0 }
	if err := r.On(once(printed), ""); err == nil || !strings.Contains(err.Error(), "no such option") {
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
	files := filepath.Join(home, "Library", "LaunchAgents", "*")
	gone := func() bool { at, _ := filepath.Glob(files); return len(at) == 0 }
	if err := r.Off(once(gone), ""); err == nil {
		t.Error("launchd still runs kiln, and kiln off does not say so")
	}

	left("a kiln off that launchd refuses")
	if err := errors.Join(os.Remove(filepath.Join(home, "refuse")), r.On(t.Context(), "lint")); err != nil {
		t.Fatal(err)
	}

	put(t, r.dir, "book.json", "{")
	if err := r.Off(t.Context(), ""); err == nil {
		t.Error("kiln off does not say that it cannot read the book")
	}

	if _, err := os.Stat(loaded); err == nil {
		t.Error("launchd still runs kiln after kiln off, which could not read the book")
	}

	left("kiln off, which could not read the book")
}
