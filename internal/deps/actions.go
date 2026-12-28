package deps

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// workflows is where GitHub looks for them.
const workflows = ".github/workflows"

var (
	usesLine = regexp.MustCompile(`^(?:-\s+)?["']?uses["']?\s*:\s*["']?` +
		`([\w.-]+/[\w.-]+)(?:/[^@\s"']*)?@([^\s"'#]+)["']?\s*(?:#(.*))?$`)
	commitID = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)
)

// action is a line of a workflow that uses one.
type action struct {
	repo    string // such as actions/checkout, where the action itself may lie in a folder
	file    string
	ref     string // a tag, a branch or a commit
	comment string // what stands beside it
}

// actions are those of other repositories that the workflows use. One that is named by a branch has no version, and is
// not among them.
func (l look) actions(ctx context.Context) ([]dependency, error) {
	var files []string

	for _, ext := range []string{"*.yml", "*.yaml"} {
		found, err := filepath.Glob(filepath.Join(l.dir, workflows, ext))
		if err != nil {
			return nil, err
		}

		files = append(files, found...)
	}

	slices.Sort(files)

	var all []dependency

	for _, file := range files {
		text, err := os.ReadFile(file)
		if err != nil {
			return nil, err
		}

		for _, a := range readWorkflow(path.Join(workflows, filepath.Base(file)), string(text)) {
			u, ok, err := l.useOf(ctx, a)
			if err != nil {
				return nil, err
			}

			if ok {
				all = addUse(all, a.repo, u)
			}
		}
	}

	for i, d := range all {
		var err error
		if all[i].releases, err = l.releases(ctx, d.name); err != nil {
			return nil, err
		}
	}

	return all, nil
}

// releases are those of a repository on GitHub. The time is that at which GitHub published one. Whoever hijacks an
// action can write any date in its commits and tags, but not there.
func (l look) releases(ctx context.Context, repo string) ([]release, error) {
	header := http.Header{"Accept": {"application/vnd.github+json"}}
	if token := cmp.Or(os.Getenv("GH_TOKEN"), os.Getenv("GITHUB_TOKEN")); token != "" {
		header.Set("Authorization", "Bearer "+token)
	}

	body, err := l.get(ctx, "https://api.github.com/repos/"+repo+"/releases?per_page=100", header)
	if err != nil {
		return nil, err
	}

	var list []struct {
		Tag        string `json:"tag_name"`
		Draft      bool
		Prerelease bool
		Published  time.Time `json:"published_at"`
	}
	if err := json.Unmarshal(body, &list); err != nil {
		return nil, fmt.Errorf("the releases of %s: %w", repo, err)
	}

	var all []release

	for _, r := range list {
		if v, ok := parseVersion(r.Tag); ok && !r.Draft && !r.Prerelease {
			all = append(all, release{v, r.Published})
		}
	}

	return all, nil
}

// useOf is the version that a workflow uses of an action.
func (l look) useOf(ctx context.Context, a action) (u use, ok bool, err error) {
	if !commitID.MatchString(a.ref) {
		is, ok := parseVersion(a.ref)
		return use{file: a.file, names: a.ref, is: is, floats: true}, ok, nil
	}

	if is, ok := versionIn(a.comment); ok {
		return use{file: a.file, names: is.text, is: is}, true, nil
	}

	// Without the comment, only the tags tell which version the commit is.
	out, _, err := l.run(ctx, []string{"GIT_TERMINAL_PROMPT=0"}, "git", "ls-remote", "--tags",
		"https://github.com/"+a.repo)
	if err != nil {
		return u, false, err
	}

	is, ok := taggedVersion(out, a.ref)

	return use{file: a.file, names: a.ref[:8] + ", which is " + is.text, is: is}, ok, nil
}

// addUse adds a use of an action. One repository may release several things, each with a prefix of its own.
func addUse(all []dependency, repo string, u use) []dependency {
	i := slices.IndexFunc(all, func(d dependency) bool { return d.name == repo && d.uses[0].is.prefix == u.is.prefix })
	if i < 0 {
		return append(all, dependency{name: repo, uses: []use{u}})
	}

	if !slices.ContainsFunc(all[i].uses, func(o use) bool { return o.file == u.file && o.names == u.names }) {
		all[i].uses = append(all[i].uses, u)
	}

	return all
}

func readWorkflow(file, text string) []action {
	var all []action

	for line := range strings.Lines(text) {
		if found := usesLine.FindStringSubmatch(strings.TrimSpace(line)); found != nil {
			all = append(all, action{repo: found[1], file: file, ref: found[2], comment: found[3]})
		}
	}

	return all
}

// taggedVersion is the version whose tag is at a commit, by what git ls-remote printed. A tag such as v7 may be there
// too, and says less.
func taggedVersion(list, commit string) (best version, ok bool) {
	for line := range strings.Lines(list) {
		at, ref, _ := strings.Cut(strings.TrimSpace(line), "\t")
		tag := strings.TrimSuffix(strings.TrimPrefix(ref, "refs/tags/"), "^{}")

		if v, is := parseVersion(tag); is && at == commit && len(v.numbers) > len(best.numbers) {
			best, ok = v, true
		}
	}

	return best, ok
}

// versionIn is the version in a comment, such as v7.0.1, tag=v7.0.1 or actions/checkout@v7.0.1. A number that may be
// anything, such as that of an issue or a day, is none.
func versionIn(comment string) (version, bool) {
	for word := range strings.FieldsSeq(comment) {
		word = strings.Trim(word[strings.LastIndexAny(word, "=@")+1:], "()[],.;:")

		v, ok := parseVersion(word)
		if ok && v.prefix == "" && (strings.HasPrefix(word, "v") || len(v.numbers) > 1) {
			return v, true
		}
	}

	return version{}, false
}
