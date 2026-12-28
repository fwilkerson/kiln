package launchd_test

import (
	"os"
	"path/filepath"
	"runtime"
	"testing"
	"time"

	"github.com/fwilkerson/kiln/internal/launchd"
	"github.com/fwilkerson/kiln/internal/launchd/launchdtest"
)

// TestStartKeepsWhatRuns checks that a job which launchd runs already is not cut off by another start of it. Where
// launchd does not let go of an old job for a changed one, the next login still brings the old one. And where the
// changed one does not begin, that the old one once did is no sign of it.
func TestStartKeepsWhatRuns(t *testing.T) {
	if runtime.GOOS != "darwin" {
		t.Skip("only macOS has launchd")
	}

	home := launchdtest.Fake(t)
	runs, sign := filepath.Join(home, "runs"), filepath.Join(home, "sign")
	job := launchd.Job{Label: "dev.kiln.test", Kiln: filepath.Join(home, "kiln"), Command: "tick", Dir: home,
		Every: time.Minute, Log: filepath.Join(home, "log")}

	if err := os.WriteFile(job.Kiln, []byte("#!/bin/sh\necho $1 >> '"+runs+"'\ntouch '"+sign+"'\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	start := func() error {
		return job.Start(t.Context(), func() error { return os.RemoveAll(sign) }, func() (bool, error) {
			_, err := os.Stat(sign)
			return err == nil, nil
		})
	}

	for range 2 {
		if err := start(); err != nil {
			t.Fatal(err)
		}
	}

	if got := read(t, runs); got != "tick\n" {
		t.Errorf("after two starts of one job, launchd ran %q, want one tick", got)
	}

	file := filepath.Join(home, "Library", "LaunchAgents", job.Label+".plist")
	was := read(t, file)
	job.Every = time.Hour

	if err := os.WriteFile(filepath.Join(home, "refuse"), nil, 0o644); err != nil {
		t.Fatal(err)
	}

	if err := start(); err == nil {
		t.Error("launchd keeps the old job, and Start does not say so")
	}

	if read(t, file) != was {
		t.Error("launchd runs the old job, and its file is that of the new one")
	}

	if err := os.Rename(filepath.Join(home, "refuse"), filepath.Join(home, "broken")); err != nil {
		t.Fatal(err)
	}

	if err := start(); err == nil {
		t.Error("the changed job does not begin, and Start does not say so")
	}
}

func read(t *testing.T, file string) string {
	t.Helper()

	text, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}

	return string(text)
}
