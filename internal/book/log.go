package book

import (
	"bufio"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"slices"
	"sync"
	"time"

	"github.com/fwilkerson/kiln/internal/cost"
	"github.com/fwilkerson/kiln/internal/job"
)

// The words of an [Event] on a monitor or a gate. One on a job has the word of its [job.Line]. A gate that fails is
// [job.Refused], as other work is that kiln does not land.
const (
	Healthy = "healthy" // a check that found nothing
	Found   = "found"   // a check that found work
	Broken  = "broken"  // a check that could not run, or found work that no session could start on
	Passed  = "passed"  // a gate
	Spent   = "spent"   // what a session cost since the line before, whether of a job or a coordinator
)

// KindCoordinator is the Kind of an [Event] that is of a coordinator, and of no job.
const KindCoordinator = "coordinator"

// Event is one thing that happened, and a line of the log.
type Event struct {
	At time.Time `json:"at"`
	// What is a [job.State] that a job came to, or one of the words above and those of a [job.Line].
	What string `json:"what"`
	// Job is the job's ID, or "" for a monitor's check. From is the spec or the monitor.
	Job  string `json:"job,omitempty"`
	From string `json:"from,omitempty"`
	// Kind is [job.Facts.Kind], or [KindCoordinator].
	Kind string `json:"kind,omitempty"`
	// Requested is [job.Task.Requested], and Again is [job.Line.Again].
	Requested bool   `json:"requested,omitempty"`
	Again     bool   `json:"again,omitempty"`
	Note      string `json:"note,omitempty"`
	// Commits are all that the job landed so far, the oldest first.
	Commits []string `json:"commits,omitempty"`
	// Seconds is how long a gate took.
	Seconds float64 `json:"seconds,omitempty"`

	// SpentUSD is what a [Spent] line adds to all that was spent, in dollars at list prices. The log holds each dollar
	// in one such line. JobTotalUSD is the sum for the job so far, on each line of a [job.Line]. Either is 0 where no
	// session told a cost.
	SpentUSD    float64 `json:"spentUSD,omitempty"`
	JobTotalUSD float64 `json:"jobTotalUSD,omitempty"`
	// Run is the session that spent it, or the last one of the job. Review is [cost.Part.Review].
	cost.Run

	Review string `json:"review,omitempty"`

	// JobSeconds is how long the job has gone on, on each line of a [job.Line].
	JobSeconds float64 `json:"jobSeconds,omitempty"`
	job.Outcome

	// Known is how many of the Reports whoever hears of this was told before. No line of the log has it.
	Known int `json:"known,omitempty"`
}

// NewReports are the reports that whoever hears of this was not told before.
func (e Event) NewReports() []string { return e.Reports[min(e.Known, len(e.Reports)):] }

// Log returns what happened, the oldest first. The file grows for as long as the project does, and each line in it
// stays as it is. So Log reads only those that are new since its last call.
func (s *Store) Log() ([]Event, error) {
	log := &s.log
	log.Lock()
	defer log.Unlock()

	f, err := os.Open(s.path("log.jsonl"))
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

// End is how the last job with an ID ended, going by what happened since a time. It is false where none ended since.
func End(log []Event, id string, since time.Time) (Event, bool) {
	ends := Ends(Since(log, since))

	at := slices.IndexFunc(ends, func(e Event) bool { return e.Job == id })
	if at < 0 {
		return Event{}, false
	}

	return ends[at], true
}

// Ends returns how each job ended, the newest first: its last landing, or else that it was dropped or done. A later job
// may have the same ID, and has an end of its own. The JobTotalUSD of each is all that the job cost, also after that
// line.
func Ends(log []Event) []Event {
	var ends []Event
	// known holds where the end of each job stands whose start is still to come. later holds what each job spent after
	// the line that the loop is at.
	known, later := map[string]int{}, map[string]float64{}

	for _, e := range slices.Backward(log) {
		switch e.What {
		case job.Started, string(job.Queued):
			delete(known, e.Job)
			delete(later, e.Job)
		case Spent:
			later[e.Job] += e.SpentUSD
		case string(job.Landed), string(job.Done), string(job.Dropped):
			e.JobTotalUSD += later[e.Job]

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

// EventOf is something that happened to the job.
func EventOf(j *job.Facts, what, note string) Event {
	return Event{What: what, Job: j.ID, From: j.From, Kind: j.Kind(), Requested: j.Requested, Note: note}
}

// Since is the part of the log since a time.
func Since(log []Event, at time.Time) []Event {
	first := slices.IndexFunc(log, func(e Event) bool { return !e.At.Before(at) })
	if first < 0 {
		return nil
	}

	return log[first:]
}

// journal is what [Store.Log] has read of the log so far.
type journal struct {
	sync.Mutex

	events []Event
	read   int64 // bytes
}

// appendToLog adds a line for each event to the end of the log file.
func (s *Store) appendToLog(events []Event) error {
	var lines []byte

	for _, e := range events {
		line, err := json.Marshal(e)
		if err != nil {
			return err
		}

		lines = append(append(lines, line...), '\n')
	}

	f, err := os.OpenFile(s.path("log.jsonl"), os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}

	_, err = f.Write(lines)

	return errors.Join(err, f.Close())
}
