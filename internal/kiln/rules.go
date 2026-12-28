package kiln

import (
	"cmp"
	"fmt"
	"maps"
	"time"
)

// This file holds what becomes of a job's accept, its landing and its review as something happens to the job. The code
// that sees it happen says so by a method below, and changes none of them itself. It does so in [Repo.update], where
// the book is locked. So words that a person says just as a turn or a landing ends come before that or after it, and
// count.
//
// Kiln's own words change nothing of a job at work. While its work is landing, neither does a session that is closed or
// does not start, since a landing takes none. A job whose first tab cannot open is gone from the book.

// saidMore is why accepted work did not land, until the session ends its turn.
const saidMore = "you told its session more, so what you accepted did not land"

// What becomes of accept, landing, held, review and tries, in this order, where:
var (
	// the developer accepts work that waits for them
	onAccept = fate{begins, begins, stays, stays, ends}
	// a person says something to the session. What it does from then on is what they asked for
	onWords = fate{ends, ends, stays, closes, ends}
	// a job that does not work goes back to work, since anyone speaks to its session
	onWake = fate{ends, stays, stays, stays, stays}

	// a turn ends with work to land. What the developer accepted lasts, as the session may have repaired just
	// that. Its work needs no other review, so what follows is repairs again, whatever was asked for before
	onTurn = fate{stays, begins, stays, resumes, stays}
	// a turn ends with work to land, and the session was told more since. That turn ends too, and is the one to judge
	onOvertakenTurn = fate{stays, ends, stays, stays, stays}

	// the work is refused, and the session is told what to do
	onRefusal = fate{stays, ends, stays, stays, stays}
	// the session gets a spec or a report that changed. What it does from then on may be what is new there
	onNewVersion = fate{stays, stays, stays, closes, stays}
	// the work comes to main just as a person says more, which has ended the accept and the landing
	onLateLanding = fate{stays, stays, ends, ends, stays}
	// nothing is left to land, so what the session does next is new work
	onNothingLeft = fate{ends, ends, ends, ends, stays}
	// the job comes to any other state by a verdict of kiln, or as its session says that there is nothing to land
	onVerdict = map[State]fate{
		Landed: onNothingLeft,
		Asks:   onNothingLeft,
		Done:   onNothingLeft,
		Ready:  {ends, ends, begins, stays, stays},
		Stuck:  {ends, ends, stays, stays, stays},
	}

	// the job cannot go on without the developer, as where its session did not start, was closed or could not be told
	onLoss = fate{ends, stays, stays, stays, stays}
)

// fate says what becomes of each part of a job as something happens to it. Each is written without the names of the
// parts, since Go then builds none that leaves one out.
type fate struct {
	accept  part // Accepted. It begins with the change in Held.
	landing part // Lands
	held    part // Held, the change that the job waits with
	review  part // Reviewed, and each review that still runs, as [reviewScope] has it. Once it ends, neither counts.
	//                Asked begins as it closes, and ends as it resumes.
	tries part // Rounds, Told and Reopened. Once they end, kiln counts from 0 again.
}

// part says what becomes of a part of a job.
type part int

const (
	stays part = iota
	ends
	begins
	closes  // only for a review: it covers what the session did so far, and nothing after that
	resumes // only for a review: one that closed covers again all that the session does
)

// accepted is whether the developer accepted the job's work, and that still counts.
func (j *Job) accepted() bool { return j.Accepted != nil }

// acceptedExactly is whether the developer accepted the job's work, and with just g in it. g may be nothing.
func (j *Job) acceptedExactly(g guarded) bool { return j.accepted() && g.same(*j.Accepted) }

// applyFate changes each part of the job as its fate says. work is the commit with which a landing begins, or the last
// that a review covers as it closes. held is the change with which the job begins to wait.
func (j *Job) applyFate(f fate, work string, held *guarded) {
	applyPart(f.accept, &j.Accepted, j.Held)
	applyPart(f.landing, &j.Lands, work)
	applyPart(f.held, &j.Held, held)

	switch f.review {
	case ends:
		j.Reviewed = nil
		// Kiln cannot tell whether one that still runs is of the work that ended here, so the session runs another.
		for task := range j.Unheard {
			j.Unheard[task] = nil
		}
	case resumes:
		j.Asked = ""
		if j.Reviewed != nil {
			j.Reviewed.Until = ""
		}
	case closes:
		j.Asked = work
		j.Reviewed.close(work)

		for _, v := range j.Unheard {
			v.close(work)
		}
	}

	if f.tries != stays {
		j.Rounds, j.Told, j.Reopened = 0, "", 0
	}
}

// carryAcceptTo has the developer's accept count for g from now on: the same work, as it is once kiln put it on a newer
// main. If main moves again before the work lands, it is compared with g. The caller has asked [Job.mayLand] about g.
// This is for kiln's own copy of a job while it lands the work, and not for the one in the book.
func (j *Job) carryAcceptTo(g guarded) {
	if j.accepted() {
		j.Accepted = &g
	}
}

// foundVersions notes that the session's branch got versions of specs and reports that kiln did not have it read. work
// is its last commit before that. The session may have built what is new there since.
func (j *Job) foundVersions(versions map[string]string, work string) {
	j.applyFate(onNewVersion, work, nil)
	j.Found = with(j.Found, versions)
}

// hasToRead notes that kiln has the session read versions of specs and reports. work is its last commit before that.
func (j *Job) hasToRead(versions map[string]string, work string) {
	j.applyFate(onNewVersion, work, nil)
	j.Read = with(j.Read, versions)
}

// landing is whether work of the job is on its way to main.
func (j *Job) landing() bool { return j.Lands != "" }

// lands is whether the work up to a commit is on its way to main.
func (j *Job) lands(work string) bool { return j.landing() && j.Lands == work }

// mayLand is whether work with g in it may land. It may with just what the developer accepted, which is nothing where
// they accepted none. workAccepted is whether they accepted this very work, before kiln put it on a newer main. The
// change may then look different, but may hold no other file that they want to see. Once main lost the job's spec or
// report, the developer has to accept the work anew, knowing that.
func (j *Job) mayLand(g guarded, workAccepted bool) bool {
	var was guarded
	if j.accepted() {
		was = *j.Accepted
	}

	if g.Withdrawn != "" && g.Withdrawn != was.Withdrawn {
		return false
	}

	return g.same(was) || workAccepted && len(without(g.Files, was.Files)) == 0
}

// needsSession is whether the job goes on only by what its session does.
func (j *Job) needsSession() bool { return j.State == Working && !j.landing() }

// noteTold notes what the session is told as its turn ends, and returns whether that is new. Where it is not, the
// session heard it last time, and need not hear it again.
func (j *Job) noteTold(told string) bool {
	if j.Told == told {
		return false
	}

	j.Told = told

	return true
}

// ranSkill notes that the session ran a skill, in the background where it names a task. review is what that covers of
// the job's work, or nil where it was no review. One in the background counts only once the session hears that it
// completed.
func (j *Job) ranSkill(task string, review *reviewScope) {
	if task == "" {
		j.Reviewed = cmp.Or(review, j.Reviewed)
		return
	}

	if j.Unheard == nil {
		j.Unheard = map[string]*reviewScope{}
	}

	j.Unheard[task] = cmp.Or(review, j.Unheard[task])
}

// recordBackgroundTaskEnded notes that the session heard how an agent or a workflow that it ran in the background
// ended. Kiln does not look at whether the job's work can land until the session has heard from each. Where this one
// was a review of the work, and completed, the job now has that review. Work that needs a review does not land without
// it.
func (j *Job) recordBackgroundTaskEnded(task string, completed bool) {
	// One that covers all that the session does stays, since another may have closed.
	if v := j.Unheard[task]; v != nil && completed && !j.Reviewed.open() {
		j.Reviewed = v
	}

	delete(j.Unheard, task)
}

// recordLanding notes that main got the session's work up to a commit, as v says.
func (j *Job) recordLanding(v verdict, work string) {
	j.Landed, j.Took, j.Commits = v.landed, work, append(j.Commits, v.commits...)
	j.Root, j.Settled = cmp.Or(v.root, j.Root), cmp.Or(v.settled, j.Settled)
}

// startsAnew notes that a session started in the job's tab. Unless it keeps what ran in the background, nobody will
// hear of that, nor of a review there.
func (j *Job) startsAnew(session string, keeps bool) {
	j.Session, j.Starts = session, false
	if !keeps {
		j.Unheard = nil
	}
}

// accept has the work of a job that is [Ready] land. The accept lasts until the job comes to another state, or a person
// says more.
func (b *book) accept(j *Job) error {
	if j.State != Ready {
		return fmt.Errorf("%s is %s, so there is nothing to accept", j.ID, j.State)
	}

	j.applyFate(onAccept, j.Work, nil)
	b.to(j, Working, "", j.Said)

	return nil
}

// closed notes that a person closed the session.
func (b *book) closed(j *Job) {
	if j.needsSession() {
		b.lose(j, "its session was closed")
	}
}

// decided enters a verdict on a job, and returns what the session must do next, or "". at is the commit that the
// verdict is on, and lands whether that was on its way to main. prompts is the job's Prompts as its turn ended, and
// rounds how often kiln sends work back.
func (b *book) decided(j *Job, v verdict, at string, prompts int, lands bool, rounds int) (tell string) {
	late := lands && !j.lands(at) // the developer said more meanwhile, so this is no longer what they wait for
	if late && v.landed == "" {
		return ""
	}

	if v.landed != "" {
		j.recordLanding(v, at)
	}

	if late {
		// The job goes on, and is judged as that turn ends.
		j.applyFate(onLateLanding, "", nil)
		j.Note = ""
		e := j.event(string(Landed), v.said)
		e.Commits = j.Commits
		b.log(e)

		return ""
	}

	// A session that heard this before, and committed nothing since, will not do it. The developer has to step in.
	told := fmt.Sprintf("%s %v at %s", v.note, v.read, at)
	if v.tell != "" && j.Rounds < rounds && j.Told != told {
		j.applyFate(onRefusal, "", nil)

		if len(v.read) > 0 {
			j.hasToRead(v.read, at)
		}

		b.wake(j)

		j.Told = told
		j.Rounds++
		j.Note, j.Said, j.Changed = v.note, "", time.Now()
		b.log(j.event(Refused, v.note))

		return v.tell
	}

	// The accept was for this landing, also where the job goes on below.
	j.applyFate(onVerdict[v.state], "", v.held)

	if j.Prompts == prompts { // else the session was told more, and the job goes on
		b.to(j, v.state, v.note, v.said)
	}

	return ""
}

// died notes that the job's tab outlived its session. unborn says so of one that never started, which waits for the
// developer, and broke of one that broke off. That one stays at work, and goes on at kiln's next look.
func (b *book) died(j *Job, unborn, broke string) {
	switch {
	case j.Starts && !j.landing():
		b.lose(j, unborn)
	case j.State == Working:
		j.Note = broke
	}
}

// done notes that the session found nothing to land, and why. It fails with errToLand while work of the job is landing.
func (b *book) done(j *Job, why string) error {
	if j.landing() {
		return errToLand
	}

	j.applyFate(onVerdict[Done], "", nil)
	b.leave(j)
	b.to(j, Done, "", why)

	return nil
}

// lose has a job wait for the developer, since it cannot go on by itself.
func (b *book) lose(j *Job, note string) {
	j.applyFate(onLoss, "", nil)
	b.to(j, Stuck, note, "")
}

// noteSessionNotTold notes that the session could not be told what to do, so kiln has to say it anew. The job then
// waits for the developer, unless its work is landing. read is the job's Read from before, and note why.
func (b *book) noteSessionNotTold(j *Job, read map[string]string, note string) {
	j.Read, j.Told = read, ""
	if j.needsSession() {
		b.lose(j, note)
	}
}

// passed notes that a job's work passed the gate, as j holds it. It fails with errEnded where that work is no longer on
// its way to main.
func (b *book) passed(j *Job, work string) error {
	is := b.Jobs[j.ID]
	if is == nil || !is.lands(work) {
		return errEnded
	}

	is.Base, is.Work, is.Moved, is.Passed = j.Base, j.Work, j.Moved, j.Passed

	return nil
}

// reopened notes that kiln went on with a job whose tab was gone, or would have, had it not done so too often.
func (b *book) reopened(j *Job) {
	if j.Reopened++; j.Reopened <= reopens {
		return
	}

	note := fmt.Sprintf("its tab closed %d times", j.Reopened)
	if j.Note != "" {
		note += ". It said last:\n\n" + j.Note
	}

	b.lose(j, note)
}

// spoke notes that the session was told something, by a person or by kiln. work is its last commit before that.
func (b *book) spoke(j *Job, person bool, work string) {
	j.Prompts++
	// Work that they did not have to accept does not land either: they may have stopped its session to say so.
	tookBack := person && j.landing() && j.accepted()
	if person {
		j.applyFate(onWords, work, nil)
	}

	b.wake(j)

	if tookBack {
		j.Note = saidMore
		b.log(j.event(Refused, j.Note))
	}
}

// started enters a job whose tab is about to open.
func (b *book) started(j *Job) {
	j.State = Working
	b.Jobs[j.ID] = j
	b.log(j.event(Started, j.Item))
}

// to moves a job to a state, and logs it. note is kiln's word on why, and said the session's. Only the methods of this
// file call it, each once the job's fate was applied.
func (b *book) to(j *Job, s State, note, said string) {
	j.State, j.Note, j.Said, j.Changed = s, note, said, time.Now()
	e := j.event(string(s), j.Report())
	e.Commits = j.Commits
	b.log(e)
}

// turned notes that a turn ended with the words said, and with work to land up to a commit. prompts is the job's
// Prompts as kiln began to judge that turn, which found that the work needs no other review.
func (b *book) turned(j *Job, work, said string, prompts int) {
	j.Said = said
	if j.Prompts == prompts {
		j.applyFate(onTurn, work, nil)
	} else {
		j.applyFate(onOvertakenTurn, "", nil)
	}
}

// wake puts a job back to work, unless it is at work.
func (b *book) wake(j *Job) {
	if j.State != Working {
		j.applyFate(onWake, "", nil)
		b.to(j, Working, "", "")
	}
}

// close has a review cover the work up to a commit and nothing after, unless it closed before.
func (v *reviewScope) close(work string) {
	if v.open() {
		v.Until = work
	}
}

// open is whether there is a review, and it covers all that the session does.
func (v *reviewScope) open() bool { return v != nil && v.Until == "" }

// applyPart changes one part of a job as its fate says. first is what the part begins with.
func applyPart[T any](p part, is *T, first T) {
	switch p {
	case ends:
		*is = *new(T)
	case begins:
		*is = first
	}
}

// with adds versions of files to those that a job has.
func with(has, versions map[string]string) map[string]string {
	if has == nil {
		has = map[string]string{}
	}

	maps.Copy(has, versions)

	return has
}
