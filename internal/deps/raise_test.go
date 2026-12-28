package deps

import (
	"slices"
	"strings"
	"testing"
	"time"
)

func TestRaise(t *testing.T) {
	t.Parallel()

	uses := []use{at("go.mod", "v1.0.0")}
	month := []release{out("v1.0.0", 90), out("v1.1.0", 60), out("v1.2.0", 30), out("v1.2.1", 1)}
	tag := func(text string) []use {
		u := at("ci.yml", text)
		u.floats = true

		return []use{u}
	}

	for _, c := range []struct {
		name string
		dependency
		left notes
		want string
	}{
		{"passes over one from yesterday", dependency{uses: uses, releases: month}, nil,
			"x v1.2.0 (go.mod has v1.0.0)"},
		{"waits where all are young", dependency{uses: uses, releases: []release{out("v1.1.0", 6)}}, nil, ""},
		{"waits where nobody says when it came out",
			dependency{uses: uses, releases: []release{{version: out("v1.1.0", 0).version}}}, nil, ""},
		{"does not go back", dependency{uses: []use{at("go.mod", "v1.2.1")}, releases: month}, nil, ""},
		{"takes the lowest fix at once", dependency{uses: []use{at("go.mod", "v1.2.0")},
			releases: append(month, out("v1.3.0", 0)), flaws: []flaw{fixedIn("GO-1", "v1.2.1")}}, nil,
			"x v1.2.1, which fixes GO-1 (go.mod has v1.2.0)"},
		{"takes an old version that has the fix", dependency{uses: uses, releases: month,
			flaws: []flaw{fixedIn("GO-1", "v1.1.0")}}, nil, "x v1.2.0, which fixes GO-1 (go.mod has v1.0.0)"},
		{"passes over a newer line without the fix", dependency{uses: []use{at("go.mod", "1.26.1")},
			releases: []release{out("1.26.2", 1), out("1.27.0", 30), out("1.27.1", 1)},
			flaws:    []flaw{fixedIn("GO-1", "1.26.2", "1.27.1")}}, nil, "x 1.27.1, which fixes GO-1 (go.mod has 1.26.1)"},
		{"raises for a flaw alone what the project does not choose",
			dependency{uses: uses, releases: month, flawsOnly: true}, nil, ""},
		{"brings all places to one version", dependency{
			uses:     []use{at("go.mod", "1.27.2"), at("mise.toml", "1.27.5")},
			releases: []release{out("1.27.3", 30), out("1.27.5", 2)}}, nil, "x 1.27.5 (go.mod has 1.27.2)"},
		{"takes no release candidate", dependency{uses: uses, releases: []release{out("v2.0.0-rc.1", 30)}}, nil, ""},
		{"leaves a tag that stands for the newest", dependency{uses: tag("v1"), releases: month}, nil, ""},
		{"leaves a name such as latest", dependency{uses: []use{{names: "latest", is: uses[0].is, floats: true}},
			releases: month}, nil, ""},
		{"raises a tag of an older line", dependency{uses: tag("v1"), releases: []release{out("v2.0.1", 9)}}, nil,
			"x v2.0.1 (ci.yml has v1)"},

		{"leaves out what the developer said", dependency{uses: uses, releases: month}, notes{"x v1.2.0"}, ""},
		{"finds it again once a newer one is due", dependency{uses: uses, releases: month}, notes{"x v1.1.0"},
			"x v1.2.0 (go.mod has v1.0.0)"},
		{"finds it again for a vulnerability", dependency{uses: uses, releases: month,
			flaws: []flaw{fixedIn("GO-1", "v1.1.0")}}, notes{"x v1.2.0"}, "x v1.1.0, which fixes GO-1 (go.mod has v1.0.0)"},
		{"offers an older fix where the newest was left out", dependency{uses: uses, releases: month,
			flaws: []flaw{fixedIn("GO-1", "v1.1.0")}}, notes{"x v1.2.0, which fixes GO-1"},
			"x v1.1.0, which fixes GO-1 (go.mod has v1.0.0)"},
		{"leaves out a fix that the developer named", dependency{uses: uses, releases: month,
			flaws: []flaw{fixedIn("GO-1", "v1.2.0")}}, notes{"x v1.2.0, which fixes GO-1"}, ""},
		{"finds it again for another vulnerability", dependency{uses: uses, releases: month,
			flaws: []flaw{fixedIn("GO-1", "v1.2.0"), fixedIn("GO-2", "v1.2.0")}}, notes{"x v1.2.0, which fixes GO-1"},
			"x v1.2.0, which fixes GO-1, GO-2 (go.mod has v1.0.0)"},
		{"does not take a note on another for its own", dependency{uses: uses, releases: month}, notes{"x/y v1.2.0"},
			"x v1.2.0 (go.mod has v1.0.0)"},
	} {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()

			c.dependency.name = "x"

			var got string

			r, err := c.raise(now, c.left)
			if r != nil {
				got = r.String()
			}

			if err != nil || got != c.want {
				t.Errorf("it finds %q (%v), want %q", got, err, c.want)
			}
		})
	}
}

// TestVersionsInOrder checks the order of versions as each source writes them.
func TestVersionsInOrder(t *testing.T) {
	t.Parallel()

	for _, order := range []string{
		"v0.0.0-20250101000000-aaaaaaaaaaaa v0.0.0-20260101000000-0123456789ab v0.1.0 v0.2.0-rc.1 v0.2.0 v0.10.0+incompatible",
		"3.15.3 3.16.0a3 3.16.0rc1 3.16.0",
		"temurin-21.0.12.1+1.0.LTS temurin-21.0.13+9.0.LTS temurin-27.0.1.1+4",
		"1.2.936.0 1.2.1000.0",
	} {
		var last version

		for text := range strings.FieldsSeq(order) {
			v, ok := parseVersion(text)
			if !ok || last.text != "" && (v.compare(last) <= 0 || last.compare(v) >= 0 || v.prefix != last.prefix) {
				t.Errorf("%s is not newer than %s", text, last.text)
			}

			last = v
		}
	}
}

var now = time.Date(2026, 12, 28, 12, 0, 0, 0, time.UTC)

func at(file, text string) use {
	v, _ := parseVersion(text)
	return use{file: file, names: text, is: v}
}

// fixedIn is a flaw of all versions before those, each of which fixes its own line.
func fixedIn(id string, versions ...string) flaw {
	return flaw{id: id, in: func(v version) (bool, error) {
		last, _ := parseVersion(versions[len(versions)-1])

		return v.compare(last) < 0 && !slices.ContainsFunc(versions, func(text string) bool {
			fixed, _ := parseVersion(text)
			return slices.Equal(v.numbers[:2], fixed.numbers[:2]) && v.compare(fixed) >= 0
		}), nil
	}}
}

// out is a release that came out some days ago.
func out(text string, days int) release {
	v, _ := parseVersion(text)
	return release{v, now.AddDate(0, 0, -days)}
}
