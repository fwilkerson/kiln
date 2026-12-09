package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fwilkerson/kiln/internal/hometest"
)

func TestMain(m *testing.M) { hometest.Main(m) }

// TestHelp holds kiln help's wiring. It prints the usage, then the topics, or one topic's part of kiln's docs. It
// refuses a topic the docs lack as a usage error, and kiln complete help offers the topics. kiln complete monitor
// offers kiln monitor's own commands. In a repository, kiln complete takes a command's two words, such as monitor add.
func TestHelp(t *testing.T) {
	for _, tc := range []struct {
		args        []string
		code        int
		out, stderr string
		// repo runs kiln in a scratch repository, whose main holds the monitor m.
		repo bool
	}{
		{args: []string{"help"}, out: "\ntopics, for kiln help <topic>:\n  all specs files presets agents "},
		{args: []string{"help", "gate"}, out: "# The gate\n"},
		{args: []string{"help", "gates"}, code: 2, stderr: "kiln help: usage: kiln help has no topic gates, only all"},
		{args: []string{"complete", "help"}, out: "all\nspecs\nfiles\npresets\n"},
		{args: []string{"complete", "monitor"}, out: "add\ndaemon\ninstall\noff\non\nrun\nshow\n"},
		{args: []string{"complete", "monitor", "add"}, out: "bugs\ngo/deps\ngo/docs\ngo/gate-time\ngo/suite\n", repo: true},
		{args: []string{"complete", "monitor", "run"}, out: "m\n", repo: true},
	} {
		dir := t.TempDir()
		if tc.repo {
			scratch(t)
		}

		stdout, err := os.Create(filepath.Join(dir, "stdout"))
		if err != nil {
			t.Fatal(err)
		}

		stderr, err := os.Create(filepath.Join(dir, "stderr"))
		if err != nil {
			t.Fatal(err)
		}

		code := run(tc.args, strings.NewReader(""), stdout, stderr)
		out, _ := os.ReadFile(stdout.Name())
		said, _ := os.ReadFile(stderr.Name())
		got := fmt.Sprint(code, strings.Contains(string(out), tc.out), strings.Contains(string(said), tc.stderr))
		if got != fmt.Sprint(tc.code, true, true) {
			t.Errorf("kiln %s exits %d, and prints:\n%s\n%s\nwant %d, %q and %q", strings.Join(tc.args, " "), code,
				out, said, tc.code, tc.out, tc.stderr)
		}
	}
}

// scratch makes a git repository, whose main holds a kiln.json and the monitor m, and moves the test into it.
func scratch(t *testing.T) {
	repo := t.TempDir()
	cmd := exec.Command("/bin/sh", "-c", `git init --quiet -b main && git config user.name t && `+
		`git config user.email t@t && mkdir -p .kiln/monitors/m && `+
		`echo '{"gate": ["true"], "rounds": 1}' >.kiln/kiln.json && printf '#!/bin/sh\n' >.kiln/monitors/m/check && `+
		`chmod +x .kiln/monitors/m/check && git add -A && git commit --quiet --no-verify -m start`)
	cmd.Dir = repo
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}

	t.Chdir(repo)
}
