package deps

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const (
	miseFile = "mise.toml"
	miseLock = "mise.lock"
)

// auditFinding is a vulnerability that mise audit lists.
type auditFinding struct {
	Tool, Version, ID string
	Fixed             []string
}

// mise asks mise about the tools of a project.
type mise struct {
	look

	env []string
}

// tools are those that mise.toml names. mise knows of more, such as the developer's own.
func (l look) tools(ctx context.Context) ([]dependency, error) {
	file := filepath.Join(l.dir, miseFile)
	if _, err := os.Stat(file); errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}

	// mise answers from its cache where it reaches nobody. With an empty one, it has to say so.
	cache, err := os.MkdirTemp("", "kiln-mise-")
	if err != nil {
		return nil, err
	}

	defer func() { _ = os.RemoveAll(cache) }()

	m := mise{l, []string{
		"MISE_CACHE_DIR=" + cache,
		// mise tells by a warning alone what it could not look up, and a developer may have turned those off.
		"MISE_QUIET=0", "MISE_SILENT=0", "MISE_LOG_LEVEL=warn",
		// kiln runs the commands of main as they are, and so mise may read its files there.
		"MISE_TRUSTED_CONFIG_PATHS=" + l.dir,
		// A checkout of kiln's lies in the main one, whose files are not of this commit.
		"MISE_CEILING_PATHS=" + filepath.Dir(l.dir),
	}}

	used, err := m.used(ctx, file)
	if err != nil || len(used) == 0 {
		return nil, err
	}

	known, err := m.audit(ctx, "--no-global")
	if err != nil {
		return nil, err
	}

	var all []dependency

	for _, name := range slices.Sorted(maps.Keys(used)) {
		releases, err := m.releases(ctx, name, used[name])
		if err != nil {
			return nil, err
		}

		// Of several versions, the project keeps the older ones on purpose.
		newest := slices.MaxFunc(used[name], func(a, b use) int { return a.is.compare(b.is) })

		for _, u := range used[name] {
			all = append(all, dependency{name: name, uses: []use{u}, releases: releases,
				flaws: m.flaws(ctx, name, u.is, known), flawsOnly: u.is.compare(newest.is) < 0})
		}
	}

	return all, nil
}

// audit lists the vulnerabilities of the tools that args name.
func (m mise) audit(ctx context.Context, args ...string) ([]auditFinding, error) {
	out, _, failed := m.run(ctx, m.env, "mise", append([]string{"audit", "--json"}, args...)...)

	// It exits with 1 where it found some, and also where it could not ask. Then it prints no JSON.
	var list *struct{ Vulnerabilities []auditFinding }
	if err := json.Unmarshal([]byte(out), &list); err != nil || list == nil {
		return nil, errors.Join(errors.New("mise audit could not look for vulnerabilities"), failed)
	}

	return list.Vulnerabilities, nil
}

// flaws are those of one version of a tool that a newer one fixes.
func (m mise) flaws(ctx context.Context, name string, is version, known []auditFinding) []flaw {
	var all []flaw

	// A fix may be in several lines of versions, so mise has to say whether a version holds it.
	left := map[string][]auditFinding{}
	audit := func(v version) ([]auditFinding, error) {
		if list, ok := left[v.text]; ok {
			return list, nil
		}

		list, err := m.audit(ctx, name+"@"+v.text)
		if err == nil {
			left[v.text] = list
		}

		return list, err
	}

	for _, k := range known {
		var fixed []version

		for _, text := range k.Fixed {
			if v, ok := parseVersion(text); ok && v.compare(is) > 0 {
				fixed = append(fixed, v)
			}
		}

		if k.Tool != name || k.Version != is.text || len(fixed) == 0 {
			continue
		}

		first := slices.MinFunc(fixed, version.compare)

		all = append(all, flaw{id: k.ID, in: func(v version) (bool, error) {
			if v.compare(first) < 0 {
				return true, nil
			}

			list, err := audit(v)

			return slices.ContainsFunc(list, func(a auditFinding) bool { return a.ID == k.ID }), err
		}})
	}

	return all
}

func (m mise) lsRemote(ctx context.Context, name string, flags ...string) ([]release, error) {
	// Where the developer has mise hide young versions, it would hide the fix of a vulnerability too.
	args := slices.Concat([]string{"ls-remote", "--json", "--minimum-release-age", "0d"}, flags, []string{name})

	out, _, err := m.run(ctx, m.env, "mise", args...)
	if err != nil {
		return nil, err
	}

	var versions []struct {
		Version string
		Created string `json:"created_at"`
	}
	if err := json.Unmarshal([]byte(out), &versions); err != nil {
		return nil, fmt.Errorf("mise ls-remote --json %s: %w", name, err)
	}

	if len(versions) == 0 {
		return nil, fmt.Errorf("mise ls-remote %s: it lists no version", name)
	}

	var all []release

	for _, v := range versions {
		is, ok := parseVersion(v.Version)
		if !ok {
			continue
		}

		all = append(all, release{is, readTime(v.Created)})
	}

	return all, nil
}

// releases are the versions of a tool. Some of mise's sources never say when one came out, and others leave that out
// where they could not ask. So kiln asks again in a way that tells the two apart.
func (m mise) releases(ctx context.Context, name string, used []use) ([]release, error) {
	all, err := m.lsRemote(ctx, name)
	if err != nil {
		return nil, err
	}

	undated := func(r release) bool { return r.since.IsZero() }

	for _, u := range used {
		if slices.ContainsFunc((dependency{releases: all}).newerThan(u.is), undated) {
			return m.lsRemote(ctx, name, "--no-versions-host", "--strict-metadata")
		}
	}

	return all, nil
}

// used are the versions of each tool that mise.toml names. One such as latest is what the lock file holds, or else what
// it stands for now. What has no number is left out, such as a branch.
func (m mise) used(ctx context.Context, file string) (map[string][]use, error) {
	// Of a line such as node 24, it takes no version that is too young, on any machine.
	limit := fmt.Sprintf("MISE_MINIMUM_RELEASE_AGE=%dd", int(minAge.Hours()/24))

	env := append(slices.Clone(m.env), limit)

	out, warned, err := m.run(ctx, env, "mise", "ls", "--current", "--no-global", "--json")
	if err != nil {
		return nil, err
	}

	// It leaves out what it could not look up, or takes the name of the line for a version, and exits with 0.
	for line := range strings.Lines(warned) {
		if strings.Contains(line, "Failed to resolve") || strings.Contains(line, "versions cannot be fetched") {
			return nil, fmt.Errorf("mise ls: %s", strings.TrimSpace(line))
		}
	}

	var tools map[string][]struct {
		Version   string
		Requested string `json:"requested_version"`
		Source    struct{ Path string }
	}
	if err := json.Unmarshal([]byte(out), &tools); err != nil {
		return nil, fmt.Errorf("mise ls --json: %w", err)
	}

	// Without a lock file, it depends on the machine which version of a line it takes, and no commit can change that.
	_, err = os.Stat(filepath.Join(m.dir, miseLock))
	floats := errors.Is(err, fs.ErrNotExist)
	used := map[string][]use{}

	for name, versions := range tools {
		for _, v := range versions {
			is, ok := parseVersion(v.Version)
			if ok && sameFile(v.Source.Path, file) {
				used[name] = append(used[name], use{file: miseFile, names: v.Requested, is: is, floats: floats})
			}
		}
	}

	return used, nil
}

// readTime reads when a version came out, as each of mise's sources writes it. It is zero where they do not say.
func readTime(text string) time.Time {
	for _, layout := range []string{time.RFC3339, "2006-01-02T15:04:05"} { // Java's have no time zone
		if t, err := time.Parse(layout, text); err == nil {
			return t
		}
	}

	return endOfDay(text)
}

// sameFile is whether two paths lead to one file, also where one goes through a symlink, such as macOS's /tmp.
func sameFile(a, b string) bool {
	one, err := os.Stat(a)
	if err != nil {
		return false
	}

	other, err := os.Stat(b)

	return err == nil && os.SameFile(one, other)
}
