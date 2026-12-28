package settings

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/fwilkerson/kiln/internal/git"
)

// Monitors is the folder that holds a file for each [Monitor].
const Monitors = ".kiln/monitors"

// Monitor looks for work on a schedule, and starts a session on what it finds. It is one file, such as
// .kiln/monitors/bugs.md:
//
//	---
//	check: git ls-files 'bugs/*.md'
//	every: 1h
//	each: line
//	sessions: 2
//	agent: kiln:fixer
//	---
//	Fix the bug reported in {{found}}.
//
// The check prints what needs work on its standard output, and prints nothing there when all is well. It runs in
// a clean checkout of main. KILN_SINCE holds the commit up to which sessions were told all that it found.
//
// What stands above the prompt, between the lines of ---, is a key each. A file with none of them is a prompt alone.
type Monitor struct {
	// Name is the name of the file, without .md.
	Name string
	// Check finds work, by the key check. Without one, each look finds the same work: the monitor's own prompt. That is
	// the item "".
	Check string
	// Every is the time between two looks, by the key every, such as 1h. It is a day by default.
	Every time.Duration
	// From and To are the hours of the day between which a look may start, by the key between, such as 1-6. Without it
	// they are equal, and the monitor may always look. A look that has waited a day for them starts at any hour, since
	// a laptop may sleep through them.
	From, To int
	// Lines makes each line that the check prints work of its own, by each: line. Without it, all that the check prints
	// is one piece of work.
	Lines bool
	// Sessions is how many may work at once, by the key sessions. It is 1 by default, and always without Lines.
	Sessions int
	// Agent is the agent that does the work, by the key agent, such as kiln:fixer. Without it, Claude Code does it as
	// itself.
	Agent string
	// Ask keeps finished work off main until the developer accepts it, by ask: true. It is false by default.
	Ask bool
	// Recheck runs the check on the work before it lands, and refuses work that the check still finds. It is true
	// unless the file says recheck: false.
	Recheck bool
	// Review has the work need each review that [Config] names. It is true unless the file says review: false.
	Review bool
	// Prompt is the text below the keys, and starts the session's first message. The file must hold one. {{found}}
	// stands for what the check found.
	Prompt string
}

// ReadMonitor reads one monitor at main's last commit.
func ReadMonitor(ctx context.Context, main *git.Repo, name string) (Monitor, error) {
	all, err := ReadMonitors(ctx, main)

	i := slices.IndexFunc(all, func(m Monitor) bool { return m.Name == name })
	if i < 0 {
		none := fmt.Errorf("main holds no %s/%s.md, and what is not committed there does not count", Monitors, name)
		return Monitor{}, cmp.Or(err, none)
	}

	return all[i], nil
}

// ReadMonitors reads each monitor at main's last commit. It returns those it can read beside an error for the rest.
func ReadMonitors(ctx context.Context, main *git.Repo) ([]Monitor, error) {
	files, err := main.MainFiles(ctx, Monitors)
	if err != nil {
		return nil, err
	}

	var (
		all []Monitor
		bad []error
	)

	for _, file := range files {
		name, ok := strings.CutSuffix(path.Base(file), ".md")
		if !ok {
			continue
		}

		text, err := main.MainFile(ctx, file)
		if errors.Is(err, git.ErrMissing) { // a symlink that leads out of the repository, or nowhere
			bad = append(bad, fmt.Errorf("%s: %w", file, err))
			continue
		} else if err != nil {
			return nil, err
		}

		m, err := parseMonitor(name, text)
		if err = cmp.Or(git.ValidateName(name), err); err != nil {
			bad = append(bad, fmt.Errorf("%s: %w", file, err))
			continue
		}

		all = append(all, m)
	}

	return all, errors.Join(bad...)
}

// keys are the settings of a monitor.
var keys = []string{"check", "every", "between", "each", "sessions", "agent", "ask", "recheck", "review"}

func (m *Monitor) set(key, value string) error {
	var err error
	if value == "" {
		err = errors.New("it has no value, so leave out the key")
	}

	switch key {
	case "check":
		m.Check = value
	case "agent":
		m.Agent = value
	case "every":
		m.Every, err = time.ParseDuration(value)
		if err == nil && m.Every <= 0 {
			err = errors.New("it must be more than 0")
		}
	case "between":
		from, to, _ := strings.Cut(value, "-")

		var bad error

		m.From, err = strconv.Atoi(from)
		m.To, bad = strconv.Atoi(to)
		if err != nil || bad != nil || min(m.From, m.To) < 0 || max(m.From, m.To) > 24 || m.From == m.To {
			err = errors.New("it must be two hours from 0 to 24, such as 1-6")
		}
	case "each":
		m.Lines = value == "line"
		if !m.Lines {
			err = errors.New("it can only be line")
		}
	case "sessions":
		m.Sessions, err = strconv.Atoi(value)
		if err == nil && m.Sessions < 1 {
			err = errors.New("it must be at least 1")
		}
	case "ask":
		m.Ask, err = strconv.ParseBool(value)
	case "recheck":
		m.Recheck, err = strconv.ParseBool(value)
	case "review":
		m.Review, err = strconv.ParseBool(value)
	default:
		return fmt.Errorf("no key is named %q. The keys are %s", key, strings.Join(keys, ", "))
	}

	if err != nil {
		return fmt.Errorf("%s: %q: %w", key, value, err)
	}

	return nil
}

func parseMonitor(name, text string) (Monitor, error) {
	m := Monitor{Name: name, Every: 24 * time.Hour, Sessions: 1, Recheck: true, Review: true}

	lines := strings.Split(strings.TrimSpace(text), "\n")
	rule := func(line string) bool { return strings.TrimSpace(line) == "---" }
	if rule(lines[0]) {
		end := slices.IndexFunc(lines[1:], rule) + 1
		if end == 0 {
			return m, errors.New("a second line of --- must end its settings")
		}

		for _, line := range lines[1:end] {
			line = strings.TrimSpace(line)
			if line == "" || strings.HasPrefix(line, "#") {
				continue
			}

			key, value, _ := strings.Cut(line, ":")
			if err := m.set(key, strings.TrimSpace(value)); err != nil {
				return m, err
			}
		}

		lines = lines[end+1:]
	} else {
		// Settings that do not start the file would pass for a prompt, and start a session at each look.
		for _, line := range lines {
			if key, _, ok := strings.Cut(strings.TrimSpace(line), ":"); ok && slices.Contains(keys, key) {
				return m, fmt.Errorf("it holds %s: and does not start with ---. Start it with its settings between "+
					"two lines of ---, or with those two lines alone", key)
			}
		}
	}

	if m.Sessions > 1 && !m.Lines {
		return m, fmt.Errorf("sessions: %d needs each: line. Without it, one session gets all that the check prints",
			m.Sessions)
	}

	m.Prompt = strings.TrimSpace(strings.Join(lines, "\n"))
	if m.Prompt == "" {
		return m, errors.New("it holds no prompt")
	}

	return m, nil
}
