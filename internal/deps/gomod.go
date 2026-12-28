package deps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"golang.org/x/mod/modfile"
	"golang.org/x/mod/module"
	"golang.org/x/mod/semver"
)

const (
	goFile = "go.mod"
	// goName is what mise calls Go too.
	goName = "go"
	// goLibrary is what govulncheck calls Go's own library.
	goLibrary = "stdlib"
	// goReleasesPage is where the Go project says when each version came out. The module proxy knows only when one was
	// built, which is days before.
	goReleasesPage = "https://go.dev/doc/devel/release"
	// scanner finds the vulnerabilities that the code reaches.
	scanner = "golang.org/x/vuln"
)

var goRelease = regexp.MustCompile(`\bgo(\d+(?:\.\d+)*)\s+\(released (\d{4}-\d\d-\d\d)\)`)

// advisory is an entry of the vulnerability database, in the format of osv.dev.
type advisory struct {
	ID       string
	Affected []struct {
		Package struct{ Name string }
		Ranges  []struct {
			Events []struct{ Introduced, Fixed string }
		}
	}
}

// goModule is what go list -m -json prints of a module.
type goModule struct {
	Path, Version string
	Versions      []string
	Time          time.Time
	Update        *goModule
	Replace       *goModule
}

// affects is whether a version of a module has the flaw. A range may be fixed in several lines, such as 1.26 and 1.27.
func (a advisory) affects(path string, v version) bool {
	for _, affected := range a.Affected {
		if affected.Package.Name != path {
			continue
		}

		for _, r := range affected.Ranges {
			var in bool

			for _, e := range r.Events { // from the oldest
				if from, ok := parseVersion(e.Introduced); ok && v.compare(from) >= 0 {
					in = true
				}

				if fixed, ok := parseVersion(e.Fixed); ok && v.compare(fixed) >= 0 {
					in = false
				}
			}

			if in {
				return true
			}
		}
	}

	return false
}

// newer are the versions to which the module may go. Of one with no tagged versions, that is only the newest commit.
func (m goModule) newer() []string {
	if len(m.Versions) == 0 && m.Update != nil {
		return []string{m.Update.Version}
	}

	return slices.DeleteFunc(slices.Clone(m.Versions), func(v string) bool {
		// A commit after v1.2.3 counts as a version before v1.2.4, and is no reason to take a v1.3.0-rc.1.
		early := semver.Prerelease(v) != "" && module.IsPseudoVersion(m.Version)
		// go passes over a v2.0.0+incompatible where the module has a go.mod by now, and offers it in Update otherwise.
		stray := oldStyle(v) && !oldStyle(m.Version) && (m.Update == nil || !oldStyle(m.Update.Version))

		return semver.Compare(v, m.Version) <= 0 || early || stray
	})
}

// get fetches a page.
func (l look) get(ctx context.Context, url string, header http.Header) ([]byte, error) {
	ask, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}

	if header != nil {
		ask.Header = header
	}

	answer, err := l.web.Do(ask)
	if err != nil {
		return nil, err // which names the page
	}

	defer func() { _ = answer.Body.Close() }()

	body, err := io.ReadAll(answer.Body)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", url, err)
	}

	if answer.StatusCode != http.StatusOK {
		const most = 300 // GitHub says why in a line of JSON
		return nil, fmt.Errorf("%s: %s %s", url, answer.Status, body[:min(len(body), most)])
	}

	return body, nil
}

func (l look) goList(ctx context.Context, args ...string) ([]goModule, error) {
	// A project may keep its modules in vendor/, where go knows of no newer ones.
	out, _, err := l.run(ctx, nil, "go", append([]string{"list", "-mod=readonly", "-m", "-json"}, args...)...)
	if err != nil {
		return nil, err
	}

	return readAll[goModule](out)
}

// golang is the dependency on Go itself. has is the version that go.mod names, and the releases come from go.dev.
func (l look) golang(ctx context.Context, has string) (dependency, error) {
	is, ok := parseVersion(has)
	if !ok {
		return dependency{}, fmt.Errorf("go.mod names %q, which is no version of Go", has)
	}

	page, err := l.get(ctx, goReleasesPage, nil)
	if err != nil {
		return dependency{}, err
	}

	releases, err := readGoReleases(string(page))

	return dependency{name: goName, uses: []use{{file: goFile, names: has, is: is}}, releases: releases}, err
}

// listModules are modules of the build, with their newer versions. One that go.mod replaces is not among them, since
// its version decides nothing.
func (l look) listModules(ctx context.Context, paths []string) ([]dependency, error) {
	if len(paths) == 0 {
		return nil, nil // go list would take that for the project itself
	}

	built, err := l.goList(ctx, append([]string{"-u", "-versions"}, paths...)...)
	if err != nil {
		return nil, err
	}

	var (
		all  []dependency
		asks []string
	)

	for _, m := range built {
		is, ok := parseVersion(m.Version)
		if m.Replace != nil || !ok {
			continue
		}

		all = append(all, dependency{name: m.Path, uses: []use{{file: goFile, names: m.Version, is: is}}})

		for _, v := range m.newer() {
			asks = append(asks, m.Path+"@"+v)
		}
	}

	if len(asks) == 0 {
		return all, nil
	}

	newer, err := l.goList(ctx, asks...)
	if err != nil {
		return nil, err
	}

	for i := range all {
		all[i].releases = releasesOf(all[i].name, newer)
	}

	return all, nil
}

// modules are Go and the modules that go.mod requires itself, and each other module with a flaw that the code reaches.
func (l look) modules(ctx context.Context) ([]dependency, error) {
	text, err := os.ReadFile(filepath.Join(l.dir, goFile))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}

	mod, err := modfile.Parse(goFile, text, nil)
	if err != nil {
		return nil, err
	}

	if mod.Go == nil {
		return nil, errors.New("go.mod names no version of Go")
	}

	flaws, err := l.reachedFlaws(ctx, toolchain(mod))
	if err != nil {
		return nil, err
	}

	itself, err := l.golang(ctx, mod.Go.Version)
	if err != nil {
		return nil, err
	}

	itself.flaws = flaws[goLibrary]
	delete(flaws, goLibrary)

	chosen := required(mod)
	paths := slices.Clone(chosen)

	for path := range flaws {
		if !slices.Contains(paths, path) {
			paths = append(paths, path)
		}
	}

	slices.Sort(paths)

	all, err := l.listModules(ctx, paths)
	if err != nil {
		return nil, err
	}

	for i, d := range all {
		all[i].flaws, all[i].flawsOnly = flaws[d.name], !slices.Contains(chosen, d.name)
	}

	return append([]dependency{itself}, all...), nil
}

// reachedFlaws are the vulnerabilities that the project's code reaches, by module. They come from govulncheck, which go
// gets and builds, so nobody has to install it.
func (l look) reachedFlaws(ctx context.Context, toolchain string) (map[string][]flaw, error) {
	// govulncheck fails where there is no code, as in a project that has only tools in go.mod.
	if code, _, err := l.run(ctx, nil, "go", "list", "./..."); err != nil || code == "" {
		return nil, err
	}

	known, err := l.goList(ctx, "-versions", scanner+"@latest")
	if err != nil {
		return nil, err
	}

	var asks []string

	for _, m := range known {
		for _, v := range m.Versions {
			asks = append(asks, scanner+"@"+v)
		}
	}

	dated, err := l.goList(ctx, asks...)
	if err != nil {
		return nil, err
	}

	// It runs with the developer's rights, so it has to be out for as long as all else.
	none, _ := parseVersion("v0")

	newest, err := dependency{uses: []use{{is: none}}, releases: releasesOf(scanner, dated)}.raise(l.now, nil)
	if err != nil {
		return nil, err
	}

	if newest == nil {
		return nil, fmt.Errorf("no version of %s has been out for long enough", scanner)
	}

	// It cannot read code for a newer Go than it was built with. With auto, go still takes a newer one for the scanner,
	// where that needs it. go run cannot get a module where GOFLAGS has it use vendor/.
	out, _, err := l.run(ctx, []string{"GOTOOLCHAIN=" + toolchain + "+auto"},
		"go", "run", "-mod=readonly", scanner+"/cmd/govulncheck@"+newest.to.text, "-json", "./...")
	if err != nil {
		return nil, err
	}

	return readScan(out)
}

// oldStyle is whether a version is of a time when its module had no go.mod.
func oldStyle(v string) bool { return semver.Build(v) == "+incompatible" }

// readAll reads JSON values that follow each other.
func readAll[T any](text string) ([]T, error) {
	var all []T

	for read := json.NewDecoder(strings.NewReader(text)); ; {
		var one T

		err := read.Decode(&one)
		if errors.Is(err, io.EOF) {
			return all, nil
		} else if err != nil {
			return nil, err
		}

		all = append(all, one)
	}
}

func readGoReleases(page string) ([]release, error) {
	var all []release

	for _, found := range goRelease.FindAllStringSubmatch(page, -1) {
		if v, ok := parseVersion(found[1]); ok {
			all = append(all, release{v, endOfDay(found[2])})
		}
	}

	if len(all) == 0 {
		return nil, fmt.Errorf("%s names no release that kiln can read", goReleasesPage)
	}

	return all, nil
}

// readScan reads what govulncheck -json prints. Its exit status does not tell whether it found something.
func readScan(out string) (map[string][]flaw, error) {
	messages, err := readAll[struct {
		OSV     *advisory
		Finding *struct {
			OSV   string
			Trace []struct{ Module, Function string }
		}
	}](out)
	if err != nil {
		return nil, fmt.Errorf("govulncheck -json: %w", err)
	}

	known := map[string]*advisory{}
	reached := map[string][]flaw{}

	for _, m := range messages {
		if m.OSV != nil {
			known[m.OSV.ID] = m.OSV
		}
	}

	for _, m := range messages {
		// The trace starts at the flaw. It names a function only where the code calls that.
		if m.Finding == nil || len(m.Finding.Trace) == 0 || m.Finding.Trace[0].Function == "" {
			continue
		}

		id, path := m.Finding.OSV, m.Finding.Trace[0].Module
		if slices.ContainsFunc(reached[path], func(f flaw) bool { return f.id == id }) {
			continue // govulncheck tells of each function
		}

		about := known[id]
		if about == nil {
			return nil, fmt.Errorf("govulncheck finds %s, and does not say what that is", id)
		}

		in := func(v version) (bool, error) { return about.affects(path, v), nil }
		reached[path] = append(reached[path], flaw{id: id, in: in})
	}

	return reached, nil
}

func releasesOf(path string, list []goModule) []release {
	var all []release

	for _, m := range list {
		if v, ok := parseVersion(m.Version); ok && m.Path == path {
			all = append(all, release{v, m.Time})
		}
	}

	return all
}

// required are the modules that the project requires itself. One that provides a tool is among them, though go.mod
// marks it as indirect.
func required(mod *modfile.File) []string {
	var paths []string

	for _, r := range mod.Require {
		if !r.Indirect {
			paths = append(paths, r.Mod.Path)
		}
	}

	for _, t := range mod.Tool {
		var by string

		for _, r := range mod.Require {
			if path := r.Mod.Path; (t.Path == path || strings.HasPrefix(t.Path, path+"/")) && len(path) > len(by) {
				by = path
			}
		}

		if by != "" && !slices.Contains(paths, by) {
			paths = append(paths, by)
		}
	}

	return paths
}

// toolchain is the oldest Go that builds the project, by its name in GOTOOLCHAIN. A newer one on this machine would
// hide what is wrong with it.
func toolchain(mod *modfile.File) string {
	if mod.Toolchain != nil && mod.Toolchain.Name != "default" {
		return mod.Toolchain.Name
	}

	// From 1.21 on, the first of a line is 1.21.0, and 1.21 names none.
	v, ok := parseVersion(mod.Go.Version)
	if ok && len(v.numbers) == 2 && v.pre == "" && v.number(1) >= 21 {
		return "go" + mod.Go.Version + ".0"
	}

	return "go" + mod.Go.Version
}
