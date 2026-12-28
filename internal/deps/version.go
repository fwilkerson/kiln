package deps

import (
	"cmp"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"golang.org/x/mod/semver"
)

var versionParts = regexp.MustCompile(`^(.*?)v?(\d+(?:\.\d+)*)(?:-?([^\d.+][^+]*|-[^+]+))?(?:\+.*)?$`)

// version is what go, mise and GitHub call one, taken apart so that two can be compared.
type version struct {
	text string
	// prefix is what stands before the number, such as temurin- in temurin-21.0.5, but for a v. Versions with other
	// prefixes are of other things.
	prefix  string
	numbers []int
	pre     string // such as rc1. It comes before the version without it
}

// compare is below 0 where v is older than w, and above 0 where it is newer. 1.2 and 1.2.0 are the same.
func (v version) compare(w version) int {
	for i := range max(len(v.numbers), len(w.numbers)) {
		if c := cmp.Compare(v.number(i), w.number(i)); c != 0 {
			return c
		}
	}

	switch {
	case v.pre == w.pre:
		return 0
	case v.pre == "":
		return 1
	case w.pre == "":
		return -1
	}

	return cmp.Or(semver.Compare("v0.0.0-"+v.pre, "v0.0.0-"+w.pre), strings.Compare(v.pre, w.pre))
}

func (v version) number(i int) int {
	if i < len(v.numbers) {
		return v.numbers[i]
	}

	return 0
}

// spans is whether v is a line of versions that w is one of, as v4 is for v4.2.1.
func (v version) spans(w version) bool {
	return len(v.numbers) < len(w.numbers) && v.pre == "" && slices.Equal(v.numbers, w.numbers[:len(v.numbers)])
}

// parseVersion reads a version. It is not ok for a name that holds none, such as main or latest.
func parseVersion(text string) (v version, ok bool) {
	parts := versionParts.FindStringSubmatch(text)
	if parts == nil {
		return v, false
	}

	v = version{text: text, prefix: parts[1], pre: strings.TrimPrefix(parts[3], "-")}

	for number := range strings.SplitSeq(parts[2], ".") {
		n, err := strconv.Atoi(number)
		if err != nil {
			return v, false
		}

		v.numbers = append(v.numbers, n)
	}

	return v, true
}
