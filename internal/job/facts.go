package job

import (
	"fmt"
	"maps"
	"slices"
	"strings"
	"time"
)

// Awaited is a job that another waits for.
type Awaited struct {
	ID string `json:"id"`
	// Ended is how it ended with no landing: [Done], [Dropped] or [Gone]. It is "" while it may still land.
	Ended string `json:"ended,omitempty"`
}

// Change is the part of a job's work that the developer wants to see before it lands. It is the zero value for none.
type Change struct {
	// Files are those that the project has the developer see.
	Files []string `json:"files,omitempty"`
	// All is whether the developer wants to see the other files too, since the job's monitor asks for that.
	All bool `json:"all,omitempty"`
	// Gone are the files that the work changed as the developer accepted it, and changes no longer. Only another accept
	// settles that, whatever they say to the session.
	Gone []string `json:"gone,omitempty"`
	// Withdrawn is the job's Source, where main lacks it, and not by work of the job.
	Withdrawn string `json:"withdrawn,omitempty"`
	// Sum stands for the change to all that they want to see. It is "" for none. Two changes with the same sum differ
	// at most in where their lines stand.
	Sum string `json:"sum,omitempty"`
}

// Facts is where a job stands, as a copy that shares nothing with the [Job]. To change it changes no job.
type Facts struct {
	Task
	Pass
	OnMain

	State State `json:"state"`
	// After are the jobs that a [Queued] one still waits for.
	After []Awaited `json:"after,omitempty"`
	// Note is what kiln says of why the job stands there, such as what refused its work, or "". It is Markdown, so it
	// quotes what a program printed. It holds no word of the session, whose own are in Reports.
	Note    string    `json:"note,omitempty"`
	Started time.Time `json:"started"`
	Changed time.Time `json:"changed"`

	// Saw is what kiln saw of the work that last landed or waited, or nil.
	Saw *Saw `json:"saw,omitempty"`
	// Reports are all that the session said of the work as its turns ended, the oldest first, also where kiln then sent
	// the work back. They begin anew once that landed, or nothing was left to land.
	Reports []string `json:"reports,omitempty"`

	// Prompts counts what the session was told, so that kiln can tell that it was told more while its work was judged.
	Prompts int `json:"prompts,omitempty"`

	// Block is the job's tab, and Session the session in it. Session is "" until the first one starts, and from when
	// one gives its place to another until that starts.
	Block   string `json:"block,omitempty"`
	Session string `json:"session,omitempty"`
	// Starts is true from when the job's tab opens until a session starts there. That one is the job's, whatever its
	// ID.
	Starts bool `json:"starts,omitempty"`
	// TabEffort is the effort with which the tab last opened, or "" where nobody set one.
	TabEffort string `json:"tabEffort,omitempty"`

	// Reviews holds, by its skill, the last run of each review whose findings the session has. Rounds counts how often
	// the session heard why its work was refused since a person spoke.
	Reviews map[string]*Review `json:"reviews,omitempty"`
	Rounds  int                `json:"rounds,omitempty"`
	// Begun holds, by its skill, how each review began that the session has started, until [Job.RanSkill] notes that it
	// ran.
	Begun map[string]ReviewStart `json:"begun,omitempty"`
	// Unheard holds the ID of each agent and workflow that the session has in the background, until it hears that this
	// one ended. The value is nil for all but a review that will count. Until it is empty, the work is not judged.
	Unheard map[string]*Review `json:"unheard,omitempty"`
	// Told is what the session last heard from kiln, with the versions to read, and the commit it was about.
	Told string `json:"told,omitempty"`
	// Unsaid is why kiln refused the work, from then until the session heard it, or nil. The next kiln that looks says
	// it where one was killed. Only a job at work has any.
	Unsaid *Unsaid `json:"unsaid,omitempty"`
	// Read holds the version of each spec and report that the session last read. It starts as what main holds then, and
	// gets each that the session is told to read. No other version goes from main.
	Read map[string]string `json:"read"`
	// Had are all other versions of these that the session knows by now: those that Read held before, and those that
	// its branch got from main before kiln had it read them.
	Had []string `json:"had,omitempty"`
	// Lands is the session's last commit in the work that is on its way to main now, or "". What the session does after
	// that does not land with it. The next kiln that looks goes on with it where one was killed.
	Lands string `json:"lands,omitempty"`
	// Held is the change that the developer is to see before it lands, while the job is [Ready]. Accepted is the one
	// which they accepted, while kiln or the session is at work to land it. See [Job.Accept].
	//
	// Nil and the zero value differ. Nil is no such change: nothing waits, or nobody accepted. The zero value is a
	// change with nothing to see in it, as where only main refused the work, and an accept of that is an accept too.
	// Work once landed without the developer's word because the two were one.
	Held     *Change `json:"held,omitempty"`
	Accepted *Change `json:"accepted,omitempty"`
	// Reopened counts how often kiln went on with a session whose tab was gone, since a person spoke.
	Reopened int `json:"reopened,omitempty"`
}

// OnMain is what main got of a job so far. In a [Verdict], and for [Job.WasOnMain], it is what main got by one landing.
// A Root or a Settled of "" there leaves the one from before.
type OnMain struct {
	// Landed is the commit of main by which it last got work of the job, or "" where it got none. Took is the session's
	// last commit in that work, and Root the commit of main from which the session's own commits up to there started.
	Landed string `json:"landed,omitempty"`
	Took   string `json:"took,omitempty"`
	Root   string `json:"root,omitempty"`
	// Commits are those that main got, the oldest first. There may be none, as where the work was only a merge of main.
	Commits []string `json:"commits,omitempty"`
	// Settled is the commit by which kiln or the job's own work took the job's Source from main, or "". Where main
	// lacks the file, someone else withdrew it if this is "", if main does not hold the commit, not even rebased, or if
	// the file came back after it.
	Settled string `json:"settled,omitempty"`
}

// Outcome is what a [Line] tells of work that landed, waits or never landed, beside its note.
type Outcome struct {
	Saw *Saw `json:"saw,omitempty"`
	// Reports are [Facts.Reports].
	Reports []string `json:"reports,omitempty"`
}

// Pass is the work of a job that last passed the gate.
type Pass struct {
	// Work is the session's last commit in that work. Moved is that work on Base, which main held then. Passed is what
	// passed, and only kiln's deletion of the spec sets it apart from Moved.
	Work   string `json:"work,omitempty"`
	Base   string `json:"base,omitempty"`
	Moved  string `json:"moved,omitempty"`
	Passed string `json:"passed,omitempty"`
	// GateSeconds is how long the gate took.
	GateSeconds float64 `json:"gateSeconds,omitempty"`
}

// RanReview is a review that ran on work.
type RanReview struct {
	Review string `json:"review"` // [ReviewStart.Review]
	// Later is how many commits of the work came after the review began, so that it did not see them. It is -1 where
	// git cannot tell.
	Later int `json:"later"`
}

// Review is what a review of a job's work covers, whether it ended or still runs. That is also all that the session
// does later, such as to fix what the review found, until it is asked for more.
type Review struct {
	// Skill is the skill that reviews. A project may ask for several, and each has to cover the work.
	Skill string `json:"skill"`
	// Until is the session's last commit before it was asked for more, by a person or by a spec that changed. The
	// review covers nothing after that. It is "" while nobody asked.
	Until string `json:"until,omitempty"`

	ReviewStart
}

// ReviewStart is how a review began.
type ReviewStart struct {
	// Review is its command as the project asks for it, or only the skill where the session gave it other arguments.
	Review string `json:"review,omitempty"`
	// Head is the session's last commit then. The review saw nothing after that.
	Head string    `json:"head,omitempty"`
	At   time.Time `json:"at,omitzero"`
}

// Saw is what kiln and git know of work that landed, or that waits to. No word of a session is in it. For a job that
// had nothing to land, it is the zero value.
type Saw struct {
	// Base is the commit of main on which the work passed the gate, and GateSeconds how long that took.
	Base        string  `json:"base,omitempty"`
	GateSeconds float64 `json:"gateSeconds,omitempty"`
	// Merged is whether the developer merged the work themselves after that.
	Merged bool `json:"merged,omitempty"`
	// Reviews are those that ran on the work, in the order in which they began.
	Reviews []RanReview `json:"reviews,omitempty"`
	// Range names the commits for git, or is "" where git could not tell what follows. What kiln itself adds, as it
	// deletes a spec, is no part of them.
	Range   string `json:"range,omitempty"`
	Commits int    `json:"commits,omitempty"`
	Files   int    `json:"files,omitempty"`
	Added   int    `json:"added,omitempty"` // lines
	Deleted int    `json:"deleted,omitempty"`
	// Folders are those of the files. The one with the most changed lines comes first, and specs and reports last.
	Folders []string `json:"folders,omitempty"`
}

// Task is what a job is for, and how its session begins. Only its Effort may change once that began.
type Task struct {
	// ID names the job.
	ID string `json:"id"`
	// From is the spec or the monitor that the job is for, and Item what the monitor's check found. Item is "" for a
	// spec, and for a monitor with no check.
	From string `json:"from"`
	Item string `json:"item,omitempty"`
	Spec bool   `json:"spec,omitempty"`
	// Source is the spec, or the report of a bug, that the job is for. It is "" for other work of a monitor. Whoever
	// makes the job says so.
	Source string `json:"source,omitempty"`
	Agent  string `json:"agent,omitempty"`
	// Effort is how hard the session thinks, where someone asked for that, or "" for what the agent's file sets. See
	// [Job.TakeEffort].
	Effort string `json:"effort,omitempty"`
	// Requested is whether someone asked for just this job, such as for the build of a spec. A monitor started any
	// other by its own look.
	Requested bool `json:"requested,omitempty"`
	// Prompt begins the session's first message: what the monitor asks for, or that the session is to build the spec.
	// Terms is what kiln adds to that, such as how the work lands and which reviews it needs.
	Prompt string `json:"prompt,omitempty"`
	Terms  string `json:"terms,omitempty"`
}

// Unsaid is what a session has yet to hear of its work.
type Unsaid struct {
	Note string `json:"note"` // the reason, for the developer
	Tell string `json:"tell"` // what the session has to do about it
	// Read holds the versions of specs and reports that Tell has it read, and Work is the commit that Tell is about.
	Read map[string]string `json:"read,omitempty"`
	Work string            `json:"work"`
}

// Verdict is what kiln finds as a session ends its turn, or at the end of a landing. The state that the job comes to
// follows from it: [Landed] with a commit on main, else [Ready] with a held change, else [Stuck] with a note, and else
// [Asks], since the session only said something.
type Verdict struct {
	OnMain // by this landing

	// Held is what the developer has to see before the work lands. One with nothing to see in it is no nil.
	Held *Change
	Saw  *Saw   // where the work landed or waits
	Note string // kiln's word on why
	Said string // what the session said as its turn ended, or "" where [Job.TurnEnded] has it
	// Tell is what the session has to do before its work can land. "" lets its turn end.
	Tell string
	// Read holds the specs and reports that Tell has the session read, as in the job's Read.
	Read map[string]string
}

// AcceptCovers is what the developer's accept covers from now on, or nil where there is none: the same work with c in
// it, as it is once kiln put it on a newer main. If main moves again before the work lands, it is compared with c. The
// caller has asked [Facts.MayLand] about c. This is for kiln's own copy while it lands the work, and the job keeps the
// accept as the developer gave it.
func (f Facts) AcceptCovers(c Change) *Change {
	if f.Accepted == nil {
		return nil
	}

	return clone(&c)
}

// Accepts is whether the developer accepted the job's work, and with just c in it. c may be nothing.
func (f Facts) Accepts(c Change) bool { return f.Accepted != nil && c.same(*f.Accepted) }

// Earlier are the session's reports but the last, which [Facts.Report] shows. While the job is at work, that shows
// none, and these are all.
func (f Facts) Earlier() []string {
	if f.State == Working || len(f.Reports) == 0 {
		return f.Reports
	}

	return f.Reports[:len(f.Reports)-1]
}

// EffortWaits is whether the job's session goes on at another effort than the one that someone asked for, until its tab
// opens again. It is false for a [Queued] job, which has no session yet and starts at its Effort.
func (f Facts) EffortWaits() bool {
	return f.State != Queued && f.Effort != "" && f.Effort != f.TabEffort
}

// GoesOn is whether the job goes on by itself. It does not where it is over or needs someone, and neither where it
// waits for a job that does not go on. all holds each job by its ID, and needs is whether one needs someone.
func (f Facts) GoesOn(all map[string]Facts, needs func(id string) bool) bool {
	if f.Over() || f.IsHeldUp() || needs(f.ID) {
		return false
	}

	return !slices.ContainsFunc(f.After, func(a Awaited) bool { return !all[a.ID].GoesOn(all, needs) })
}

// IsDue is whether the job waited for others, and its session can start now.
func (f Facts) IsDue() bool { return f.State == Queued && len(f.After) == 0 && f.Note == "" }

// IsHeldUp is whether the job is [Queued], and does not start by itself: one that it waits for ended with no landing,
// or its session could not start.
func (f Facts) IsHeldUp() bool {
	return f.State == Queued &&
		(f.Note != "" || slices.ContainsFunc(f.After, func(a Awaited) bool { return a.Ended != "" }))
}

// IsOwn is whether a session is the job's own, as any is while the job knows none. One that the job's session runs,
// such as to try its work, tells kiln of itself too.
func (f Facts) IsOwn(session string) bool { return f.Session == "" || f.Session == session }

// Kind is "spec" for the build of a spec, "bug" for the fix of a reported bug, and "" for other work of a monitor.
func (f Facts) Kind() string {
	switch {
	case f.Spec:
		return "spec"
	case f.Source != "":
		return "bug"
	}

	return ""
}

// Landing is whether work of the job is on its way to main.
func (f Facts) Landing() bool { return f.Lands != "" }

// LandsNow is whether the work up to a commit is on its way to main.
func (f Facts) LandsNow(work string) bool { return f.Landing() && f.Lands == work }

// MayAccept is whether the job has work that waits for the developer to accept it.
func (f Facts) MayAccept() bool { return f.State == Ready }

// MayLand is whether work with c in it may land. It may with just what the developer accepted, which is nothing where
// they accepted none. workAccepted is whether they accepted this very work, before kiln put it on a newer main. The
// change may then look different, but may hold no other file that they want to see. Once main lost the job's Source,
// the developer has to accept the work anew, knowing that.
func (f Facts) MayLand(c Change, workAccepted bool) bool {
	var was Change
	if f.Accepted != nil {
		was = *f.Accepted
	}

	if c.Withdrawn != "" && c.Withdrawn != was.Withdrawn {
		return false
	}

	unseen := func(file string) bool { return !slices.Contains(was.Files, file) }

	return c.same(was) || workAccepted && !slices.ContainsFunc(c.Files, unseen)
}

// MayReopen is whether kiln may go on with the job once more after its tab closed. Else the job waits for the
// developer. The caller tells [Job.Reopened] either way.
func (f Facts) MayReopen() bool { return f.Reopened < maxReopens }

// Needs is what the job needs the developer for: [Asks], [Stuck], [Ready], [Permission] or [Stopped]. It is "" for a
// job that waits for nobody, as while the next step is kiln's. tab is what the job's tab says of that: [Asks] where the
// session asks a question, [Permission], [Stopped], or "".
func (f Facts) Needs(tab string) string {
	switch {
	case f.IsHeldUp():
		return string(Stuck)
	case f.State == Queued:
		return ""
	case (f.Landing() || f.Unsaid != nil) && tab == Stopped:
		return "" // kiln goes on with it, whatever becomes of the session
	case f.Landing() || f.State == Working:
		return tab
	case f.Over():
		return ""
	}

	return string(f.State)
}

// NeedsSession is whether the job goes on only by what its session does. It does not while its work is landing, or
// while kiln has yet to tell the session why that was refused.
func (f Facts) NeedsSession() bool { return f.State == Working && !f.Landing() && f.Unsaid == nil }

// Outcome is what a line on the job tells beside its note.
func (f Facts) Outcome() Outcome {
	o := Outcome{Reports: f.Reports}
	if f.State == Ready || f.State == Landed || f.State == Done {
		o.Saw = f.Saw
	}

	return o
}

// Over is whether nothing more happens to the job.
func (f Facts) Over() bool { return f.State == Done || f.State == Landed || f.State == Dropped }

// OwesReview is whether what the session commits next needs a review by a skill before it can land, where the project
// asks for that of such work.
func (f Facts) OwesReview(skill string) bool { return !f.Reviews[skill].open() }

// Report is why the job stands where it does, for a line of the board: kiln's word, and the last report. While the job
// is at work, it is kiln's word alone, since the last report tells of a turn that is past. [Facts.Earlier] holds the
// reports left out.
func (f Facts) Report() string {
	if f.State == Working || len(f.Reports) == 0 {
		return f.Note
	}

	return strings.TrimSpace(f.Note + "\n\n" + f.Reports[len(f.Reports)-1])
}

// same is whether two changes are the same to the developer. It leaves out Withdrawn, which says nothing of the change:
// main can lose the spec while the work stays as it is. [Facts.MayLand] looks at that first, before work lands by this.
func (c Change) same(other Change) bool {
	return c.Sum == other.Sum && slices.Equal(c.Gone, other.Gone)
}

// clone copies all that the facts point to.
func (f Facts) clone() Facts {
	f.Commits, f.Had, f.Read = slices.Clone(f.Commits), slices.Clone(f.Had), maps.Clone(f.Read)
	f.Held, f.Accepted, f.Unsaid = clone(f.Held), clone(f.Accepted), clone(f.Unsaid)

	f.Saw, f.Reports, f.Begun = clone(f.Saw), slices.Clone(f.Reports), maps.Clone(f.Begun)
	f.After = slices.Clone(f.After)

	f.Reviews, f.Unheard = maps.Clone(f.Reviews), maps.Clone(f.Unheard)
	for _, reviews := range []map[string]*Review{f.Reviews, f.Unheard} {
		for key, review := range reviews {
			reviews[key] = clone(review)
		}
	}

	return f
}

// close has a review cover the work up to a commit and nothing after, unless it closed before.
func (v *Review) close(work string) {
	if v.open() {
		v.Until = work
	}
}

// open is whether there is a review, and it covers all that the session does.
func (v *Review) open() bool { return v != nil && v.Until == "" }

// key identifies this refusal by its reason, the versions to read and the commit. Kiln keeps it in [Facts.Told], to
// notice when it would tell the session the same again.
func (u *Unsaid) key() string { return fmt.Sprintf("%s %v at %s", u.Note, u.Read, u.Work) }

// state is where the job goes by the verdict.
func (v Verdict) state() State {
	switch {
	case v.Landed != "":
		return Landed
	case v.Held != nil:
		return Ready
	case v.Note != "":
		return Stuck
	}

	return Asks
}

// clone copies what p points to, with the lists in it.
func clone[T Change | Review | Saw | Unsaid](p *T) *T {
	if p == nil {
		return nil
	}

	is := *p
	switch c := any(&is).(type) {
	case *Change:
		c.Files, c.Gone = slices.Clone(c.Files), slices.Clone(c.Gone)
	case *Saw:
		c.Reviews, c.Folders = slices.Clone(c.Reviews), slices.Clone(c.Folders)
	case *Unsaid:
		c.Read = maps.Clone(c.Read)
	}

	return &is
}
