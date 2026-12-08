package kiln

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"slices"
	"strings"
	"time"

	"github.com/fwilkerson/kiln/internal/tui"
)

// standing is where a monitor stands, as kiln status, kiln monitor show and kiln tui show it.
type standing struct {
	// result is what its last run came to, such as healthy, or held: stopped. It is "" for a monitor that never ran.
	result string
	// outcome is the outcome of the fix the result names, or needs you where the monitor fixes nothing, or "". fixed
	// is whether the result names a fix.
	outcome string
	fixed   bool
	// rec is the book's record of the fix while the book says where it stands, or nil. That is while its accepted
	// landing is queued or building, or while the kiln that fixes it is gone.
	rec *record
	// summary is the check's summary, the report's summary, the session's error, or why the check couldn't run. A
	// landed fix's is its landing's title, but for a gauge's, which keeps the reading.
	summary, report string
	// last is when its last run started, and next when it is due again. Each is zero for a monitor that never ran.
	last, next time.Time
	// skipped is when kiln last skipped it, since its last run, and skip the summary of that skip. skipped is zero
	// when kiln did not.
	skipped time.Time
	skip    string
	// off is whether kiln monitor off turned it off.
	off bool
}

// standing is where m stands, from its history. rec is the record of its fix, if the book holds one. An accepted
// landing is worded from rec, since the ledger's last outcome still says the fix waits on its branch.
func (h *history) standing(m monitor, rec *record) standing {
	switch {
	case h == nil:
		return standing{}
	case h.last.Kind == "":
		return standing{skipped: h.skipped.At, skip: h.skipped.Summary}
	}

	s := standing{last: h.last.At, next: h.next(m), skipped: h.skipped.At, skip: h.skipped.Summary}
	e := h.last
	switch {
	case e.Past:
		s.result, s.summary = e.Found, e.Summary
	case e.Found == foundHeld && h.lastFinding.Kind != "":
		s.found(h, h.lastFinding)
		s.result = foundHeld + ": " + s.result
	case e.Found == foundFix || e.Found == outNeedsYou:
		s.found(h, e)
	default:
		s.result, s.summary = e.Found, e.Summary
	}

	switch {
	case s.fixed && rec.fixHalted():
		s.result, s.rec = tui.Halted.String(), rec
	case s.fixed && rec.fixLanding():
		s.result, s.rec = landingResult(rec.State), rec
		if run, found := h.running[rec.Build]; found && rec.State == building {
			s.result += ": " + run.reason.shown()
		}
	}

	return s
}

// found sets s to the result of the monitor line e: its fix's outcome, or needs you without a fix. h is the
// monitor's history.
func (s *standing) found(h *history, e entry) {
	s.outcome, s.fixed = h.result(e), e.Found == foundFix
	s.result = fixResult(s.outcome)
	s.summary, s.report = h.fixSummary(e), h.outcomes[e.Build].Report
}

// fixLanding reports whether r, which may be nil, is a monitor's fix whose accepted landing is queued or building.
func (r *record) fixLanding() bool {
	if r == nil {
		return false
	}

	return r.Monitor && r.landing()
}

// fixHalted reports whether r, which may be nil, is a monitor's fix whose kiln is gone mid-fix or mid-landing.
func (r *record) fixHalted() bool {
	return r != nil && r.Monitor && r.halted()
}

// landingResult is the result of a monitor whose accepted fix's landing is in the state st.
func landingResult(st state) string {
	if st == building {
		return "accepted, landing"
	}

	return "accepted, lands at the next kiln monitor run"
}

// fixResult is a fix's outcome, in the words kiln status shows.
func fixResult(outcome string) string {
	switch outcome {
	case "":
		return "fix building"
	case outWaits:
		return "waiting on the developer"
	case outDropped:
		return "cut short"
	}

	return outcome
}

// monitorStatus shows each monitor main's tip holds. A line holds its result, when it last ran, and when it runs
// next. Its summary follows.
func (r *Repo) monitorStatus(ctx context.Context, out io.Writer) error {
	// A missing main fails the status, while a kiln.json kiln cannot read only hides the monitors.
	main, _, reads, err := r.mainMonitors(ctx)
	switch {
	case main == "":
		return err
	case err != nil || len(reads) == 0:
		return nil
	}

	entries, err := r.store.entries()
	if err != nil {
		return err
	}

	k, err := r.store.read()
	if err != nil {
		return err
	}

	all := histories(entries)
	now := r.now()
	fmt.Fprintln(out, "monitors:")
	for _, d := range reads {
		h, rec := all[d.name], k.find(d.name)
		s := refusedStanding(d)
		head := s.result
		if d.refused == nil {
			s = h.standing(d.monitor, rec)
			s.off = k.off(d.name)
			head = s.when(s.scheduled(h, d.monitor, now))
			if s.result != "" {
				head = s.result + ", " + head
			}
		}

		fmt.Fprintf(out, "%s: %s\n", d.name, head)
		for _, line := range s.lines(d.name, rec) {
			fmt.Fprintln(out, indent(line))
		}
	}

	return nil
}

// refusedStanding is where the monitor d stands while kiln refuses it at main's tip: refused, with why.
func refusedStanding(d monitorRead) standing {
	if d.refused == nil {
		return standing{}
	}

	return standing{result: foundRefused, summary: d.refused.Error()}
}

// lines are what kiln status shows below the monitor name's line. They are its summary, why its fix stopped, and the
// command to run next. A skip for the login shell comes first, with the skip's summary, which says how the read failed.
// rec is the record of its fix, if it has one.
func (s standing) lines(name Spec, rec *record) []string {
	var lines []string
	if !s.skipped.IsZero() && !strings.HasPrefix(s.skip, offlineSkip) {
		lines = append(lines, s.skip)
	}

	if s.summary != "" {
		lines = append(lines, s.summary)
	}

	// A report is long, so status shows only a stopped fix's, which says what failed.
	if s.outcome == outStopped && s.report != "" {
		lines = append(lines, s.report)
	}

	if next := s.step(name, rec); next != "" {
		lines = append(lines, "next: "+next)
	}

	return lines
}

// step is the command the developer runs next on the monitor name. rec is the record of its fix, if the book holds
// one. It says where the fix stands now, such as an accepted landing that stopped, which the ledger's outcome can't.
func (s standing) step(name Spec, rec *record) string {
	switch {
	case rec != nil && rec.Monitor:
		return fixStep(*rec)
	case s.waitsOnRepair():
		return tendStep(name)
	}

	return fixNext(name, s.outcome)
}

// repairs are the results of a monitor's last run that wait on a repair, which kiln tend takes. A bare held is a
// check or gauge held since it ran past kiln.json's timeout, so it couldn't run.
var repairs = []string{outStopped, outNeedsYou, outFailed, outCouldNot, foundRefused, foundHeld}

// waitsOnRepair is whether the monitor's last run, as s holds it, waits on a repair. A hold leaves it waiting.
func (s standing) waitsOnRepair() bool {
	return slices.Contains(repairs, s.unheld())
}

// unheld is the monitor result as kiln status words it, without the held prefix.
func (s standing) unheld() string {
	return strings.TrimPrefix(s.result, foundHeld+": ")
}

// scheduled sets when s says the monitor m runs next. starts decides it, from m's history h, at the time now. It
// answers whether a look at now starts m.
func (s *standing) scheduled(h *history, m monitor, now time.Time) bool {
	at, start := h.starts(m, now)
	s.next = at
	return start
}

// skipReason is why kiln skipped a monitor, as kiln status shows it, from the summary of its skip line. It is "with no
// connection", or "as kiln could not read the login shell's environment".
func skipReason(summary string) string {
	if strings.HasPrefix(summary, offlineSkip) {
		return "with no connection"
	}

	return "as kiln could not read the login shell's environment"
}

// when says when the monitor last ran, when kiln skipped it since, and when it runs next. A look now starts the
// monitor when start is true. For a disabled monitor, the answer ends with "off" and gives no time for the next run.
func (s standing) when(start bool) string {
	last := "never ran"
	if !s.last.IsZero() {
		last = "last ran " + shownTime(s.last.Local())
	}

	if !s.skipped.IsZero() {
		last += ", skipped " + shownTime(s.skipped.Local()) + " " + skipReason(s.skip)
	}

	switch {
	case s.off:
		return last + ", off"
	case start:
		return last + ", runs at the next kiln monitor run"
	}

	return last + ", runs next after " + shownTime(s.next.Local())
}

// fixNext is the command the developer runs next on the fix of the monitor name, which ended with outcome. It is ""
// when the developer has nothing to run.
func fixNext(name Spec, outcome string) string {
	switch outcome {
	case outStopped:
		return tendStep(name)
	case outWaits:
		// A fix holds a commit for each round, so git show would print the last round alone.
		return fmt.Sprintf("read it with git diff main...kiln/%s, then run kiln accept %s, or kiln reject %s", name,
			name, name)
	}

	return ""
}

// MonitorShow shows how the last run of the monitor name ended, such as in a tab a notify program opens. It writes
// an OSC 9 sequence first, so a terminal such as Ghostty notifies from that tab. The result follows, with its
// summary, report or error, and the command to run next. Then it waits for return on in. It refuses a monitor the
// ledger holds no run of.
func (r *Repo) MonitorShow(name Spec, in io.Reader, out io.Writer) error {
	s, next, err := r.lastStanding(name)
	if err != nil {
		return err
	}

	// The body starts with kiln:, so a monitor named 4 can't read as OSC 9;4, a progress bar Ghostty draws.
	fmt.Fprintf(out, "\x1b]9;kiln: %s %s\a", name, s.result)
	fmt.Fprintf(out, "%s: %s, at %s\n", name, s.result, shownTime(s.last.Local()))
	for _, text := range []string{s.summary, s.report} {
		if text != "" {
			fmt.Fprintln(out, indent(text))
		}
	}

	if next != "" {
		fmt.Fprintln(out, indent("next: "+next))
	}

	fmt.Fprint(out, "\nPress return to close.")
	_, _ = bufio.NewReader(in).ReadString('\n')
	return nil
}

// lastStanding is where the monitor name stands after its last run, and the command the developer runs next, or "".
// It refuses a monitor the ledger holds no run of.
func (r *Repo) lastStanding(name Spec) (standing, string, error) {
	entries, err := r.store.entries()
	if err != nil {
		return standing{}, "", err
	}

	// A skip is no run.
	h := histories(entries)[name]
	if h == nil || h.last.Kind == "" {
		return standing{}, "", fmt.Errorf("%w: the ledger holds no run of a monitor %s", errRefused, name)
	}

	k, err := r.store.read()
	if err != nil {
		return standing{}, "", err
	}

	rec := k.find(name)
	s := h.standing(monitor{Name: name}, rec)
	return s, s.step(name, rec), nil
}
