package deps

import (
	"slices"
	"strings"
	"time"
)

// minAge is how long a version has to be out before a project takes it, so that others meet a bad or hijacked one
// first.
const minAge = 7 * 24 * time.Hour

// dependency is one thing that the project depends on.
type dependency struct {
	name string
	uses []use // where the project names it. There is at least one
	// releases are the versions there are, in any order.
	releases []release
	// flaws are the vulnerabilities in the version that the project uses, and that affect it.
	flaws []flaw
	// flawsOnly has it raised only for a flaw, where the project does not choose the version itself.
	flawsOnly bool
}

// flaw is a known vulnerability.
type flaw struct {
	id string
	// in is whether a version has it.
	in func(version) (bool, error)
}

// raise is what is to be done about a dependency.
type raise struct {
	name  string
	to    version
	fixes []string // the IDs of vulnerabilities
	from  []use
}

// release is a version that is out, and since when. Where nobody says since when, that is zero.
type release struct {
	version

	since time.Time
}

// use is a place that names a version.
type use struct {
	file  string
	names string // as the file has it
	is    version
	// floats is whether a name such as v4 or latest stands for whatever is newest of that line.
	floats bool
}

// flawsIn are the IDs of the flaws that a version still has. low, which the project uses, has all of them.
func (d dependency) flawsIn(v, low version) ([]string, error) {
	var ids []string

	for _, f := range d.flaws {
		in, err := v.compare(low) == 0, error(nil)
		if !in {
			in, err = f.in(v)
		}

		if err != nil {
			return nil, err
		}

		if in {
			ids = append(ids, f.id)
		}
	}

	return ids, nil
}

// newerThan are the releases above a version, from the lowest. Those before a full release, such as v2.0.0-rc.1, are
// only for a project that uses one, and has no full release to go to.
func (d dependency) newerThan(low version) []release {
	var full, all []release

	for _, r := range d.releases {
		if r.prefix != low.prefix || r.compare(low) <= 0 {
			continue
		}

		all = append(all, r)
		if r.pre == "" {
			full = append(full, r)
		}
	}

	if low.pre == "" || len(full) > 0 {
		all = full
	}

	slices.SortStableFunc(all, func(a, b release) int { return a.compare(b.version) })

	return all
}

// raise decides whether the dependency is due, and returns nil where it is not. It goes to the newest version that is
// old enough. Where that still has a flaw, it goes to the lowest one above it with the fix, whatever its age.
func (d dependency) raise(now time.Time, left notes) (*raise, error) {
	byVersion := func(a, b use) int { return a.is.compare(b.is) }
	low, high := slices.MinFunc(d.uses, byVersion).is, slices.MaxFunc(d.uses, byVersion).is
	newer := d.newerThan(low)

	to := low

	for _, r := range newer {
		// What one place of the project has already, the others take too, so that all name the same.
		old := !r.since.IsZero() && now.Sub(r.since) >= minAge
		if !d.flawsOnly && (old || r.compare(high) == 0) {
			to = r.version
		}
	}

	if left.cover(raise{name: d.name, to: to}) {
		to = low // and a fix may still be due
	}

	flaws, err := d.flawsIn(to, low)
	if err != nil {
		return nil, err
	}

	for _, r := range newer {
		if len(flaws) == 0 {
			break
		}

		if r.compare(to) <= 0 {
			continue
		}

		still, err := d.flawsIn(r.version, low)
		if err != nil {
			return nil, err
		}

		if len(still) < len(flaws) {
			to, flaws = r.version, still
		}
	}

	r := raise{name: d.name, to: to}

	for _, f := range d.flaws {
		if !slices.Contains(flaws, f.id) {
			r.fixes = append(r.fixes, f.id)
		}
	}

	slices.Sort(r.fixes)

	for _, u := range d.uses {
		if u.is.compare(to) < 0 && (len(r.fixes) > 0 || !u.allows(to)) {
			r.from = append(r.from, u)
		}
	}

	if len(r.from) == 0 || left.cover(r) {
		return nil, nil
	}

	return &r, nil
}

// cover is whether the project left out a raise. A newer version, or a vulnerability that the note does not name, makes
// it another. So does an older version with a fix, since that may work where the one in the note did not.
func (n notes) cover(r raise) bool {
	return slices.ContainsFunc(n, func(note string) bool {
		noted, fixes, ok := parseNote(note)
		unknown := func(id string) bool { return !slices.Contains(fixes, id) }

		return ok && strings.HasPrefix(note, r.name+" ") &&
			(r.to.compare(noted) == 0 || r.to.compare(noted) < 0 && len(r.fixes) == 0) &&
			!slices.ContainsFunc(r.fixes, unknown)
	})
}

// String is the line that the check prints. It changes only with the work, since kiln knows work by its text.
func (r raise) String() string {
	line := r.name + " " + r.to.text
	if len(r.fixes) > 0 {
		line += ", which fixes " + strings.Join(r.fixes, ", ")
	}

	var from []string
	for _, u := range r.from {
		from = append(from, u.file+" has "+u.names)
	}

	return line + " (" + strings.Join(from, ", ") + ")"
}

// allows is whether the place needs no change for a version, since its name stands for that one too.
func (u use) allows(v version) bool {
	named, ok := parseVersion(u.names)
	return u.floats && (!ok || named.spans(v))
}

// endOfDay is when a day such as 2026-12-28 ends, in UTC. Where only the day of a version is known, it is out by then
// for sure. It is zero for text that is no date.
func endOfDay(day string) time.Time {
	t, err := time.Parse(time.DateOnly, day)
	if err != nil {
		return t
	}

	return t.AddDate(0, 0, 1)
}

// parseNote reads what [raise.String] wrote up to the bracket.
func parseNote(note string) (to version, fixes []string, ok bool) {
	words := strings.FieldsFunc(note, func(r rune) bool { return r == ' ' || r == ',' })
	if len(words) < 2 {
		return to, nil, false
	}

	to, ok = parseVersion(words[1])

	return to, words[2:], ok
}
