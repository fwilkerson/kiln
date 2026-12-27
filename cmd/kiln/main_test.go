package main

import (
	"io"
	"strings"
	"testing"
)

// TestOffComesFirst checks that kiln off works as the first command of kiln's in a clone.
func TestOffComesFirst(t *testing.T) {
	top := repository(t)
	put(t, top+"/.kiln/monitors/tidy.md", "Tidy up.\n", 0o644)
	sh(t, top, cleanEnv(), "git add --all; git commit --quiet -m first")
	t.Chdir(top)
	if err := run(t.Context(), []string{"off", "tidy"}, io.Discard); err != nil {
		t.Error(err)
	}
}

// TestOffWhereKilnCannotWork checks that kiln off gets past what the other commands need. Otherwise nothing would stop
// the schedule of a repository whose main has another name by now.
func TestOffWhereKilnCannotWork(t *testing.T) {
	top := repository(t)
	sh(t, top, cleanEnv(), "git commit --quiet --allow-empty -m first; git branch -m trunk")
	t.Chdir(top)
	for command, want := range map[string]string{
		"off": "main holds no .kiln/monitors/bugs.md",
		"on":  "no commit there",
	} {
		err := run(t.Context(), []string{command, "bugs"}, io.Discard)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("kiln %s bugs gives %v, want %q in it", command, err, want)
		}
	}
}
