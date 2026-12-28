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
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/sys/unix"

	"github.com/fwilkerson/kiln/internal/job"
)

// The words of an [Event] on a monitor or a gate. One on a job has the word of its [job.Line]. A gate that fails is
// [job.Refused], as other work is that kiln does not land.
const (
	Healthy = "healthy" // a check that found nothing
	Found   = "found"   // a check that found work
	Broken  = "broken"  // a check that could not run, or found work that no session could start on
	Passed  = "passed"  // a gate
)

// Event is one thing that happened, and a line of log.jsonl.
type Event struct {
	At time.Time `json:"at"`
	// What is a [job.State] that a job came to, or one of the words above and those of a [job.Line].
	What string `json:"what"`
	// Job is the job's ID, or "" for a monitor's check. From is the spec or the monitor.
	Job  string `json:"job,omitempty"`
	From string `json:"from,omitempty"`
	// Kind is [job.Facts.Kind].
	Kind string `json:"kind,omitempty"`
	Note string `json:"note,omitempty"`
	// Commits are all that the job landed so far, the oldest first.
	Commits []string `json:"commits,omitempty"`
	// Seconds is how long a gate took.
	Seconds float64 `json:"seconds,omitempty"`
}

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
	Jobs     map[string]*job.Job `json:"jobs"`
	Monitors map[string]*Watch   `json:"monitors"`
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
	b := &book{Jobs: map[string]*job.Job{}, Monitors: map[string]*Watch{}, On: map[string]bool{}}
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

// update is the one way to change the book, and logs what the changes of its jobs say. Where change fails, nothing
// changes.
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

	for _, j := range b.Jobs {
		b.take(j)
	}

	slices.SortStableFunc(b.events, func(a, b Event) int { return a.At.Compare(b.At) })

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

// facts is where a job stands, or the error of [book.job].
func (b *book) facts(id string) (*job.Facts, error) {
	j, err := b.job(id)
	if err != nil {
		return nil, err
	}

	f := j.Facts()

	return &f, nil
}

// forget deletes a job. Its last lines go to the log first, since nobody could take them later.
func (b *book) forget(id string) {
	if j := b.Jobs[id]; j != nil {
		b.take(j)
		delete(b.Jobs, id)
	}
}

// job returns the job to change, or an error that names those there are.
func (b *book) job(id string) (*job.Job, error) {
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
func (b *book) leave(j *job.Facts) {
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

// take logs what the changes of a job add to the log.
func (b *book) take(j *job.Job) {
	f := j.Facts()

	for _, l := range j.TakeLines() {
		e := event(&f, l.What, l.Note)
		e.At, e.Commits = l.At, l.Commits
		b.events = append(b.events, e)
	}
}

// unchanged returns a job, or an error where it is no longer as the developer saw it. A later job may have the same ID.
func (b *book) unchanged(seen job.Facts) (*job.Job, error) {
	j, err := b.job(seen.ID)
	if err != nil {
		return nil, err
	}

	if is := j.Facts(); !is.Started.Equal(seen.Started) || !is.Changed.Equal(seen.Changed) {
		return nil, fmt.Errorf("nothing was done, since %s changed, and is %s by now: look again", is.ID, is.State)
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
		case job.Started:
			delete(known, e.Job)
		case string(job.Landed), string(job.Done), job.Dropped:
			at, ok := known[e.Job]
			switch {
			case !ok:
				known[e.Job] = len(ends)
				ends = append(ends, e)
			case ends[at].What != string(job.Landed) && e.What == string(job.Landed):
				ends[at] = e
			}
		}
	}

	return ends
}

// event is something that happened to the job.
func event(j *job.Facts, what, note string) Event {
	return Event{What: what, Job: j.ID, From: j.From, Kind: j.Kind(), Note: note}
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
