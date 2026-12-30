// Package book holds what kiln keeps in .git/kiln from one run to the next: the book of jobs, monitors and the
// coordinator, with what each cost, the log of what happened, and the locks. It keeps things and decides nothing.
//
// Each kiln process reads the [Book] anew, and changes it only in [Store.Update], on what the disk holds by then. A
// kiln that is killed in the middle of a change leaves the book as it was before, or with all of the change. The log
// gets its lines first. So at worst it tells of a change that the book lacks, and tells it again once that is made
// anew.
//
// # Locks
//
// A kiln locks what it is about to do, which is an [Act]. Another that is to do the same waits until the first is done
// or gone, since a lock ends with the process that holds it. So a lock says only that a kiln which is alive is at it.
// What has to happen next stands in the book. Whoever holds a lock waits only for those below it:
//
//	Resuming              one job, until its session is told what came of its landing
//	Landing, EndingTurn   one job's way to main, and the judging of its session's turn before that
//	MovingMain            main, and the checkout where work passes the gate, which all jobs share
//	Ticking, Looking      the looks of all monitors
//	Scheduling            what launchd runs
//	MovingTabs            the tabs and worktrees of all jobs, as they open and close, and the coordinator's tab
//	Coordinating          the coordinator in a tab of the developer's, for as long as it runs
//	TellingUnheard        the news that the coordinator is about to hear
//	Store.Update          the book and the log, for a moment
//
// In another order, two kilns could wait for each other for good:
//
//   - An accept waits until another process has landed the work. So it holds no lock meanwhile.
//   - A job at its landing waits for main. So whoever has main never waits for the landing of a job.
//   - Whoever resumes a job opens its tab, and so does a look. So whoever moves tabs waits for neither.
//   - Scheduling waits until a kiln tick has begun and changed the book. So a tick never waits for Scheduling.
//   - All of them change the book. So a change of it waits for no lock, and makes no other change.
package book

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/fwilkerson/kiln/internal/coordinator"
	"github.com/fwilkerson/kiln/internal/cost"
	"github.com/fwilkerson/kiln/internal/job"
)

// Book is where each job and each monitor stands. A change to it counts only in [Store.Update].
type Book struct {
	// On holds each monitor that the developer turned on. No other looks by itself.
	On map[string]bool
	// Ticked is true once a kiln tick began since launchd was last told to run it.
	Ticked bool
	// Place is the ID of the Rex session that kiln made for its tabs, or "". It goes with the last tab in it.
	Place string
	// Coordinator is the session with which the developer decides what to build.
	Coordinator *coordinator.Coordinator
	// CoordinatorCost is what all coordinators of the project cost so far.
	CoordinatorCost *cost.Account
	// Unheard is how each job ended of which the coordinator has yet to hear, the oldest first. [Store.Update] adds to
	// it, and [Book.HasHeard] takes from it.
	Unheard []Event

	jobs     map[string]*job.Job
	costs    map[string]*cost.Account // of each job
	monitors map[string]*Watch
	events   []Event
}

// Store is the folder where kiln keeps all this for one repository.
type Store struct {
	dir   string
	waits func(what string)
	log   journal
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

// Add enters a job, in place of any that has its ID.
func (b *Book) Add(j *job.Job) {
	id := j.Facts().ID
	b.Remove(id)
	b.jobs[id] = j
}

// DropItem has the monitor that started a job leave alone the item it started the job for, for as long as its check
// finds that. Where no check found the job, there is nothing to leave alone, and the monitor looks again when it is
// due.
func (b *Book) DropItem(j job.Facts) {
	if j.Item != "" {
		w := b.Watch(j.From)
		w.Dropped = append(w.Dropped, j.Item)
		w.Told = slices.DeleteFunc(w.Told, func(item string) bool { return item == j.Item })
	}
}

// Facts is where a job stands, or the error of [Book.Job].
func (b *Book) Facts(id string) (*job.Facts, error) {
	j, err := b.Job(id)
	if err != nil {
		return nil, err
	}

	f := j.Facts()

	return &f, nil
}

// HasHeard notes that the coordinator heard some of what is Unheard.
func (b *Book) HasHeard(news []Event) {
	b.Unheard = slices.DeleteFunc(b.Unheard, func(e Event) bool {
		return slices.ContainsFunc(news, func(heard Event) bool { return heard.Job == e.Job && heard.At.Equal(e.At) })
	})
}

// Job returns the job to change, or an error that names those there are.
func (b *Book) Job(id string) (*job.Job, error) {
	if j := b.jobs[id]; j != nil {
		return j, nil
	}

	if len(b.jobs) == 0 {
		return nil, fmt.Errorf("no job is named %s, since there are none", id)
	}

	names := slices.Sorted(maps.Keys(b.jobs))

	return nil, fmt.Errorf("no job is named %s. The jobs are %s", id, strings.Join(names, ", "))
}

// JobCost is what a job cost so far, or nil where there is no such job.
func (b *Book) JobCost(id string) *cost.Account {
	if b.jobs[id] == nil {
		return nil
	}

	if b.costs[id] == nil {
		b.costs[id] = new(cost.Account)
	}

	return b.costs[id]
}

// Jobs is where each job stands, in the order of their IDs.
func (b *Book) Jobs() []job.Facts {
	all := make([]job.Facts, 0, len(b.jobs))
	for _, id := range slices.Sorted(maps.Keys(b.jobs)) {
		all = append(all, b.jobs[id].Facts())
	}

	return all
}

// Log adds an event that happens now. What happens to a job gets to the log by itself.
func (b *Book) Log(e Event) {
	e.At = time.Now()
	b.events = append(b.events, e)
}

// Remove deletes a job, if it is there. Its last lines go to the log first, since they go with the job.
func (b *Book) Remove(id string) {
	if j := b.jobs[id]; j != nil {
		b.JobCost(id).ClosePart()
		b.logLines(j)
		delete(b.jobs, id)
		delete(b.costs, id)
	}
}

// Watch returns what kiln knows of a monitor, to read or to change. For one that it never met, that is nothing yet.
func (b *Book) Watch(monitor string) *Watch {
	if b.monitors[monitor] == nil {
		b.monitors[monitor] = new(Watch)
	}

	return b.monitors[monitor]
}

// New is what kiln keeps in a folder, which need not be there yet. waits is told what a call waits for, where another
// kiln may be at that for an hour. It may be nil.
func New(dir string, waits func(what string)) *Store { return &Store{dir: dir, waits: waits} }

// Job is where a job stands now, or the error of [Book.Job].
func (s *Store) Job(id string) (job.Facts, error) {
	b, err := s.Read()
	if err != nil {
		return job.Facts{}, err
	}

	j, err := b.Facts(id)
	if err != nil {
		return job.Facts{}, err
	}

	return *j, nil
}

// KeepNews keeps news for the coordinator that is too long to tell, and returns the file. The newest nine stay, since
// the coordinator may be in a long turn as several come.
func (s *Store) KeepNews(news string) (file string, err error) {
	file = s.path("news-" + time.Now().Format("20060102-150405.000000") + ".txt")
	if err := os.WriteFile(file, []byte(news), 0o600); err != nil {
		return "", err
	}

	kept, err := filepath.Glob(s.path("news-*.txt")) // the oldest first
	for _, old := range kept[:max(0, len(kept)-9)] {
		err = errors.Join(err, os.Remove(old))
	}

	return file, err
}

// KeepOutput keeps what the gate printed on a job's work, in place of what it printed before, and returns the file.
func (s *Store) KeepOutput(job string, printed []byte) (file string, err error) {
	file = s.path("gate-" + strings.ReplaceAll(job, "/", "-") + ".log")

	return file, os.WriteFile(file, printed, 0o600)
}

// KeepStatusLine keeps what the status line of a job's session says, in place of what it said before.
func (s *Store) KeepStatusLine(job string, says []byte) error {
	next := s.path(statusFile(job) + ".new")
	if err := os.WriteFile(next, says, 0o600); err != nil {
		return err
	}

	return os.Rename(next, s.path(statusFile(job))) // so nobody reads half of it
}

// MakeDir makes the folder, where it is not there yet.
func (s *Store) MakeDir() error { return os.MkdirAll(s.dir, 0o755) }

// Read returns the book as it is now.
func (s *Store) Read() (*Book, error) {
	p := page{Jobs: map[string]*job.Job{}, Monitors: map[string]*Watch{}, On: map[string]bool{},
		Costs: map[string]*cost.Account{}, Coordinator: new(coordinator.Coordinator), CoordinatorCost: new(cost.Account)}

	text, err := os.ReadFile(s.path("book.json"))
	if err == nil {
		if err := json.Unmarshal(text, &p); err != nil {
			return nil, fmt.Errorf("%s: %w", s.path("book.json"), err)
		}
	} else if !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}

	return &Book{On: p.On, Ticked: p.Ticks, Place: p.Place, Coordinator: p.Coordinator,
		CoordinatorCost: p.CoordinatorCost, Unheard: p.Unheard, jobs: p.Jobs, costs: p.Costs, monitors: p.Monitors}, nil
}

// StatusLine is what [Store.KeepStatusLine] kept of a job last, or "".
func (s *Store) StatusLine(job string) (string, error) {
	says, err := os.ReadFile(s.path(statusFile(job)))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}

	return string(says), err
}

// TickLog is the file for what the kiln tick prints that launchd runs.
func (s *Store) TickLog() string { return s.path("tick.log") }

// Update is the one way to change the book, and logs what the changes of its jobs say. The jobs that wait for those
// hear of it in the same change, and so does the coordinator's news. So no kill comes in between. Where change fails,
// nothing changes. change must take no lock, and make no other update.
func (s *Store) Update(ctx context.Context, change func(*Book) error) error {
	unlock, err := lock(ctx, s.path("book.lock"))
	if err != nil {
		return err
	}

	defer unlock()

	b, err := s.Read()
	if err != nil {
		return err
	}

	if err := change(b); err != nil {
		return err
	}

	for _, j := range b.jobs {
		b.logLines(j)
	}

	b.tellQueued()
	b.keepUnheard()

	b.logCost(Event{What: Spent, Kind: KindCoordinator}, b.CoordinatorCost)

	slices.SortStableFunc(b.events, func(a, b Event) int { return a.At.Compare(b.At) })

	text, err := json.MarshalIndent(page{b.jobs, b.costs, b.monitors, b.On, b.Ticked, b.Place, b.Coordinator,
		b.CoordinatorCost, b.Unheard}, "", "  ")
	if err != nil {
		return err
	}

	if err := save(s.path("book.json.new"), text); err != nil {
		return err
	}

	// The log comes first. A kiln that is killed in between logs the same again, which is better than never. The board
	// lists a job only once, but what a session spent then counts twice.
	if err := s.appendToLog(b.events); err != nil {
		return err
	}

	return os.Rename(s.path("book.json.new"), s.path("book.json"))
}

// mostUnheard is how many ends of jobs kiln keeps while no coordinator is there to hear of them. There may never be
// another one, and each change of the book writes them all.
const mostUnheard = 50

// page is a [Book] as the disk holds it.
type page struct {
	Jobs     map[string]*job.Job      `json:"jobs"`
	Costs    map[string]*cost.Account `json:"costs"`
	Monitors map[string]*Watch        `json:"monitors"`
	On       map[string]bool          `json:"on"`
	Ticks    bool                     `json:"ticks"`
	Place    string                   `json:"place"`

	Coordinator     *coordinator.Coordinator `json:"coordinator"`
	CoordinatorCost *cost.Account            `json:"coordinatorCost"`
	Unheard         []Event                  `json:"unheard,omitempty"`
}

// keepUnheard keeps how jobs ended in this change until the coordinator has heard of it.
func (b *Book) keepUnheard() {
	if !b.Coordinator.Began() {
		return
	}

	for _, e := range b.events {
		switch job.State(e.What) {
		case job.Landed, job.Done, job.Dropped:
			if !e.Again {
				b.Unheard = append(b.Unheard, e)
			}
		}
	}

	if b.Coordinator.Session() == "" {
		b.Unheard = b.Unheard[max(0, len(b.Unheard)-mostUnheard):]
	}
}

// logCost moves what an account has for the log to the events that [Store.Update] writes there. e is each such line
// without what the account says.
func (b *Book) logCost(e Event, a *cost.Account) {
	for _, part := range a.TakeClosed() {
		e.At, e.SpentUSD, e.Run, e.Review = part.At, part.USD, part.Run, part.Review
		b.events = append(b.events, e)
	}
}

// logLines moves the lines that a job gathered as it changed to the events that [Store.Update] writes to the log. What
// the job spent comes first, so that each line tells the sum of what the log holds by then.
func (b *Book) logLines(j *job.Job) {
	f, account, lines := j.Facts(), b.JobCost(j.Facts().ID), j.TakeLines()
	if len(lines) > 0 {
		account.ClosePart()
	}

	b.logCost(EventOf(&f, Spent, ""), account)

	for _, l := range lines {
		e := EventOf(&f, l.What, l.Note)
		e.At, e.Commits, e.JobTotalUSD, e.Run = l.At, l.Commits, account.USD(), account.LastRun()
		e.JobSeconds, e.Outcome, e.Again = l.At.Sub(f.Started).Seconds(), l.Outcome, l.Again
		b.events = append(b.events, e)
	}
}

// tellQueued has each job that waits for others know what became of those in this change.
func (b *Book) tellQueued() {
	for _, j := range b.jobs {
		if j.Facts().State != job.Queued {
			continue
		}

		for _, e := range b.events {
			j.OtherCameTo(e.Job, e.What)
		}

		for _, other := range j.Facts().After {
			if b.jobs[other.ID] == nil && other.Ended == "" {
				j.OtherCameTo(other.ID, job.Gone)
			}
		}
	}
}

func (s *Store) path(name string) string { return filepath.Join(s.dir, name) }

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

func statusFile(job string) string { return "status-" + job + ".line" }
