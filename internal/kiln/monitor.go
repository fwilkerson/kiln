package kiln

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"os"
	"path"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/fwilkerson/kiln/internal/git"
	"github.com/fwilkerson/kiln/internal/plain"
)

const (
	monitors = ".kiln/monitors"
	// checkTime bounds one run of a check, and gateTime one run of the gate.
	checkTime = time.Hour
	gateTime  = time.Hour
)

// keys are the settings of a monitor.
var keys = []string{"check", "every", "between", "each", "sessions", "agent", "ask", "recheck", "review"}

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
// The check prints what needs work on its standard output, and prints nothing there when all is well. It runs as a
// [script] in a clean checkout of main. KILN_SINCE holds the commit up to which sessions were told all that it found.
type Monitor struct {
	Name string
	// Check finds work. Without one, each look finds the same work: the monitor's own prompt. That is the item "".
	Check string
	// Every is the time between two looks.
	Every time.Duration
	// From and To are the hours of the day between which a look may start. They are equal for a monitor that may
	// always look. A look that has waited a day for them starts at any hour, since a laptop may sleep through them.
	From, To int
	// Lines makes each line that the check prints work of its own. Otherwise all it prints is one piece of work.
	Lines bool
	// Sessions is how many may work at once. It is 1 without Lines.
	Sessions int
	// Agent is the agent that does the work, such as kiln:fixer.
	Agent string
	// Ask keeps finished work off main until the developer accepts it.
	Ask bool
	// Recheck runs the check on the work before it lands, and refuses work that the check still finds.
	Recheck bool
	// Review is false for work that needs none.
	Review bool
	// Prompt starts the session's first message. {{found}} stands for what the check found.
	Prompt string
}

// due is whether m may look at a time, after its last look. More work has it look early, once a session is free for it.
func (m Monitor) due(now time.Time, last Watch, jobs []JobNow) bool {
	since := last.At.Add(m.Every)
	if last.At.IsZero() {
		since = last.Met
	}

	if m.From != m.To {
		hour := now.Hour()
		if m.From < m.To && (hour < m.From || hour >= m.To) || m.From > m.To && hour < m.From && hour >= m.To {
			return now.Sub(since) >= 24*time.Hour
		}
	}

	return last.More && m.free(jobs) > 0 || !now.Before(since)
}

// found splits what the check printed into pieces of work. It leaves out colors, and makes the rest valid UTF-8, which
// the book can give back as it is.
func (m Monitor) found(out string) []string {
	out = strings.TrimSpace(plain.Text(strings.ToValidUTF8(out, string(utf8.RuneError))))
	if out == "" {
		return nil
	}

	if !m.Lines {
		return []string{out}
	}

	var items []string
	for line := range strings.Lines(out) {
		if line = strings.TrimSpace(line); line != "" && !slices.Contains(items, line) {
			items = append(items, line)
		}
	}

	return items
}

// free is how many more sessions may start beside those in jobs.
func (m Monitor) free(jobs []JobNow) int {
	free := m.Sessions
	for _, j := range jobs {
		if j.From != m.Name || j.Spec {
			continue
		}

		if !m.Lines {
			return 0
		}

		// A job that waits for the developer keeps its item, and holds up no other.
		if j.State == Working && !j.Waits() {
			free--
		}
	}

	return free
}

// look runs the check in dir.
func (m Monitor) look(ctx context.Context, dir, since string) ([]string, error) {
	if m.Check == "" {
		return []string{""}, nil
	}

	ctx, cancel := context.WithTimeout(ctx, checkTime)
	defer cancel()

	var out, failed bytes.Buffer

	env := append(git.PlainPaths(os.Environ()), "KILN_SINCE="+since) // a line may be a path, as git ls-files prints it
	if err := script(ctx, dir, m.Check, &out, &failed, env...); err != nil {
		return nil, fmt.Errorf("the check failed: %w\n%s", err, tail(out.String()+failed.String(), 20))
	}

	return m.found(out.String()), nil
}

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

// Monitors reads each monitor at main's tip. It returns those it can read beside an error for the rest.
func (r *Repo) Monitors(ctx context.Context) ([]Monitor, error) {
	files, err := r.git.MainFiles(ctx, monitors)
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

		text, err := r.git.MainFile(ctx, file)
		if errors.Is(err, git.ErrMissing) { // a symlink that leads out of the repository, or nowhere
			bad = append(bad, fmt.Errorf("%s: %w", file, err))
			continue
		} else if err != nil {
			return nil, err
		}

		m, err := parseMonitor(name, text)
		if err = cmp.Or(validateName(name), err); err != nil {
			bad = append(bad, fmt.Errorf("%s: %w", file, err))
			continue
		}

		all = append(all, m)
	}

	return all, errors.Join(bad...)
}

func (r *Repo) monitor(ctx context.Context, name string) (Monitor, error) {
	all, err := r.Monitors(ctx)

	i := slices.IndexFunc(all, func(m Monitor) bool { return m.Name == name })
	if i < 0 {
		none := fmt.Errorf("main holds no %s/%s.md, and what is not committed there does not count", monitors, name)
		return Monitor{}, cmp.Or(err, none)
	}

	return all[i], nil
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

// tail returns the last lines of what a program printed, without colors, and at most 8,000 bytes of them.
func tail(text string, lines int) string {
	text = strings.TrimSpace(plain.Text(text))
	all := strings.Split(text, "\n")
	text = strings.Join(all[max(0, len(all)-lines):], "\n")

	return strings.ToValidUTF8(text[max(0, len(text)-8000):], "")
}
