// Package job holds the rules of a job: what one is, whom it waits for, and when its work may land.
//
// A [Job] is one piece of work, with a session of its own. It changes only as something happens to it, and its method
// of that name says what becomes of it then:
//
//	a person      Accept, Told, Drop, WaitFor, TakeEffort
//	other jobs    OtherCameTo, for one that waits for them. Begin and CouldNotStart say what came of its turn
//	the session   SessionStarted, Left, ReviewBegins, RanSkill, HeardBack, BrokeOff, Closed, Died, NothingToLand
//	its turn      TurnEnded, Decide, Heard, NotTold, Remind, StaysOver
//	its landing   Passed, WasOnMain, Settled
//	its spec      MustRead, HasRead, FoundVersions
//	its tab       Opens, Opened, Reopened, LeftWork, WordsArrived
//
// [Facts] is a copy of where a job stands. It tells whom the job waits for in [Facts.Needs], and whether work may land
// in [Facts.MayLand]. Its ID names its [Branch] and its [Worktree].
//
// Work lands without a word where the developer has nothing to see in it, and else once they accept it. An accept
// covers just the [Change] that they saw. It lasts while the session repairs that work, and ends as a person says more
// to the session, as does the landing. The words of kiln itself end neither. The table in fate.go has the rest.
//
// The rules take facts and return decisions. They run nothing, read nothing, and know of no package of kiln's.
package job

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// The words of a [Line] that is no [State].
const (
	Started = "started"
	Refused = "refused" // its work, or what the developer accepted
)

// Gone is how a job ended that left the book with no end of its own, since its session could not start.
const Gone = "gone"

// The words for what a job needs the developer for, beside the states [Asks], [Stuck] and [Ready]. No [Line] has
// either, since only the job's tab tells.
const (
	Permission = "permission" // its session asks what only the developer can answer, such as whether a command may run
	Stopped    = "stopped"    // its session does nothing, or its tab is closed
)

// SaidMore is why accepted work did not land, until the session ends its turn.
const SaidMore = "you told its session more, so what you accepted did not land"

// ErrDropped is why nothing comes of what is asked of a job, or by its session, until kiln has taken it away.
var ErrDropped = errors.New("the job was dropped, and kiln is taking it away")

// State is where a job stands.
type State string

const (
	Queued  State = "queued"  // its session starts once the jobs that it waits for landed
	Working State = "working" // its session is at work
	Asks    State = "asks"    // its session ended its turn with nothing to land, so it told the developer something
	Stuck   State = "stuck"   // kiln cannot go on with it, such as after it refused its work too often
	Ready   State = "ready"   // its work passed, and lands once the developer accepts it
	Landed  State = "landed"  // its work is on main
	Done    State = "done"    // its session found nothing to land, and said why
	Dropped State = "dropped" // the developer dropped it, and kiln takes it away. It never comes to another state
)

// Job is one piece of work. Only the methods here change it, each as something happens to the job. The caller says so
// while nobody else can change the job. So words that a person says just as a turn or a landing ends come before that
// or after it, and count.
type Job struct {
	is    Facts
	lines []Line
}

// Line is what a change of a job adds to the log.
type Line struct {
	At time.Time
	// What is the [State] that the job came to, or one of the words above.
	What string
	Note string
	// Commits are all that the job landed so far, where the line is on a state.
	Commits []string
	// Again is whether the job was over already. So the line tells no news, but at most more words on the same end.
	Again bool

	Outcome
}

// New is a job whose tab is about to open. read holds what main has of each spec and report.
func New(t Task, read map[string]string) *Job {
	now := time.Now()
	j := &Job{is: Facts{Task: t, State: Working, Started: now, Changed: now, Read: read}}
	j.is = j.Facts() // which shares nothing with read
	j.log(Started, t.Item, nil, Outcome{})

	return j
}

// NewQueued is a job that waits until each of the jobs with the IDs in after has landed. With none, its turn has come.
func NewQueued(t Task, after []string) *Job {
	now := time.Now()
	j := &Job{is: Facts{Task: t, State: Queued, Started: now, Changed: now}}
	j.WaitFor(after)

	return j
}

// Accept has the work of a job that is [Ready] land. The accept lasts until the job comes to another state, or a person
// says more.
func (j *Job) Accept() error {
	if !j.is.MayAccept() {
		return fmt.Errorf("%s is %s, so there is nothing to accept", j.is.ID, j.is.State)
	}

	j.applyFate(onAccept, first{work: j.is.Work})
	j.to(Working, "", "")

	return nil
}

// Begin notes that the tab of a [Queued] job is about to open, as [New] does for one that need not wait. terms are the
// job's Terms, and read holds what main has of each spec and report by now. It returns false, and changes nothing,
// where the job's turn has not come, or another kiln was faster.
func (j *Job) Begin(terms string, read map[string]string) bool {
	if !j.is.IsDue() {
		return false
	}

	now := time.Now()
	j.is.State, j.is.Terms, j.is.Read, j.is.Started, j.is.Changed = Working, terms, maps.Clone(read), now, now
	j.log(Started, j.is.Item, nil, Outcome{})

	return true
}

// BrokeOff notes why the session's turn broke off. The session is still there.
func (j *Job) BrokeOff(why string) { j.is.Note = why }

// Closed notes that a person closed the session.
func (j *Job) Closed() {
	if j.is.NeedsSession() {
		j.getStuck("its session was closed")
	}
}

// CouldNotStart notes that no session started for a [Queued] job whose turn had come, or for one that just began. It
// waits for someone then. note says why.
func (j *Job) CouldNotStart(note string) {
	switch j.is.State {
	case Queued:
		j.is.Note, j.is.Changed = note, time.Now()
		j.log(string(Stuck), note, nil, Outcome{})
	case Working:
		if j.is.Block == "" { // else its session came all the same
			j.getStuck(note)
		}
	}
}

// Decide enters a verdict on the job, and returns what the session must do next, or "". The job holds that as its
// Unsaid, until [Job.Heard] or [Job.NotTold]. at is the commit that the verdict is on, and lands whether that was on
// its way to main. prompts is the job's Prompts as its turn ended, and rounds how often kiln sends work back.
func (j *Job) Decide(v Verdict, at string, prompts int, lands bool, rounds int) (tell string) {
	if j.is.State == Dropped && v.Landed == "" {
		return ""
	}

	late := lands && !j.is.LandsNow(at) // the developer said more meanwhile, so this is no longer what they wait for
	if late && v.Landed == "" {
		return ""
	}

	if v.Landed != "" {
		j.addLanding(v.OnMain)
	}

	if late {
		// The job goes on, and is judged as that turn ends.
		j.applyFate(onLateLanding, first{})
		j.is.Note = ""
		j.log(string(Landed), "", j.is.Commits, Outcome{Saw: clone(v.Saw), Reports: j.is.Reports})
		j.is.Reports = nil // the log has them

		return ""
	}

	// A session that heard this before, and committed nothing since, will not do it. The developer has to step in.
	unsaid := clone(&Unsaid{Note: v.Note, Tell: v.Tell, Read: v.Read, Work: at})
	if v.Tell != "" && j.is.Rounds < rounds && j.is.Told != unsaid.key() {
		j.applyFate(onRefusal, first{unsaid: unsaid})
		j.wake()
		j.addReport(v.Said)

		j.is.Note, j.is.Changed = v.Note, time.Now()
		j.log(Refused, v.Note, nil, Outcome{})

		return v.Tell
	}

	// The accept was for this landing, also where the job goes on below.
	j.applyFate(onVerdict[v.state()], first{held: clone(v.Held)})

	if j.is.Prompts == prompts { // else the session was told more, and the job goes on
		note := v.Note
		if v.state() == Asks && v.Said == "" { // else an earlier report would pass for what it asks
			note = "its session ended its turn with nothing to land, and said nothing"
		}

		j.is.Saw = clone(v.Saw)
		j.to(v.state(), note, v.Said)
	}

	return ""
}

// Died notes that the job's tab outlived its session. unborn says so of one that never started, which waits for the
// developer, and broke of one that broke off. That one stays at work, and goes on at kiln's next look.
func (j *Job) Died(unborn, broke string) {
	switch {
	case j.is.Starts && !j.is.Landing():
		j.getStuck(unborn)
	case j.is.State == Working:
		j.is.Note = broke
	}
}

// Drop notes that the developer dropped the job. It returns false, and changes nothing, where they did before. Whoever
// keeps the job deletes it once its tab and its work are gone.
func (j *Job) Drop() bool {
	if j.is.State == Dropped {
		return false
	}

	again := j.is.Over()

	j.applyFate(onDrop, first{})
	j.is.State, j.is.Changed = Dropped, time.Now()
	j.log(string(Dropped), j.is.Note, nil, j.is.Outcome())
	j.lines[len(j.lines)-1].Again = again

	return true
}

// Facts is where the job stands now.
func (j *Job) Facts() Facts { return j.is.clone() }

// FoundVersions notes that the session's branch got versions of specs and reports that kiln did not have it read. work
// is its last commit before that. The session may have built what is new there since.
func (j *Job) FoundVersions(versions map[string]string, work string) {
	j.applyFate(onNewVersion, first{work: work})

	for _, version := range versions {
		j.is.Had = append(j.is.Had, version)
	}
}

// HasRead notes that the session was told to read a version of a spec, in the developer's own words. What those do to
// the job, [Job.Told] says.
func (j *Job) HasRead(name, version string) {
	if j.is.Read == nil {
		j.is.Read = map[string]string{}
	}

	j.is.Read[name] = version
}

// Heard notes what kiln told the session. Where that is why its work was refused, the session has the versions to read
// from then on. A session that comes back with the same work has then had its chance.
func (j *Job) Heard(tell string) {
	u := j.is.Unsaid
	if u == nil || u.Tell != tell {
		return
	}

	j.applyFate(onSaid, first{})

	j.is.Told = u.key()
	j.is.Rounds++

	if len(u.Read) > 0 {
		j.MustRead(u.Read, u.Work)
	}
}

// HeardBack notes that the session heard how an agent or a workflow that it ran in the background ended. Kiln does not
// look at whether the job's work can land until the session has heard from each. Where this one was a review of the
// work, and completed, the job now has that review. Work does not land without each review that it needs.
func (j *Job) HeardBack(task string, completed bool) {
	// One that covers all that the session does stays, since another may have closed.
	if v := j.is.Unheard[task]; v != nil && completed {
		if is := j.is.Reviews[v.Skill]; j.is.OwesReview(v.Skill) {
			j.addReview(v)
		} else if v.At.After(is.At) {
			is.ReviewStart = v.ReviewStart // it saw more
		}
	}

	delete(j.is.Unheard, task)
}

// Left notes that the job's session gives its place to another in the same process. That one starts next.
func (j *Job) Left() { j.is.Session = "" }

// LeftWork has a job that is over wait for the developer after all, since it left work behind that main lacks. note
// says so.
func (j *Job) LeftWork(note string) {
	if j.is.Over() {
		j.getStuck(note)
	}
}

// MarshalJSON writes where the job stands, for whoever keeps it.
func (j *Job) MarshalJSON() ([]byte, error) { return json.Marshal(j.is) }

// MustRead notes that kiln has the session read versions of specs and reports. work is its last commit before that.
func (j *Job) MustRead(versions map[string]string, work string) {
	j.applyFate(onNewVersion, first{work: work})

	for name, version := range versions {
		// The branch may hold the old one for a while.
		j.is.Had = append(j.is.Had, j.is.Read[name])
		j.HasRead(name, version)
	}
}

// NotTold notes that the session could not be told why its work was refused, so kiln has to say it anew. The job then
// waits for the developer, unless its work is landing. note is why.
func (j *Job) NotTold(tell, note string) {
	if j.is.Unsaid == nil || j.is.Unsaid.Tell != tell {
		return // a person told the session more meanwhile, so it is at that
	}

	j.applyFate(onSaid, first{})

	if j.is.NeedsSession() {
		j.getStuck(note)
	}
}

// NothingToLand notes that the session found nothing to land, and why. It returns false, and changes nothing, while
// work of the job is landing.
func (j *Job) NothingToLand(why string) bool {
	if j.is.Landing() {
		return false
	}

	again := j.is.Over()

	j.applyFate(onVerdict[Done], first{})
	j.is.Saw = new(Saw)

	if j.to(Done, "", why); len(j.lines) > 0 {
		j.lines[len(j.lines)-1].Again = again
	}

	return true
}

// Opened notes the job's tab, once it is open.
func (j *Job) Opened(tab string) { j.is.Block, j.is.Changed = tab, time.Now() }

// Opens notes that a tab is about to open for the job, with an effort. The session there may start before [Job.Opened].
func (j *Job) Opens(effort string) {
	j.is.Block, j.is.Starts, j.is.TabEffort, j.is.Changed = "", true, effort, time.Now()
}

// OtherCameTo notes what became of a job that this one may wait for: a [State], or [Started] or [Gone]. Once that one
// landed, this one no longer waits for it. One that ended otherwise lands only if it goes on, or is started anew.
func (j *Job) OtherCameTo(id, what string) {
	at := slices.IndexFunc(j.is.After, func(a Awaited) bool { return a.ID == id })
	if at < 0 {
		return
	}

	switch what {
	case string(Landed):
		j.is.After = slices.Delete(j.is.After, at, at+1)
	case string(Done), string(Dropped), Gone:
		j.is.After[at].Ended = what
	case string(Queued), string(Working), Started:
		j.is.After[at].Ended = ""
	}
}

// Passed notes that work of the job passed the gate. It returns false, and changes nothing, where that work is no
// longer on its way to main.
func (j *Job) Passed(p Pass) bool {
	if !j.is.LandsNow(p.Work) {
		return false
	}

	j.is.Pass = p

	return true
}

// RanSkill notes that the session ran a skill, in the background where it names a task. review is what that covers of
// the job's work, or nil where it was no review. One in the background counts only once the session hears that it
// completed. How it began, [Job.ReviewBegins] said, or else review does.
func (j *Job) RanSkill(task string, review *Review) {
	review = clone(review)
	if review != nil {
		if begun, ok := j.is.Begun[review.Skill]; ok {
			review.ReviewStart = begun
			delete(j.is.Begun, review.Skill)
		}
	}

	if task == "" {
		if review != nil {
			j.addReview(review)
		}

		return
	}

	if j.is.Unheard == nil {
		j.is.Unheard = map[string]*Review{}
	}

	if review != nil || j.is.Unheard[task] == nil {
		j.is.Unheard[task] = review
	}
}

// Remind notes what the session is told as its turn ends, and returns whether that is new. Where it is not, the
// session heard it last time, and need not hear it again.
func (j *Job) Remind(told string) bool {
	if j.is.Told == told {
		return false
	}

	j.is.Told = told

	return true
}

// Reopened notes that kiln went on with a job whose tab was gone, or would have, had [Facts.MayReopen] let it.
func (j *Job) Reopened() {
	if j.is.Reopened++; j.is.Reopened <= maxReopens {
		return
	}

	note := fmt.Sprintf("its tab closed %d times", j.is.Reopened)
	if j.is.Note != "" {
		note += ". It said last:\n\n" + j.is.Note
	}

	j.getStuck(note)
}

// ReportedEarly keeps what the session said as its turn ended before its work could be judged.
func (j *Job) ReportedEarly(said string) {
	if !j.is.Over() && j.is.State != Asks {
		j.addReport(said)
	}
}

// ReviewBegins notes how a review by a skill begins, which the session is about to run.
func (j *Job) ReviewBegins(skill string, s ReviewStart) {
	if j.is.Begun == nil {
		j.is.Begun = map[string]ReviewStart{}
	}

	j.is.Begun[skill] = s
}

// SessionStarted notes that the job's session started, or goes on. It returns false, and changes nothing, for a session
// that is not the job's, such as one that this runs. tab is where it is, or "" where that is not known. Unless the
// session keeps what ran in the background, nobody will hear of that, nor of a review there. The tab may open just
// now, so this leaves Changed alone.
func (j *Job) SessionStarted(session, tab string, keeps bool) bool {
	if !j.is.Starts && !j.is.IsOwn(session) {
		return false
	}

	j.is.Session, j.is.Starts = session, false
	if tab != "" {
		j.is.Block = tab
	}

	if !keeps {
		j.is.Unheard = nil
	}

	return true
}

// Settled notes the commit by which main is about to lose what the job is for. See [OnMain].
func (j *Job) Settled(by string) { j.is.Settled = by }

// StaysOver notes that a turn ended with the words said, and with nothing to land after the job was over. Its tab stays
// open for whoever reads that turn, so Changed is now. The tab of a dropped job closes all the same. A session that
// found nothing to land said why in the middle of its turn, so its last words go to the log beside that.
func (j *Job) StaysOver(said string) {
	if !j.is.Over() || j.is.State == Dropped {
		return
	}

	j.is.Changed = time.Now()
	told := func(report string) bool { return strings.Contains(report, said) }

	if j.is.State == Done && said != "" && !slices.ContainsFunc(j.is.Reports, told) {
		j.addReport(said)
		j.log(string(Done), j.is.Note, j.is.Commits, j.is.Outcome())
		j.lines[len(j.lines)-1].Again = true
	}
}

// TakeEffort gives the job another Effort, which counts from the next time that its tab opens. With "", it keeps the
// one it has.
func (j *Job) TakeEffort(effort string) { j.is.Effort = cmp.Or(effort, j.is.Effort) }

// TakeLines returns what the changes of the job add to the log, the oldest first, and has the job forget it. Whoever
// keeps the job calls it as they save the job, or delete it.
func (j *Job) TakeLines() []Line {
	lines := j.lines
	j.lines = nil

	return lines
}

// TakePrompt gives a [Queued] job another Prompt, since someone asked for it anew.
func (j *Job) TakePrompt(prompt string) { j.is.Prompt = prompt }

// Told notes that the session was told something, by a person or by kiln. work is its last commit before that.
func (j *Job) Told(person bool, work string) {
	j.is.Prompts++
	// Work that they did not have to accept does not land either: they may have stopped its session to say so.
	tookBack := person && j.is.Landing() && j.is.Accepted != nil
	if person {
		j.applyFate(onWords, first{work: work})
	}

	j.wake()

	if tookBack {
		j.is.Note = SaidMore
		j.log(Refused, j.is.Note, nil, Outcome{})
	}
}

// TurnEnded notes that a turn ended with the words said, and with work to land up to a commit. prompts is the job's
// Prompts as kiln began to judge that turn, which found that the work needs no more reviews. It puts a job that waited
// or was over back to work, unless that was dropped.
func (j *Job) TurnEnded(work, said string, prompts int) {
	j.wake()
	j.addReport(said)

	if j.is.Prompts == prompts {
		j.applyFate(onTurn, first{work: work})
	} else {
		j.applyFate(onOvertakenTurn, first{})
	}
}

// UnmarshalJSON reads what [Job.MarshalJSON] wrote. It is there to get back a job that was kept, and for nothing else.
func (j *Job) UnmarshalJSON(text []byte) error {
	var is Facts
	if err := json.Unmarshal(text, &is); err != nil {
		return err
	}

	j.is = is

	return nil
}

// WaitFor has a [Queued] job wait for the jobs with these IDs, and for no others. With none, its turn has come, also
// where it could not start before.
func (j *Job) WaitFor(after []string) {
	j.is.Note, j.is.After, j.is.Changed = "", nil, time.Now()
	for _, id := range after {
		j.is.After = append(j.is.After, Awaited{ID: id})
	}

	note := "its turn has come"
	if len(after) > 0 {
		note = "waits for " + strings.Join(after, " and ") + " to land"
	}

	j.log(string(Queued), note, nil, Outcome{})
}

// WasOnMain notes work that main got before anyone noted that, as where kiln was killed. That adds nothing to the log,
// and the landing of the work up to the commit lands goes on. It returns false, and changes nothing, where that is no
// longer on its way to main.
func (j *Job) WasOnMain(m OnMain, lands string) bool {
	if !j.is.LandsNow(lands) {
		return false
	}

	j.addLanding(m)

	return true
}

// WordsArrived notes that words came to the job's tab. A session that stopped is at work for the book, and starts on
// them in a moment, so Changed is now. The session itself tells of them later, for [Job.Told].
func (j *Job) WordsArrived() {
	if j.is.State == Working {
		j.is.Changed = time.Now()
	}
}

// Branch is the full name of a job's branch, which no tag can stand in for.
func Branch(id string) string { return "refs/heads/kiln/" + id }

// Worktree is the folder of a job's worktree, from the top of the repository. A checkout of kiln's own lies beside them
// under a name that no job has, such as .gate.
func Worktree(id string) string { return worktrees + "/" + id }

// worktrees holds the worktree of each job. It lies in the repository, since Claude Code trusts what the developer
// trusted.
const worktrees = ".kiln/work"

// maxReopens is how often kiln goes on with a session whose tab closed before it waits for the developer.
const maxReopens = 3

// addLanding adds what main got by one landing to what it got of the job before.
func (j *Job) addLanding(m OnMain) {
	was := j.is.OnMain
	m.Commits = append(was.Commits, m.Commits...)

	if m.Root == "" {
		m.Root = was.Root
	}

	if m.Settled == "" {
		m.Settled = was.Settled
	}

	j.is.OnMain = m
}

// addReport adds what the session said to its reports, unless the last one says just that.
func (j *Job) addReport(said string) {
	if said != "" && (len(j.is.Reports) == 0 || j.is.Reports[len(j.is.Reports)-1] != said) {
		j.is.Reports = append(j.is.Reports, said)
	}
}

// addReview notes that the session has the findings of a review. It replaces the last one by the same skill.
func (j *Job) addReview(v *Review) {
	if j.is.Reviews == nil {
		j.is.Reviews = map[string]*Review{}
	}

	j.is.Reviews[v.Skill] = v
}

// getStuck moves the job to [Stuck], where it waits for the developer, since it cannot go on by itself. note says why.
func (j *Job) getStuck(note string) {
	j.applyFate(onCannotGoOn, first{})
	j.to(Stuck, note, "")
}

func (j *Job) log(what, note string, commits []string, o Outcome) {
	j.lines = append(j.lines, Line{At: time.Now(), What: what, Note: note, Commits: commits, Outcome: o})
}

// to moves a job to a state, and logs it. note is kiln's word on why, and said the session's. Each caller has applied
// the job's fate before. A job that was dropped stays so, whatever its session or a landing still says.
func (j *Job) to(s State, note, said string) {
	if j.is.State == Dropped {
		return
	}

	if j.is.Over() || j.is.State == Asks {
		j.is.Reports = nil // they are of work that ended, and the log has them
	}

	j.addReport(said)
	j.is.State, j.is.Note, j.is.Changed = s, note, time.Now()

	o := Outcome{}
	if s != Working {
		o = j.Facts().Outcome()
	}

	j.log(string(s), note, j.is.Commits, o)
}

// wake puts a job back to work, unless it is at work.
func (j *Job) wake() {
	if j.is.State != Working {
		j.applyFate(onWake, first{})
		j.to(Working, "", "")
	}
}
