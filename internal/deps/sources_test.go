package deps

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"golang.org/x/mod/modfile"
)

// TestActionsInEachForm checks that the version of an action is read from its tag, or from the comment beside its
// commit, and that a refusal of GitHub's is an error.
func TestActionsInEachForm(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	const commit = "3d3c42e5aac5ba805825da76410c181273ba90b1"
	put(t, dir+"/.github/workflows/ci.yml", `jobs:
  test:
    steps:
      - uses: acme/pinned@`+commit+` # since 2026-01-05 (v4.0.0)
      - name: Tagged
        uses: "acme/tagged/sub/folder@v4"
      - uses: acme/tagged@v5.0.1
      - uses: acme/branch@main
      - uses: ./local
      - uses: docker://alpine:3
`)

	l := look{dir: dir, web: &http.Client{Transport: answers(func(string) (int, string) {
		return http.StatusOK, `[{"tag_name": "v6.0.0", "published_at": "2026-12-27T00:00:00Z"},
			{"tag_name": "v5.0.2", "published_at": "2026-11-27T00:00:00Z", "prerelease": true},
			{"tag_name": "v5.0.1", "published_at": "2026-11-27T00:00:00Z"}]`
	})}}

	all, err := l.actions(t.Context())
	if err != nil {
		t.Fatal(err)
	}

	var got []string

	for _, d := range all {
		if r, _ := d.raise(now, nil); r != nil {
			got = append(got, r.String())
		}
	}

	if want := []string{"acme/pinned v5.0.1 (.github/workflows/ci.yml has v4.0.0)",
		"acme/tagged v5.0.1 (.github/workflows/ci.yml has v4)"}; !slices.Equal(got, want) {
		t.Errorf("it raises %q, want %q", got, want)
	}

	l.web.Transport = answers(func(string) (int, string) { return http.StatusForbidden, "rate limit exceeded" })
	if all, err := l.actions(t.Context()); err == nil || !strings.Contains(err.Error(), "acme/pinned") {
		t.Errorf("where GitHub refuses, it finds %v (%v), want an error that names the action", all, err)
	}
}

// TestCommandOfTheProject checks a project that has none of the files kiln knows, and a command of its own.
func TestCommandOfTheProject(t *testing.T) {
	t.Parallel()
	dir := t.TempDir()

	if text, err := exec.CommandContext(t.Context(), "git", "init", "--quiet", dir).CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, text)
	}

	if lines, err := Find(t.Context(), dir, ""); err != nil || len(lines) > 0 {
		t.Errorf("with nothing to look at, it finds %q (%v), want nothing", lines, err)
	}

	put(t, dir+"/"+LeftOut, `{"postgres 18.2": "waits for the new server"}`)

	const also = "echo 'postgres 18.2 (versions.txt has 18.1)'; echo 'redis 9.1 (versions.txt has 9.0)'"

	lines, err := Find(t.Context(), dir, also)
	if want := []string{"redis 9.1 (versions.txt has 9.0)"}; err != nil || !slices.Equal(lines, want) {
		t.Errorf("it finds %q (%v), want %q", lines, err, want)
	}

	if lines, err := Find(t.Context(), dir, "false | cat"); err == nil {
		t.Errorf("where the command fails, it finds %q, want an error", lines)
	}

	put(t, dir+"/"+LeftOut, `{"redis 9.1": ""}`)

	if _, err := Find(t.Context(), dir, also); err == nil {
		t.Error("it takes a note without a reason")
	}
}

// TestGoInBothFiles checks that go.mod and mise.toml get the same Go, and that an older one, which mise.toml keeps beside
// that, stays.
func TestGoInBothFiles(t *testing.T) {
	t.Parallel()

	releases := []release{out("1.27.5", 30)}
	modules := []dependency{{name: goName, uses: []use{at(goFile, "1.27.2")}, releases: releases}}
	tools := []dependency{
		{name: goName, uses: []use{at(miseFile, "1.26.1")}, releases: releases, flawsOnly: true},
		{name: goName, uses: []use{at(miseFile, "1.27.4")}, releases: releases},
	}

	var got []string

	for _, d := range mergeGo(modules, tools) {
		if r, _ := d.raise(now, nil); r != nil {
			got = append(got, r.String())
		}
	}

	if want := []string{"go 1.27.5 (go.mod has 1.27.2, mise.toml has 1.27.4)"}; !slices.Equal(got, want) {
		t.Errorf("it raises %q, want %q", got, want)
	}
}

// TestModulesThatTheProjectChose checks which modules get a newer version: those that go.mod requires itself, and the
// one of a tool, which go.mod marks as indirect. A proxy that does not answer is an error.
func TestModulesThatTheProjectChose(t *testing.T) {
	dir, proxy := t.TempDir(), t.TempDir()

	for _, module := range []string{"direct", "indirect", "replaced", "tool"} {
		for version, days := range map[string]int{"v1.0.0": 60, "v1.1.0": 30} {
			name := proxy + "/example.com/" + module + "/@v/" + version
			put(t, name+".mod", "module example.com/"+module+"\n")
			put(t, name+".info", fmt.Sprintf(`{"Version": %q, "Time": %q}`, version,
				now.AddDate(0, 0, -days).Format(time.RFC3339)))
		}

		put(t, proxy+"/example.com/"+module+"/@v/list", "v1.0.0\nv1.1.0\n")
	}

	const text = `module example.com/shop

go 1.21

require (
	example.com/direct v1.0.0
	example.com/replaced v1.0.0
	example.com/indirect v1.0.0 // indirect
	example.com/tool v1.0.0 // indirect
)

replace example.com/replaced => ./replaced

tool example.com/tool/cmd/draw
`

	put(t, dir+"/go.mod", text)
	put(t, dir+"/replaced/go.mod", "module example.com/replaced\n")

	for name, value := range map[string]string{"GOPROXY": "file://" + proxy, "GOSUMDB": "off", "GOWORK": "off",
		"GOTOOLCHAIN": "local", "GOFLAGS": "-modcacherw", "GOMODCACHE": t.TempDir()} {
		t.Setenv(name, value)
	}

	l := look{dir: dir}
	if _, _, err := l.run(t.Context(), nil, "go", "list", "-mod=mod", "-m", "all"); err != nil { // writes go.sum
		t.Fatal(err)
	}

	mod, err := modfile.Parse(goFile, []byte(text), nil)
	if err != nil {
		t.Fatal(err)
	}

	all, err := l.listModules(t.Context(), required(mod))
	if err != nil {
		t.Fatal(err)
	}

	var got []string

	for _, d := range all {
		if r, _ := d.raise(now, nil); r != nil {
			got = append(got, r.String())
		}
	}

	if want := []string{"example.com/direct v1.1.0 (go.mod has v1.0.0)", "example.com/tool v1.1.0 (go.mod has v1.0.0)"}; !slices.Equal(got, want) {
		t.Errorf("it raises %q, want %q", got, want)
	}

	t.Setenv("GOPROXY", "off")

	if all, err := l.listModules(t.Context(), required(mod)); err == nil {
		t.Errorf("without a proxy, it finds %v, want an error", all)
	}
}

// TestOldMajorVersionIsNoUpdate checks that a module stays at its newest version where an old one has a higher number, of
// a time when the module had no go.mod.
func TestOldMajorVersionIsNoUpdate(t *testing.T) {
	t.Parallel()

	m := goModule{Version: "v1.6.0", Versions: []string{"v1.6.0", "v2.0.0+incompatible"}}
	if got := m.newer(); len(got) > 0 {
		t.Errorf("from %s it goes to %q", m.Version, got)
	}

	m.Update = &goModule{Version: "v2.0.0+incompatible"}
	if got := m.newer(); len(got) != 1 {
		t.Errorf("where go offers it, it goes to %q", got)
	}
}

// TestScanTellsWhatTheCodeReaches checks that only a vulnerability in a function that the code calls counts, and that
// a version with the fix of its own line is known for one.
func TestScanTellsWhatTheCodeReaches(t *testing.T) {
	t.Parallel()

	reached, err := readScan(`{"config": {}}
{"osv": {"id": "GO-1", "affected": [{"package": {"name": "stdlib"}, "ranges": [{"type": "SEMVER", "events":
	[{"introduced": "0"}, {"fixed": "1.26.12"}, {"introduced": "1.27.0-0"}, {"fixed": "1.27.5"}]}]}]}}
{"osv": {"id": "GO-2", "affected": []}}
{"finding": {"osv": "GO-1", "trace": [{"module": "stdlib", "package": "net/http", "function": "Serve"}]}}
{"finding": {"osv": "GO-1", "trace": [{"module": "stdlib", "package": "net/http", "function": "Close"}]}}
{"finding": {"osv": "GO-2", "trace": [{"module": "example.com/mail", "package": "example.com/mail"}]}}`)
	if err != nil || len(reached) != 1 || len(reached["stdlib"]) != 1 {
		t.Fatalf("the code reaches %v (%v), want GO-1 alone", reached, err)
	}

	for text, want := range map[string]bool{"1.26.11": true, "1.26.12": false, "1.27.4": true, "1.27.5": false} {
		if got, _ := reached["stdlib"][0].in(out(text, 0).version); got != want {
			t.Errorf("%s has GO-1: %t, want %t", text, got, want)
		}
	}
}

// TestToolsThatMiseCannotLookUp checks that no failure of mise passes for a tool that is up to date. mise exits with 0
// for most, and says so in a warning alone.
func TestToolsThatMiseCannotLookUp(t *testing.T) {
	bin, dir := t.TempDir(), t.TempDir()
	put(t, dir+"/mise.toml", "")
	put(t, dir+"/mise.lock", "")
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))

	entry := func(name, source string) string {
		return fmt.Sprintf(`%q: [{"version": "1.0.0", "requested_version": "1", "source": {"path": %q}}]`, name, source)
	}
	ls := "echo '{" + entry("draw", dir+"/mise.toml") + ", " + entry("own", "/etc/hosts") + "}'"

	const (
		fine  = `echo '[{"version": "1.0.0"}, {"version": "1.1.0", "created_at": "2026-11-28T00:00:00.0Z"}]'`
		clean = `echo '{"vulnerabilities": []}'`
		flawy = `case "$*" in
*@1.1.0) echo '{"vulnerabilities": []}' ;;
*) echo '{"vulnerabilities": [{"tool": "draw", "version": "1.0.0", "id": "GHSA-1", "fixed": ["1.0.1"]}]}'; exit 1 ;;
esac`
	)

	for _, c := range []struct{ name, ls, remote, audit, want string }{
		{"all answer", ls, fine, clean, "draw 1.1.0 (mise.toml has 1)"},
		{"a vulnerability", ls, fine, flawy, "draw 1.1.0, which fixes GHSA-1 (mise.toml has 1)"},
		{"a fix from yesterday", ls, `case "$*" in
*"--minimum-release-age 0d"*) echo '[{"version": "1.0.1", "created_at": "2026-12-27T00:00:00Z"}]' ;;
*) echo '[{"version": "1.0.0", "created_at": "2026-01-27T00:00:00Z"}]' ;;
esac`, strings.Replace(flawy, "1.1.0", "1.0.1", 1), "draw 1.0.1, which fixes GHSA-1 (mise.toml has 1)"},
		{"a tool it could not resolve", "echo '{}'; echo 'mise WARN  Failed to resolve tool version list for draw' >&2",
			fine, clean, "error"},
		{"a line it took for a version", ls + "; echo 'mise WARN  Remote versions cannot be fetched for draw' >&2",
			fine, clean, "error"},
		{"no versions", ls, "exit 1", clean, "error"},
		{"an empty list", ls, "echo '[]'", clean, "error"},
		{"no dates, since it could not ask", ls,
			`case "$*" in *--strict-metadata*) exit 1 ;; esac; echo '[{"version": "1.1.0"}]'`, clean, "error"},
		{"no audit", ls, fine, "exit 1", "error"},
	} {
		script := "#!/bin/sh\ncase $1 in\nls)\n" + c.ls + " ;;\nls-remote)\n" + c.remote + " ;;\naudit)\n" + c.audit +
			" ;;\nesac\n"
		put(t, bin+"/mise", script)

		if err := os.Chmod(bin+"/mise", 0o755); err != nil {
			t.Fatal(err)
		}

		var got []string

		all, err := look{dir: dir}.tools(t.Context())
		if err != nil {
			got = append(got, "error")
		}

		for _, d := range all {
			if r, _ := d.raise(now, nil); r != nil {
				got = append(got, r.String())
			}
		}

		if !slices.Equal(got, []string{c.want}) {
			t.Errorf("%s: it finds %q (%v), want %q", c.name, got, err, c.want)
		}
	}
}

// answers plays GitHub.
type answers func(url string) (status int, body string)

func (a answers) RoundTrip(r *http.Request) (*http.Response, error) {
	status, body := a(r.URL.String())
	return &http.Response{StatusCode: status, Status: http.StatusText(status), Body: io.NopCloser(strings.NewReader(body))}, nil
}

func put(t *testing.T, file, text string) {
	t.Helper()

	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}

	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}
