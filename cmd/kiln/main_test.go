package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/fwilkerson/kiln/internal/hometest"
)

func TestMain(m *testing.M) { hometest.Main(m) }

// TestHelp holds kiln help's wiring, and how kiln reports a usage error. kiln help, kiln --help and kiln -h print the
// usage, then the topics, or one topic's part of kiln's docs. A usage error exits 2. Its stderr names the mistake,
// then shows the command's lines of the usage and a pointer to kiln help. A command kiln lacks gets the
// names of kiln's commands instead, and kiln hook the first line alone. kiln complete help offers the topics. kiln
// complete monitor offers kiln monitor's own commands. In a repository, kiln complete takes a command's two words, such
// as monitor add.
func TestHelp(t *testing.T) {
	scratch(t, "main")
	for _, tc := range []struct {
		args []string
		code int
		// out and said are patterns that stdout and stderr match. An empty one wants nothing printed.
		out  string
		said []string
	}{
		{args: []string{"help"}, out: `(?s)\Ausage:\n.*\n  kiln queue <name> .*\ntopics, for kiln help <topic>:\n` +
			`  all specs files presets agents `},
		{args: []string{"--help"}, out: `\Ausage:\n`},
		{args: []string{"-h"}, out: `\Ausage:\n`},
		{args: []string{"help", "gate"}, out: "# The gate\n"},
		{args: []string{"help", "gates"}, code: 2, said: []string{`\Akiln help: usage: kiln help has no topic gates, ` +
			`only all`}},
		{args: []string{"bogus"}, code: 2, said: []string{`\Akiln: unknown command bogus\ncommands: init queue fire ` +
			`status tui accept reject tend monitor doctor ledger help\nrun kiln help for what each does\n\z`}},
		{args: []string{"queue"}, code: 2, said: []string{`\Akiln queue: takes one spec's name\nusage:\n` +
			`  kiln queue <name> +queue a build of .*\nrun kiln help for every command\n\z`}},
		{args: []string{"monitor", "bogus"}, code: 2, said: []string{
			`\Akiln monitor: takes add \[<name>\|<dir>\], daemon, install, off \[<name>\], on \[<name>\], run ` +
				`\[<name>\] or show <name>\nusage:\n(  kiln monitor .*\n|   +\S.*\n)+` +
				`run kiln help for every command\n\z`,
			`(?m)^  kiln monitor add \[<name>\|<dir>\]\n +copy a monitor into`,
			`(?m)^  kiln monitor install +set up a launchd job that keeps kiln monitor daemon running`,
			`(?m)^  kiln monitor run \[<name>\]\n +run each monitor that is due`,
			`(?m)^  kiln monitor show <name> show how`}},
		{args: []string{"ledger", "--kind", "gates"}, code: 2, said: []string{`\Akiln ledger: usage: kiln ledger ` +
			`prints no kind gates, only build, run, gate, reading, finding, monitor\nusage:\n` +
			`  kiln ledger \[--kind <kind>\].*\n +print what kiln's ledger holds.*\n` +
			`run kiln help for every command\n\z`}},
		{args: []string{"ledger", "--last", "0"}, code: 2,
			said: []string{`\Akiln ledger: takes a --last of 1 or more\n`}},
		{args: []string{"hook", "--spec", "x"}, code: 2, said: []string{`\Akiln hook: usage: kiln never writes the ` +
			`arguments \["--spec" "x"\]\n\z`}},
		{args: []string{"complete", "help"}, out: "all\nspecs\nfiles\npresets\n"},
		{args: []string{"complete", "monitor"}, out: "add\ndaemon\ninstall\noff\non\nrun\nshow\n"},
		{args: []string{"complete", "monitor", "add"},
			out: "bugs\ngo/deps\ngo/docs\ngo/gate-time\ngo/suite\n"},
		{args: []string{"complete", "monitor", "run"}, out: "m\n"},
	} {
		code, out, said := runKiln(t, tc.args...)
		if len(tc.said) == 0 {
			tc.said = []string{""}
		}

		got := fmt.Sprint(code, matches(tc.out, out))
		for _, pattern := range tc.said {
			got += fmt.Sprint(" ", matches(pattern, said))
		}

		if want := fmt.Sprint(tc.code, true, strings.Repeat(" true", len(tc.said))); got != want {
			t.Errorf("kiln %s exits %d, and prints:\n%s\n%s\nwant %d, %q and %q", strings.Join(tc.args, " "), code,
				out, said, tc.code, tc.out, tc.said)
		}
	}
}

// TestNoMain holds that each command that reads main refuses with one line. It refuses so in a repository with no
// branch main, or with a main that holds no commit. The line says how to make one, and no git error follows it.
func TestNoMain(t *testing.T) {
	scratch(t, "master")
	refusal := ": refused: kiln builds on the branch main, which this repository lacks: commit to main, or run git " +
		"branch -m main\n"
	commands := [][]string{{"queue", "x"}, {"status"}, {"tui"}, {"monitor", "run", "m"}, {"complete", "queue"}}
	for _, branch := range []string{"master", "an orphan main"} {
		if branch != "master" {
			sh(t, "git checkout --quiet --orphan main")
		}

		for _, args := range commands {
			code, out, said := runKiln(t, args...)
			want := "kiln " + args[0] + refusal
			if fmt.Sprintf("%d %q %q", code, out, said) != fmt.Sprintf("1 \"\" %q", want) {
				t.Errorf("on %s, kiln %s exits %d, and prints:\n%s\n%s\nwant 1, and %q alone", branch,
					strings.Join(args, " "), code, out, said, want)
			}
		}
	}
}

// runKiln runs kiln with args, in the test's process, and answers its exit status and what it printed.
func runKiln(t *testing.T, args ...string) (code int, out, said string) {
	dir := t.TempDir()
	stdout, err := os.Create(filepath.Join(dir, "stdout"))
	if err != nil {
		t.Fatal(err)
	}

	stderr, err := os.Create(filepath.Join(dir, "stderr"))
	if err != nil {
		t.Fatal(err)
	}

	code = run(args, strings.NewReader(""), stdout, stderr)
	printed, _ := os.ReadFile(stdout.Name())
	written, _ := os.ReadFile(stderr.Name())
	return code, string(printed), string(written)
}

// matches is whether text matches pattern, or is empty for an empty pattern.
func matches(pattern, text string) bool {
	if pattern == "" {
		return text == ""
	}

	return regexp.MustCompile(pattern).MatchString(text)
}

// scratch makes a git repository, whose branch holds a kiln.json and the monitor m, and moves the test into it.
func scratch(t *testing.T, branch string) {
	t.Chdir(t.TempDir())
	sh(t, `git init --quiet -b `+branch+` && git config user.name t && git config user.email t@t && `+
		`mkdir -p .kiln/monitors/m && echo '{"gate": ["true"], "rounds": 1}' >.kiln/kiln.json && `+
		`printf '#!/bin/sh\n' >.kiln/monitors/m/check && chmod +x .kiln/monitors/m/check && git add -A && `+
		`git commit --quiet --no-verify -m start`)
}

// sh runs script in the working directory.
func sh(t *testing.T, script string) {
	if out, err := exec.Command("/bin/sh", "-c", script).CombinedOutput(); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
}
