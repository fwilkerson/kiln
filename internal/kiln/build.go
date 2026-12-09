package kiln

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/git"
)

// unknownReset is how long a usage limit that names no reset pauses a build.
const unknownReset = 5 * time.Minute

// Fire builds each queued spec, one at a time, until none is queued. It works in the specs' lane, beside a kiln
// monitor run. A build that was building when kiln last stopped goes on first, in the same session. So does a queued
// landing of accepted amendments, which a kiln accept left. A build whose session never began starts a new one. Fire
// refuses while another kiln fire, or a kiln accept that lands a spec, holds the specs' lane. It refuses while kiln is
// being reinstalled. It skips a monitor's fix.
func (r *Repo) Fire(ctx context.Context, out io.Writer) error {
	return r.run(ctx, out, inLane{lane: specsLane, holder: runHolder})
}

// run builds the queued records of in's lane, or only the one in names. kiln accept and kiln tend start a run for a
// name, and kiln fire starts one for each spec. It first recovers what a dead kiln left in the lane. The unlock field
// of in is unused.
func (r *Repo) run(ctx context.Context, out io.Writer, in inLane) error {
	unlock, err := r.lockLane(in.lane, in.holder)
	if err != nil {
		return err
	}

	unlock = sync.OnceFunc(unlock)
	defer unlock()
	unshare, err := shareBuilds()
	if err != nil {
		return err
	}

	defer unshare()

	if _, err := r.takeUp(ctx, out, in.lane); err != nil {
		return err
	}

	in.unlock = unlock
	return r.buildEach(ctx, out, in)
}

// inLane is what a kiln builds in the lane it holds. It builds each record of lane, or only the one named only, if it
// is not "". holder names the kiln, as lockLane writes it. unlock frees the lane once take finds no record left.
type inLane struct {
	lane   lane
	only   Spec
	holder string
	unlock func()
}

// buildEach builds each record that take marks building in the lane, until none is left.
func (r *Repo) buildEach(ctx context.Context, out io.Writer, in inLane) error {
	for first := true; ; first = false {
		rec, found, err := r.take(in, first)
		if err != nil || !found {
			return err
		}

		b := &build{r: r, rec: rec, tree: r.tree(rec.Name), out: out}
		if err := b.settle(ctx, b.run(ctx)); err != nil {
			return err
		}

		b.waits(ctx)
		b.notifyLanding(ctx, in.only)
		if err := b.readGauges(ctx); err != nil {
			return err
		}
	}
}

// take marks the next record of the lane building, as book.next picks it. Once none is left, it unlocks the lane.
// A run's first take queues again each record a dead kiln left building, as requeue says, in the same update. So a
// record a kiln takes up again goes from building to building, and no kill leaves it queued between. A later take
// queues none again: a record left building by then is this kiln's own.
func (r *Repo) take(in inLane, first bool) (rec record, found bool, err error) {
	err = r.store.update(func(b *book) error {
		if first {
			b.requeue(in.lane)
		}

		rec, found = b.next(in.lane, in.only, os.Getpid())
		// A landing queued after this update finds the lane free, so no kiln accept counts on this run. kiln monitor
		// run never unlocks here: it lands queued landings only as it starts.
		if !found {
			in.unlock()
		}

		return nil
	})

	return rec, found, err
}

// settle stops the build for err, the error its run ended with. It answers the context's error once kiln is
// interrupted, which ends kiln fire. A build out of rounds is stopped first, and answers nil even then.
func (b *build) settle(ctx context.Context, err error) error {
	if b.rec.Monitor {
		return b.fixSettle(ctx, err)
	}

	if s, ok := errors.AsType[*outOfRounds](err); ok {
		b.stop(s.stop)
		return nil
	}

	if ctx.Err() != nil {
		return ctx.Err()
	}

	if err != nil {
		b.stop(kilnStop(err))
	}

	return nil
}

// kilnStop is the stop of a build for err, an error of kiln's, not its gate's.
func kilnStop(err error) stop { return stop{Why: couldNotGoOn + err.Error(), Kind: stopKiln} }

// couldNotGoOn starts the Why of a build stopped for an error of kiln's.
const couldNotGoOn = "kiln could not go on with the build: "

// waits tells the developer when the build ended waiting on them: stopped, waiting for UAT, or waiting on its branch.
// A spec's build notifies, then prints its summary. A fix's landing prints its summary alone, since notifyLanding
// decides whether it notifies.
func (b *build) waits(ctx context.Context) {
	k, err := b.r.store.read()
	if err != nil {
		b.say("kiln could not read where it stands: %v", err)
		return
	}

	rec := k.find(b.rec.Name)
	if rec == nil || !slices.Contains([]state{stopped, landed, amended}, rec.State) {
		return
	}

	lines := b.r.sumUp(ctx, *rec, b.tree, b.landed)
	if !rec.Monitor {
		b.r.notify(ctx, b.r.specNoticeOf(*rec, lines, b.landed), b.out)
	}

	for _, line := range lines {
		fmt.Fprintln(b.out, indent(line))
	}
}

// notifyLanding notifies a fix's landing that kiln monitor run took up as it started, for landings alone. No
// developer reads that run's output. kiln accept, run for the fix's name, prints the landing to the developer.
func (b *build) notifyLanding(ctx context.Context, only Spec) {
	// A fix's landing only lands or stops, as landingStops says, and either notifies.
	if only == landings && b.fix != nil {
		b.r.notifyFix(ctx, b.rec.Name, b.landed, b.out)
	}
}

// build is one build of a spec, or the landing of an accepted one.
type build struct {
	r    *Repo
	rec  record
	tree git.Worktree
	out  io.Writer
	// landed is the commit the build moved main to, once it has, and onto the commit main stood at before.
	landed, onto git.Rev
	// side is what each session may write, once read.
	side *sides
	// order is when the build's sessions run, and job what the build works for: a spec, or a monitor's fix.
	order order
	job   job
	// auditing is the commit auditTry checked out in the audit's worktree, which undo puts back after each run.
	auditing git.Rev
	// mu guards rec while two sessions run at once. set, now and say hold it.
	mu sync.Mutex
	// fix is a monitor's fix, or nil for a spec's build.
	fix *fixing
}

// now is the build's record, as its last set left it.
func (b *build) now() record {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.rec
}

// outOfRounds is a build that met a setback past its last round, or that no session can resolve.
type outOfRounds struct{ stop }

func (s *outOfRounds) Error() string { return s.Why }

func (b *build) run(ctx context.Context) error {
	if done, err := b.landedBefore(ctx); err != nil || done {
		return err
	}

	if b.rec.Monitor {
		return b.landFix(ctx)
	}

	if err := b.goOn(ctx); err != nil {
		return err
	}

	return b.work(ctx)
}

// landedBefore records the landing that moved main before kiln died, and starts no session. A spec's build waits for
// UAT, or is retired, and a fix ends landed. It answers whether main holds the record's landing.
func (b *build) landedBefore(ctx context.Context) (bool, error) {
	if held, err := b.r.holdsLanding(ctx, b.rec); err != nil || !held {
		return false, err
	}

	b.landed, b.onto = b.rec.Landing, b.rec.Onto
	if b.rec.Monitor {
		f, err := b.r.fixOf(ctx, b.rec)
		if err != nil {
			return true, err
		}

		b.fix = f
		f.end(outLanded, "", "")
		return true, nil
	}

	return true, b.onMain(ctx, b.rec.Landing)
}

// holdsLanding is whether main holds rec.Landing: the commit the landing moved main to, or was moving it to.
func (r *Repo) holdsLanding(ctx context.Context, rec record) (bool, error) {
	if rec.Landing == "" {
		return false, nil
	}

	main, err := r.mainTip(ctx)
	if err != nil {
		return false, err
	}

	base, err := r.git.MergeBase(ctx, main, rec.Landing)
	return base == rec.Landing, err
}

// goOn takes a spec's build up where kiln left it. It starts its sessions, or merges main into the work once kiln
// tend saw to it. A landing cut off left the branch where it moved it.
func (b *build) goOn(ctx context.Context) error {
	s, err := b.sides(ctx)
	if err != nil {
		return err
	}

	b.order, b.job = s.order, specJob{}
	b.ledger(ctx)
	if err := b.unland(ctx); err != nil {
		return err
	}

	if b.rec.Code.Session == "" {
		return b.start(ctx, s)
	}

	return b.tended(ctx)
}

// tended merges main into a build kiln tend saw to, once, as mergeMain says. A conflict's round clears MergeMain in
// its own write, so a killed kiln never owes it twice. A kill after a clean merge merges nothing again.
func (b *build) tended(ctx context.Context) error {
	if !b.now().MergeMain {
		return nil
	}

	if err := b.mergeMain(ctx); err != nil || !b.now().MergeMain {
		return err
	}

	b.set(func(r *record) { r.MergeMain = false })
	return nil
}

// ledger writes the build's first line, unless its session began. A spec approved before kiln kept a ledger has no
// build ID, and its build gets one where it stands.
func (b *build) ledger(ctx context.Context) {
	fresh := b.rec.Build == ""
	if fresh {
		b.set(func(r *record) { r.Build = newBuild() })
	}

	if fresh || b.rec.Code.Session == "" {
		b.begin(ctx)
	}
}

// keepFailingAtMain records the tests that fail at main, the first time a gate of the build's code names any.
func (b *build) keepFailingAtMain(atMain []string) {
	if b.now().FailingAtMain == nil && len(atMain) > 0 {
		b.set(func(r *record) { r.FailingAtMain = atMain })
	}
}

// findings runs the audit, unless it has read the work. It runs it again when the work changed a path kiln.json's
// reaudit names otherwise than the audit last read. That audit reads the change alone. It counts as a round, and
// past the last one the build stops. route owes the findings to the sessions, in the write that records the audit's
// read. It answers whether the audit found any.
func (b *build) findings(ctx context.Context, route func(r *record, findings string, why reason)) (bool, error) {
	head, err := b.r.git.Head(ctx, b.tree)
	if err != nil {
		return false, err
	}

	why := reason{Why: whyFindings}
	if b.rec.Audited != "" {
		again, err := b.r.reaudits(ctx, b.rec.Audited, head)
		if err != nil || !again {
			return false, err
		}

		if why, err = b.reauditRound(); err != nil {
			return false, err
		}
	}

	return b.audit(ctx, b.rec.Audited != "", func(r *record, findings string) { route(r, findings, why) })
}

// reauditRound counts an audit past the first as a round of the code session's. Past the last round, it stops the
// build, so no change the audit has not read lands.
func (b *build) reauditRound() (reason, error) {
	rounds := b.limit()
	if b.rec.Code.Rounds >= rounds {
		return reason{}, &outOfRounds{stop{Why: "the work changed a path the audit must read, after its last round"}}
	}

	b.set(func(r *record) { r.Code.Rounds++ })
	b.say("the work changed a path the audit must read; it reads that change, round %d of %d", b.rec.Code.Rounds,
		rounds)
	return reason{Why: whyFindings, Round: b.rec.Code.Rounds, Rounds: rounds}, nil
}

// limit is the rounds kiln.json gave the build's last gate, or 0 before any gate ran.
func (b *build) limit() int {
	if b.rec.Limit == nil {
		return 0
	}

	return *b.rec.Limit
}

// waitsOnBranch leaves the build on its branch when head holds the spec's amendments, unless the developer accepted
// them. A failed read of the amendments leaves it there too, with the error. It answers whether it left it there.
func (b *build) waitsOnBranch(ctx context.Context, head git.Rev) (bool, error) {
	if b.rec.Accepted {
		return false, nil
	}

	amendments, found, err := b.r.git.Show(ctx, head, b.rec.Name.amendPath())
	if err == nil && !found {
		return false, nil
	}

	var outcome []entry
	if err == nil {
		outcome = []entry{{Kind: outcomeKind, Outcome: outWaits, Amendments: string(amendments)}}
	}

	b.set(func(r *record) { r.State, r.Amendments = amended, string(amendments) }, outcome...)

	b.say("waits on %s, with amendments for UAT", b.rec.Name.branch())
	return true, err
}

// waitOrLand takes a spec's build, split or not, to its branch or to main, once the audit sends nothing back.
// The build waits on its branch while its commit holds amendments the developer has not accepted. Otherwise, it lands,
// and an accepted spec is retired in the landing. It answers what kept the work from landing, for the build to send
// back.
func (b *build) waitOrLand(ctx context.Context) (setback, error) {
	head, err := b.r.git.Head(ctx, b.tree)
	if err != nil {
		return setback{}, err
	}

	if waits, err := b.waitsOnBranch(ctx, head); err != nil || waits {
		return setback{}, err
	}

	var retire retiring
	if b.rec.Accepted {
		retire = b.retire
	}

	onMain, back, err := b.land(ctx, head, retire, b.allowed()...)
	if err != nil || back.report != "" {
		return back, err
	}

	return setback{}, b.onMain(ctx, onMain)
}

// onMain records the build's work on main, at the commit at, and drops its checkouts. An accepted spec is retired, as
// end retires it. Any other waits for UAT.
func (b *build) onMain(ctx context.Context, at git.Rev) error {
	b.landed = at
	if b.rec.Accepted {
		if err := b.r.end(ctx, b.now(), entry{Outcome: outAccepted}); err != nil {
			return err
		}

		b.say("accepted, and main is at %s", short(at))
		return nil
	}

	if err := b.r.dropCheckouts(ctx, b.rec.Name); err != nil {
		return err
	}

	b.set(func(r *record) { r.State, r.Before, r.Landing, r.Onto, r.LandedAt = landed, "", "", "", at },
		entry{Kind: outcomeKind, Outcome: outLanded})
	b.say("landed on main at %s, and waits for UAT", short(at))
	return nil
}

// allowed returns the paths under .kiln/ that an accepted spec's landing changes: it retires the spec. Only the
// landing's gate takes them, since kiln's commit changes them there. A fix changes none.
func (b *build) allowed() []string {
	if b.rec.Accepted && !b.rec.Monitor {
		return b.rec.Name.files()
	}

	return nil
}

// sessionWork commits what the session left, and answers the commit. A merge the session left unfinished is no
// work, so kiln never commits its conflict markers. sessionWork commits nothing then, and answers the merge as a
// conflict, for the session.
func (b *build) sessionWork(ctx context.Context) (git.Rev, setback, error) {
	head, err := b.r.git.Commit(ctx, b.tree, b.message("the session's work"))
	if u, ok := errors.AsType[*git.Unmerged](err); ok && b.rec.Code.Session != "" {
		return "", setback{why: whyConflict, report: fmt.Sprintf(unfinished, strings.Join(u.Files, "\n")),
			failing: u.Files}, nil
	}

	return head, setback{}, err
}

// setback is what kept the work from passing, for a session. It is a failed gate: of the work, of the work rebased
// onto main, or of the verify session's tests. It is a conflict with main, or with the proved tests. Or it is
// work that changes nothing on main. why names which, as a start line does. failing names what failed: the gate's
// failures, or the files in conflict. with changes the record in the round's own write, or alone past the last round.
// A killed kiln then leaves both or neither.
type setback struct {
	why, report string
	failing     []string
	with        func(*record)
}

// said is what kiln tells of the setback. goesBack is the developer's line as the work goes back, and stops starts
// the stop past the last round. prompt is the session's: a gate's report is its output, and any other report the
// prompt itself.
func (s setback) said() (goesBack, stops, prompt string) {
	switch s.why {
	case whyConflict:
		return "the work conflicts with main", "the work still conflicts with main", s.report
	case whyUnchanged:
		return "the work changes nothing on main", "the work still changes nothing on main", s.report
	case whyNoTest:
		return "no test fails on main's code alone", "still no test failed on main's code alone", s.report
	}

	return "the gate failed", "the gate still failed", fmt.Sprintf(gateFailed, s.report)
}

// talk runs the session l launches, and answers how it ended. A usage limit pauses the build until it resets, and the
// same session resumes. The ledger gets a line before each run of the session, with why it started, and one after. t
// is the seat's turn the run tells, or nil for an audit's run. A fix's session that a limit ended ends the fix. So
// does one that failed with no connection, as offline says. With a connection, a failed run of a fix's seat runs
// once more, from where it stopped.
//
// The audit changes nothing, so kiln checks. It runs in a worktree of its own. Each audit run's start line names the
// commit it read, and its end line each path the run changed. Then kiln puts that worktree back at the commit read.
func (b *build) talk(ctx context.Context, l claude.Launch, why reason, t *turn) (claude.Ended, error) {
	if t != nil {
		t.retry = b.fix != nil
	}

	for {
		ended, err := b.runOnce(ctx, l, why, t)
		switch {
		case err != nil:
			return ended, err
		case ended.Limit == nil:
			if lost := b.offline(ctx, l, ended); lost != nil || !t.retries(ended) {
				return ended, lost
			}

			t.retry = false
			l.Prompt, why.Why = failedRun, whyFailed
			continue
		case b.fix != nil:
			return ended, errLimitEnded
		}

		if err := b.pause(ctx, ended.Limit.Resets); err != nil {
			return ended, err
		}

		l.Prompt, why.Why = limitReset, whyLimit
	}
}

// offline answers a lostConnection when the session that l launched, a fix's, ended failed with no connection to
// Claude's API. Otherwise, it answers nil, and the run is read as any other.
func (b *build) offline(ctx context.Context, l claude.Launch, ended claude.Ended) error {
	if b.fix == nil || !ended.Failed {
		return nil
	}

	if online, _ := b.r.online(ctx); online || ctx.Err() != nil {
		return nil
	}

	return &lostConnection{why: failedWhy(ended, b.r.claude.Stderr(l.Session))}
}

// runOnce runs the session l launches once, between its start line and its end line. The update of each line marks
// t's run, as turn.starts and turn.ends say. Once kiln is interrupted, it answers the context's error. A session
// kiln's interrupt ended has not ended on its own, so how it ended says nothing. The run holds a block of ports until
// runOnce returns. With no block free, runOnce answers the error of withPorts, and runs nothing.
func (b *build) runOnce(ctx context.Context, l claude.Launch, why reason, t *turn) (claude.Ended, error) {
	l, release, err := withPorts(l)
	if err != nil {
		return claude.Ended{}, err
	}

	defer release()
	streamed, err := b.r.claude.Streamed(l.Session)
	if err != nil {
		b.say("kiln could not measure session %s's stream: %v", l.Session, err)
	}

	var read git.Rev
	if l.Role == auditRole {
		read = b.auditing
	}

	b.set(t.starts(streamed), entry{Kind: startKind, Role: l.Role, Session: l.Session, Streamed: streamed,
		PID: os.Getpid(), reason: why, Read: read})
	ended, err := b.r.claude.Run(ctx, l)
	if silent, ok := errors.AsType[*claude.Silent](err); ok {
		err = fmt.Errorf("the %s session printed nothing past %s of %s, so kiln killed it", l.Role, timeoutKey,
			shownDuration(silent.For))
	}

	end, undone := b.endLine(ctx, l, read, ended)
	var change func(*record)
	if ctx.Err() == nil && err == nil {
		change = t.ends(ended)
	}

	b.set(change, end)
	if ctx.Err() != nil {
		return ended, ctx.Err()
	}

	return ended, errors.Join(err, undone)
}

// endLine is the end line of the run that l launched, which ended as ended. An audit's names each path it changed
// since read, the commit it read, and kiln puts its worktree back there. An interrupted audit run may have changed it
// too.
func (b *build) endLine(ctx context.Context, l claude.Launch, read git.Rev, ended claude.Ended) (entry, error) {
	end := entry{Kind: endKind, Session: l.Session, Ended: how(ended), Totals: &ended.Totals}
	end.Streamed, _ = b.r.claude.Streamed(l.Session)
	if l.Role != auditRole {
		return end, nil
	}

	var err error
	end.Changed, err = b.r.undo(context.WithoutCancel(ctx), git.Worktree(l.Dir), read)
	end.heard(ended)
	return end, err
}

// pause pauses the build for a usage limit, until it resets. A limit with no reset pauses it for unknownReset.
func (b *build) pause(ctx context.Context, until time.Time) error {
	if until.IsZero() {
		until = time.Now().Add(unknownReset)
	}

	b.set(func(r *record) { r.Paused = until })
	b.say("paused for a usage limit until %s", until.Local().Format(time.Kitchen))
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-time.After(time.Until(until)):
	}

	b.set(func(r *record) { r.Paused = time.Time{} })
	return nil
}

// undo answers each path an audit run changed in its worktree at dir, committed or not, since the commit read. Then
// it puts the worktree back at read, so the next run of the audit sees only the build's work.
func (r *Repo) undo(ctx context.Context, dir git.Worktree, read git.Rev) ([]string, error) {
	head, changed, err := r.git.Status(ctx, dir)
	if err != nil {
		return nil, err
	}

	if head != read {
		committed, err := r.git.Changed(ctx, read, head)
		if err != nil {
			return nil, err
		}

		changed = append(changed, committed...)
	}

	slices.Sort(changed)
	return slices.Compact(changed), r.git.Detached(ctx, dir, read)
}

// set applies change once, to the build's stored record, and takes that record as the build's copy. A nil change
// changes nothing. The same update writes lines to the ledger, as the build's. A build with no ID writes none: its
// spec was approved before kiln kept a ledger.
//
// The stored record is the build's while it holds the build's ID. kiln queue may queue a landed spec anew while kiln
// still reads the landing's gauges. set leaves that newer record alone, and the lines stay the landed build's.
func (b *build) set(change func(*record), lines ...entry) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if change == nil {
		change = func(*record) {}
	}

	var kept *record
	err := b.r.store.update(func(k *book) error {
		if r := k.find(b.rec.Name); r != nil && r.Build == b.rec.Build {
			change(r)
			kept = new(*r)
		}

		for _, e := range lines {
			e.Build = b.rec.Build
			k.write(e)
		}

		return nil
	})

	switch {
	case err != nil:
		// The update kept nothing, so the build's copy has yet to take the change.
		change(&b.rec)
		fmt.Fprintf(b.out, "%s: kiln could not record it: %v\n", b.rec.Name, err)
	case kept != nil:
		b.rec = *kept
	}
}

// stop records the build as stopped, for s. It leaves the worktree and the session in place.
func (b *build) stop(s stop) {
	b.set(func(r *record) { r.State, r.stop, r.Paused = stopped, s, time.Time{} },
		entry{Kind: outcomeKind, Outcome: outStopped})
	b.say("stopped: %s", strings.SplitN(s.Why, "\n", 2)[0])
}

func (b *build) say(format string, args ...any) {
	fmt.Fprintf(b.out, "%s: %s\n", b.now().Name, fmt.Sprintf(format, args...))
}

func (b *build) message(what string) string {
	if b.rec.Monitor {
		return fmt.Sprintf("fix(%s): %s\n\nkiln fixed it for the monitor %s, from main at %s.\n", b.rec.Name, what,
			b.rec.Name, short(b.rec.Approved))
	}

	return fmt.Sprintf("feat(%s): %s\n\nkiln built %s, approved at %s, in session %s.\n", b.rec.Name, what,
		b.rec.Name.file(), short(b.rec.Approved), b.rec.Code.Session)
}

// landingTitle is the first line of the commit that lands the build. A fix's is its agent's title, when it gave one.
func (b *build) landingTitle() string {
	what := "land the approved spec"
	if b.rec.Monitor {
		what = "land the monitor's fix"
	}

	subject, _, _ := strings.Cut(b.message(what), "\n")
	return cmpOr(b.rec.Title, subject)
}

// landing is the message of the commit that lands the build, under its title. It holds the build's time, cost,
// turns and failed calls, so git log shows what each landed build cost. A fix's holds each reply of the fix's agent
// first, so git log shows what the agent reported.
func (b *build) landing() string {
	// The body names no step, so any step's message gives it.
	_, body, _ := strings.Cut(b.message(""), "\n")
	message := b.landingTitle() + "\n" + body + "\n"
	if len(b.rec.Replies) > 0 {
		message += strings.Join(b.rec.Replies, "\n\n") + "\n\n"
	}

	if b.fix != nil && len(b.fix.since) > 0 {
		message += "Changed since kiln accept: " + strings.Join(b.fix.since, ", ") + "\n"
	}

	return message + "Build: " + b.r.summary(b.rec.Build) + "\n"
}

// gate runs the gate on head, the commit kiln made at the build's worktree, or "" to read it there. It runs as
// judgeWork does. A fix's gate keeps it to its side.
func (b *build) gate(ctx context.Context, head git.Rev) (verdict, error) {
	g := b.treeGuard()
	g.head = head
	return b.judgeWork(ctx, gating{}, g)
}

// gating is how kiln gates a commit. A proof gates the verify session's commit, with no code of the build's, and no
// gated check.
type gating struct {
	proof bool
}

// judgeWork takes commandsLock, and runs the gate under it, as gated does. A landing's try holds the lock already, and
// calls gated itself.
func (b *build) judgeWork(ctx context.Context, how gating, guards ...guard) (verdict, error) {
	held, err := b.r.lockCommands(ctx, b.rec.Name, b.out)
	if err != nil {
		return verdict{}, err
	}

	defer held.release()
	return b.gated(ctx, held, how, guards...)
}

// treeGuard is the guard on the build's worktree, which lets the build change allowed. It keeps the code session to
// its side. Each file the verify session alone writes stays as the proved commit holds it. The hook of a session in
// that worktree and the gate there both take it from here. A spec's build with one session has no sides.
func (b *build) treeGuard(allowed ...string) guard {
	rec := b.now()
	return guard{spec: b.rec.Name, place: b.tree, allowed: allowed, accepted: b.acceptedSpec(),
		side: b.sideOf(codeSeat), tested: rec.Tested, commanded: rec.Commanded}
}

// verifyGuard is the guard on the verify session's work, in its clone. It keeps the session to its side.
func (b *build) verifyGuard() guard {
	return guard{spec: b.rec.Name, place: b.r.clone(b.rec.Name, verifyRole), accepted: b.acceptedSpec(),
		side: b.sideOf(verifySeat)}
}

// acceptedSpec is kiln's commit that folded the amendments of the accepted spec. It is "" for a fix, and for a spec
// the developer did not accept on its branch.
func (b *build) acceptedSpec() git.Rev {
	if b.rec.Monitor {
		return ""
	}

	return b.now().AcceptedAt
}

// gated runs the gate under held, as commands.gate does, and writes it to the ledger. Its line starts once the lock
// is held, so a build's time counts no wait. Its line says it passed only when it ended with no error. Only a landing
// sets the record's Before. A gate while it is set is the landing's gate, on the work rebased onto main.
func (b *build) gated(ctx context.Context, held commands, how gating, guards ...guard) (verdict, error) {
	e := entry{Kind: gateKind, At: time.Now(), Landing: b.now().Before != "", Proof: how.proof}
	v, err := held.gate(ctx, guards...)
	if err == nil {
		e.RanMain, e.Packages = new(v.ranMain), v.packages
	}

	if err == nil && !how.proof {
		v, err = b.gatedCheck(ctx, held, v)
	}

	// A gate that stopped on an error never passed, whatever the commands it ran found.
	e.End, e.Passed = time.Now(), err == nil && v.passed
	b.set(func(r *record) {
		if err == nil {
			r.Limit = &v.rounds
		}
	}, e)

	return v, err
}

// path is the path of elem in the build's worktree.
func (b *build) path(elem ...string) string {
	return filepath.Join(append([]string{string(b.tree)}, elem...)...)
}

func cmpOr[T comparable](a, b T) T {
	var zero T
	if a != zero {
		return a
	}

	return b
}

const (
	starting = "Build %s, approved at %s. Your worktree is on its branch, %s, made from main. When the build " +
		"is done, end your turn: kiln commits what you leave, and gates it."
	gateFailed = "The gate failed, so it comes back to you. Fix what it found, and end your turn.\n\n%s"
	audited    = "The audit read the directories you changed, and your acceptance tests' code beside their Given, " +
		"When, Then. Fix each finding, or say in your reply why it is wrong. Then end your turn.\n\n%s"
	auditing        = "Audit these directories: %s. The spec is %s. The build changed these files: %s."
	auditingHarness = " The build session changed these files of the test harness, which the tests run through: " +
		"%s. Read each for a check it weakened."
	conflicts = "Main moved, and your work conflicts with it in these files:\n%s\n\nMerge main into your " +
		"branch with git merge main, resolve each conflict, commit, and end your turn."
	unfinished = "Your merge is unfinished: these files still conflict:\n%s\n\nResolve each conflict, commit, " +
		"and end your turn."
	unchanged   = "Your work changes nothing on main, so it can't land. Build the spec, and end your turn."
	limitReset  = "The usage limit has reset. Go on where you stopped."
	interrupted = "kiln stopped while you worked. Go on where you stopped."
	failedRun   = "Your last run ended on an error. Go on where you stopped."
)
