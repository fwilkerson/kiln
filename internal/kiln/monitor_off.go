package kiln

import (
	"context"
	"fmt"
	"io"
	"slices"
)

// MonitorOff turns the monitor name off, so kiln monitor run with no name skips it, until MonitorOn turns it on. With
// no name, it turns off each monitor main's tip holds. It refuses a name main's tip holds no monitor of. It prints a
// line for the monitor named, or for each monitor it turned off. The book in state.json holds the list of monitors
// that are off, so MonitorOff commits nothing. It answers an error when kiln cannot read main's monitors or write the
// book.
func (r *Repo) MonitorOff(ctx context.Context, name Spec, out io.Writer) error {
	names, err := r.switching(ctx, name)
	if err != nil {
		return err
	}

	var changed []Spec
	err = r.store.update(func(b *book) error {
		changed = nil
		for _, n := range names {
			if !b.off(n) {
				b.Off, changed = append(b.Off, n), append(changed, n)
			}
		}

		return nil
	})

	for _, n := range said(name, changed, err) {
		fmt.Fprintf(out, "the monitor %s is off, until kiln monitor on %s\n", n, n)
	}

	return err
}

// MonitorOn turns the monitor name on, after MonitorOff turned it off. With no name, it turns on each monitor that is
// off. It refuses a name main's tip holds no monitor of. It prints a line for the monitor named, or for each monitor it
// turned on. It answers an error when kiln cannot read main's monitors or write the book.
func (r *Repo) MonitorOn(ctx context.Context, name Spec, out io.Writer) error {
	if _, err := r.switching(ctx, name); err != nil {
		return err
	}

	var changed []Spec
	err := r.store.update(func(b *book) error {
		changed = slices.DeleteFunc(slices.Clone(b.Off), func(n Spec) bool { return name != "" && n != name })
		b.Off = slices.DeleteFunc(b.Off, func(n Spec) bool { return slices.Contains(changed, n) })
		return nil
	})

	for _, n := range said(name, changed, err) {
		fmt.Fprintf(out, "the monitor %s is on\n", n)
	}

	return err
}

// switching answers the monitors that kiln monitor off or on changes, given name. That is name alone, or with no
// name, each monitor main's tip holds, including each that kiln refuses. It refuses a name main's tip holds no
// monitor of.
func (r *Repo) switching(ctx context.Context, name Spec) ([]Spec, error) {
	_, _, reads, err := r.mainMonitors(ctx)
	if err != nil {
		return nil, err
	}

	names := make([]Spec, len(reads))
	for i, d := range reads {
		names[i] = d.name
	}

	switch {
	case name == "":
		return names, nil
	case !slices.Contains(names, name):
		return nil, fmt.Errorf("%w: %s at main's tip holds no monitor %s", errRefused, monitorsDir, name)
	}

	return []Spec{name}, nil
}

// said answers the monitors that each get a line from kiln monitor off or on. That is name, or else each of changed.
// It answers none when err, the error from updating the book, is not nil.
func said(name Spec, changed []Spec, err error) []Spec {
	switch {
	case err != nil:
		return nil
	case name != "":
		return []Spec{name}
	}

	return changed
}

// off is whether kiln monitor off turned the monitor name off.
func (b *book) off(name Spec) bool {
	return slices.Contains(b.Off, name)
}
