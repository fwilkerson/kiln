package kiln

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"
)

// The words of an [Event] that is no job's state.
const (
	Started = "started"
	Healthy = "healthy" // a check that found nothing
	Found   = "found"   // a check that found work
	Broken  = "broken"  // a check that could not run, or found work that no session could start on
	Passed  = "passed"  // a gate
	Refused = "refused" // a gate, or another step before landing
	Dropped = "dropped"
)

// The words for what a job needs the developer for, beside the states [Asks], [Stuck] and [Ready]. The log holds
// neither, since only the job's tab tells.
const (
	Permission = "permission" // its session asks what only the developer can answer, such as whether a command may run
	Stopped    = "stopped"    // its session does nothing, or its tab is closed
)

// Event is one thing that happened, and a line of log.jsonl.
type Event struct {
	At time.Time `json:"at"`
	// What is a [State] that a job came to, or one of the words above.
	What string `json:"what"`
	// Job is the job's ID, or "" for a monitor's check. From is the spec or the monitor.
	Job  string `json:"job,omitempty"`
	From string `json:"from,omitempty"`
	// Kind is [Job.Kind].
	Kind string `json:"kind,omitempty"`
	Note string `json:"note,omitempty"`
	// Commits are all that the job landed so far, the oldest first.
	Commits []string `json:"commits,omitempty"`
	// Seconds is how long a gate took.
	Seconds float64 `json:"seconds,omitempty"`
}

// Job is one piece of work, with a branch, a worktree and a session of its own. Only rules.go changes where it stands:
// State, Reviewed, Asked, Rounds, Told, Lands, Held and Accepted.
type Job struct {
	// ID names the job. Its branch is kiln/<ID>.
	ID string `json:"id"`
	// From is the spec or the monitor that the job is for, and Item what the monitor's check found. Item is "" for a
	// spec, and for a monitor with no check.
	From string `json:"from"`
	Item string `json:"item,omitempty"`
	Spec bool   `json:"spec,omitempty"`

	State State `json:"state"`
	// Note is what kiln says of why the job stands there, such as what refused its work, and Said what its session says
	// of it. Either may be "", and [Job.Report] is both. They are Markdown, so Note quotes what a program printed.
	Note    string    `json:"note,omitempty"`
	Said    string    `json:"said,omitempty"`
	Started time.Time `json:"started"`
	Changed time.Time `json:"changed"`

	// Prompts counts what the session was told, so that kiln can tell that it was told more while its work was judged.
	Prompts int `json:"prompts,omitempty"`

	// Block is the job's tab in Rex, and Session its session in Claude Code.
	Block   string `json:"block,omitempty"`
	Session string `json:"session,omitempty"`
	Agent   string `json:"agent,omitempty"`
	// Starts is true from when the job's tab opens until its session starts there.
	Starts bool `json:"starts,omitempty"`
	// Prompt is the session's first message.
	Prompt string `json:"prompt,omitempty"`

	// Reviewed is the last review whose findings the session has, or nil. Rounds counts how often kiln sent the work
	// back since a person spoke.
	Reviewed *reviewScope `json:"reviewed,omitempty"`
	Rounds   int          `json:"rounds,omitempty"`
	// Asked is the session's last commit before it was last asked for something new, by a person or by a spec or a
	// report that changed. It is "" once a turn ended with nothing new to review. A review that finds the work as it
	// was then says nothing of what was asked for.
	Asked string `json:"asked,omitempty"`
	// Unheard holds the ID of each agent and workflow that the session has in the background, until it hears that this
	// one ended. The value is nil for all but a review that will count. Until it is empty, the work is not judged.
	Unheard map[string]*reviewScope `json:"unheard,omitempty"`
	// Told is what kiln last sent back, with the versions to read, and the commit it was about.
	Told string `json:"told,omitempty"`
	// Read holds the version of each spec and report that the session last read, as [Repo.versions] gives them. It
	// starts as what main holds then, and gets each that the session is told to read. No other version goes from main.
	Read map[string]string `json:"read"`
	// Settled marks the commit by which kiln or the job's own work took the job's [Job.Source] from main, as
	// [Repo.removal] has it, or is "". Where another commit took the file, or none did, someone else withdrew it.
	Settled string `json:"settled,omitempty"`
	// Found holds the version of each spec and report that the session's branch got from main before kiln had it read
	// that one.
	Found map[string]string `json:"found,omitempty"`
	// Work is the session's last commit in the work that last passed the gate. Moved is that work on Base, which main
	// held then. Passed is what passed, and only kiln's deletion of the spec sets it apart from Moved.
	Work   string `json:"work,omitempty"`
	Base   string `json:"base,omitempty"`
	Moved  string `json:"moved,omitempty"`
	Passed string `json:"passed,omitempty"`
	// Lands is the session's last commit in the work that is on its way to main now, or "". What the session does after
	// that does not land with it. The next kiln that looks goes on with it where one was killed.
	Lands string `json:"lands,omitempty"`
	// Held is the change that the developer is to see before it lands, while the job is [Ready]. Accepted is the one
	// which they accepted, while kiln or the session is at work to land it. See [Repo.Accept].
	//
	// Nil and the zero value differ. Nil is no such change: nothing waits, or nobody accepted. The zero value is a
	// change with nothing to see in it, as where only main refused the work, and an accept of that is an accept too.
	// Work once landed without the developer's word because the two were one.
	Held     *guarded `json:"held,omitempty"`
	Accepted *guarded `json:"accepted,omitempty"`
	// Landed is the commit of main by which it last got work of the job, or "" where it got none. Took is the session's
	// last commit in that work, and Root the commit of main from which the session's own commits up to there started.
	// Commits are all that main got by the job, the oldest first. There may be none, as where the work was only a merge
	// of main.
	Landed  string   `json:"landed,omitempty"`
	Took    string   `json:"took,omitempty"`
	Root    string   `json:"root,omitempty"`
	Commits []string `json:"commits,omitempty"`
	// Reopened counts how often kiln went on with a session whose tab was gone, since a person spoke.
	Reopened int `json:"reopened,omitempty"`
}

// State is where a job stands.
type State string

const (
	Working State = "working" // its session is at work
	Asks    State = "asks"    // its session ended its turn with nothing to land, so it told the developer something
	Stuck   State = "stuck"   // kiln cannot go on with it, such as after it refused its work too often
	Ready   State = "ready"   // its work passed, and lands once the developer accepts it
	Landed  State = "landed"  // its work is on main
	Done    State = "done"    // its session found nothing to land, and said why
)

// Watch is what kiln knows of a monitor between two looks.
type Watch struct {
	At   time.Time `json:"at"`
	What string    `json:"what"`
	Note string    `json:"note,omitempty"`
	// Tip is main's tip at the last look after which sessions had been told all that was found.
	Tip string `json:"tip,omitempty"`
	// More is true when the next look need not wait for its time. The last one found more work than it could start, or
	// kiln could not check out main for it.
	More bool `json:"more,omitempty"`
	// Dropped are the items that the developer dropped, or that a session found nothing to do for. The monitor leaves
	// them alone while its check finds them.
	Dropped []string `json:"dropped,omitempty"`
	// Told are the items that sessions were told since Tip, while others still wait for one. Only a check that names
	// KILN_SINCE has them.
	Told []string `json:"told,omitempty"`
	// Met is when kiln first saw a monitor that has not looked yet.
	Met time.Time `json:"met,omitzero"`
}

type book struct {
	Jobs     map[string]*Job   `json:"jobs"`
	Monitors map[string]*Watch `json:"monitors"`
	// On holds each monitor that the developer turned on. No other looks by itself.
	On map[string]bool `json:"on"`
	// Ticks is true once a kiln tick began since launchd was last told to run it.
	Ticks bool `json:"ticks"`
	// Place is the ID of the Rex session that kiln made for its tabs, or "". It goes with the last tab in it.
	Place string `json:"place"`

	events []Event
}

// journal is what [Repo.Log] has read of log.jsonl so far.
type journal struct {
	sync.Mutex

	events []Event
	read   int64 // bytes
}

// reviewScope is what a review of a job's work covers, whether it ended or still runs. That is also all that the
// session does later, such as to fix what the review found, unless some of what it was asked for may be missing.
type reviewScope struct {
	// Until is the last commit that the review covers, or "" while it covers all that follows. It is the session's last
	// one before it was asked for more, or the one that the review saw, where the work was still as when it was asked.
	Until string `json:"until,omitempty"`
}

// Kind is "spec" for the build of a spec, "bug" for the fix of a reported bug, and "" for other work of a monitor.
func (j *Job) Kind() string {
	switch {
	case j.Spec:
		return "spec"
	case report.MatchString(j.Item):
		return "bug"
	}

	return ""
}

// Over is whether nothing more happens to the job.
func (j *Job) Over() bool { return j.State == Done || j.State == Landed }

// Report is why the job stands where it does, for the board and the log. What kiln writes in the session's own tab is
// only Note, since the tab shows what the session said.
func (j *Job) Report() string { return strings.TrimSpace(j.Note + "\n\n" + j.Said) }

// Source is the file that the job is for: a spec, or the report of a bug. It is "" for other work of a monitor.
func (j *Job) Source() string {
	switch {
	case j.Spec:
		return path.Join(specs, j.From+".md")
	case report.MatchString(j.Item):
		return j.Item
	}

	return ""
}

// event is something that happened to the job.
func (j *Job) event(what, note string) Event {
	return Event{What: what, Job: j.ID, From: j.From, Kind: j.Kind(), Note: note}
}

// Log returns what happened, the oldest first. The file grows for as long as the project does, and each line in it
// stays as it is. So Log reads only those that are new since its last call.
func (r *Repo) Log() ([]Event, error) {
	log := &r.events
	log.Lock()
	defer log.Unlock()

	f, err := os.Open(r.path("log.jsonl"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	} else if err != nil {
		return nil, err
	}

	defer f.Close()

	if _, err := f.Seek(log.read, io.SeekStart); err != nil {
		return nil, err
	}

	lines := bufio.NewReader(f)
	for {
		line, err := lines.ReadBytes('\n')
		if err != nil {
			// A line with no end is one that a kiln is writing.
			return slices.Clip(log.events), nil
		}

		log.read += int64(len(line))

		var e Event
		if json.Unmarshal(line, &e) == nil {
			log.events = append(log.events, e)
		}
	}
}

func (r *Repo) path(name string) string { return filepath.Join(r.dir, name) }

func (r *Repo) read() (*book, error) {
	b := &book{Jobs: map[string]*Job{}, Monitors: map[string]*Watch{}, On: map[string]bool{}}
	text, err := os.ReadFile(r.path("book.json"))
	if errors.Is(err, fs.ErrNotExist) {
		return b, nil
	} else if err != nil {
		return nil, err
	}

	if err := json.Unmarshal(text, b); err != nil {
		return nil, fmt.Errorf("%s: %w", r.path("book.json"), err)
	}

	return b, nil
}

// update is the one way to change the book. Where change fails, nothing changes.
func (r *Repo) update(ctx context.Context, change func(*book) error) error {
	unlock, err := lock(ctx, r.path("book.lock"))
	if err != nil {
		return err
	}

	defer unlock()

	b, err := r.read()
	if err != nil {
		return err
	}

	if err := change(b); err != nil {
		return err
	}

	text, err := json.MarshalIndent(b, "", "  ")
	if err != nil {
		return err
	}

	if err := save(r.path("book.json.new"), text); err != nil {
		return err
	}

	// The log comes first. A kiln that is killed in between logs the same again, and the board lists a job only once.
	if err := r.write(b.events); err != nil {
		return err
	}

	return os.Rename(r.path("book.json.new"), r.path("book.json"))
}

func (r *Repo) write(events []Event) error {
	var lines []byte

	for _, e := range events {
		line, err := json.Marshal(e)
		if err != nil {
			return err
		}

		lines = append(append(lines, line...), '\n')
	}

	f, err := os.OpenFile(r.path("log.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}

	_, err = f.Write(lines)

	return errors.Join(err, f.Close())
}

// job returns the job, or an error that names those there are.
func (b *book) job(id string) (*Job, error) {
	if j := b.Jobs[id]; j != nil {
		return j, nil
	}

	names := make([]string, 0, len(b.Jobs))
	for name := range b.Jobs {
		names = append(names, name)
	}

	slices.Sort(names)

	if len(names) == 0 {
		return nil, fmt.Errorf("no job is named %s, since there are none", id)
	}

	return nil, fmt.Errorf("no job is named %s. The jobs are %s", id, strings.Join(names, ", "))
}

// leave has a job's monitor leave alone what its check found, for as long as the check finds it. Where no check found
// the job, there is nothing to leave alone, and the monitor looks again when it is due.
func (b *book) leave(j *Job) {
	if j.Item != "" {
		w := b.watch(j.From)
		w.Dropped = append(w.Dropped, j.Item)
		w.Told = slices.DeleteFunc(w.Told, func(item string) bool { return item == j.Item })
	}
}

func (b *book) log(e Event) {
	e.At = time.Now()
	b.events = append(b.events, e)
}

// unchanged returns a job, or an error where it is no longer as the developer saw it. A later job may have the same ID.
func (b *book) unchanged(seen Job) (*Job, error) {
	j, err := b.job(seen.ID)
	if err != nil {
		return nil, err
	}

	if !j.Started.Equal(seen.Started) || !j.Changed.Equal(seen.Changed) {
		return nil, fmt.Errorf("nothing was done, since %s changed, and is %s by now: look again", j.ID, j.State)
	}

	return j, nil
}

func (b *book) watch(monitor string) *Watch {
	if b.Monitors[monitor] == nil {
		b.Monitors[monitor] = new(Watch)
	}

	return b.Monitors[monitor]
}

// Ends returns how each job ended, the newest first: its last landing, or else that it was dropped or done. A later job
// may have the same ID, and has an end of its own.
func Ends(log []Event) []Event {
	var ends []Event
	// known holds where the end of each job stands whose start is still to come.
	known := map[string]int{}

	for _, e := range slices.Backward(log) {
		switch e.What {
		case Started:
			delete(known, e.Job)
		case string(Landed), string(Done), Dropped:
			at, ok := known[e.Job]
			switch {
			case !ok:
				known[e.Job] = len(ends)
				ends = append(ends, e)
			case ends[at].What != string(Landed) && e.What == string(Landed):
				ends[at] = e
			}
		}
	}

	return ends
}

// save writes a file, and has the disk hold it before it returns. A rename could otherwise outlive what the file holds,
// where the power fails.
func save(path string, text []byte) error {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}

	_, err = f.Write(text)

	return errors.Join(err, unix.Fsync(int(f.Fd())), f.Close())
}
