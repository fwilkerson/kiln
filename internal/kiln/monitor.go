package kiln

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/git"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/monitor"
	"github.com/fwilkerson/kiln/internal/settings"
	"github.com/fwilkerson/kiln/internal/shell"
)

// Run has a monitor look for work now, whether it is due or not, and also when it is off. It takes up what the
// developer dropped too. It returns what it found.
func (r *Repo) Run(ctx context.Context, monitor string) (book.Watch, error) {
	m, err := settings.ReadMonitor(ctx, r.git, monitor)
	if err != nil {
		return book.Watch{}, err
	}

	unlock, err := r.book.Lock(ctx, book.Looking(monitor))
	if err != nil {
		return book.Watch{}, err
	}

	defer unlock()

	err = r.book.Update(ctx, func(b *book.Book) error {
		b.Watch(m.Name).Dropped = nil
		return nil
	})
	if err != nil {
		return book.Watch{}, err
	}

	return r.look(ctx, m)
}

// RunOne starts the session that a monitor with Lines would start on one item, which is the whole line that its check
// prints. It does so also where the monitor is off, where all its sessions are at work, and where the developer dropped
// that item before. words go to the session with its first message. It counts as no look, so the monitor's next one
// comes as it would have. A job that waits already keeps its words where there are none.
func (r *Repo) RunOne(ctx context.Context, monitor, item, words string, o Order) (*job.Facts, error) {
	m, err := settings.ReadMonitor(ctx, r.git, monitor)
	if err != nil {
		return nil, err
	}

	if !m.Lines || m.Check == "" {
		return nil, fmt.Errorf("%s gives one session all that it finds, so there is nothing to name: only a monitor "+
			"with a check and each: line has finds to choose from. kiln run %s has it look", m.Name, m.Name)
	}

	unlock, err := r.book.Lock(ctx, book.Looking(m.Name)) // or a look could start on the same item
	if err != nil {
		return nil, err
	}

	defer unlock()

	b, err := r.book.Read()
	if err != nil {
		return nil, err
	}

	var queued *job.Facts

	for _, j := range b.Jobs() {
		if j.From != m.Name || j.Spec || j.Item != item {
			continue
		}

		if queued = &j; j.State != job.Queued {
			return nil, fmt.Errorf("%s has a job already: %s, which is %s", item, j.ID, j.State)
		}
	}

	items, _, err := r.check(ctx, m, b.Watch(m.Name).Tip)
	if err != nil {
		return nil, err
	}

	if !slices.Contains(items, item) {
		return nil, fmt.Errorf("the check of %s does not find %q on main, so no session started. What is not "+
			"committed there does not count, and a find is named by the whole line that the check prints", m.Name, item)
	}

	task := taskFor(m, item, func(id string) bool { _, err := b.Job(id); return err == nil })
	// The job keeps the words as part of its prompt, so they are there too where its tab opens again.
	task.Prompt = strings.TrimSpace(task.Prompt + "\n\n" + words)
	task.Requested, task.Effort = true, o.Effort

	if queued != nil {
		task.ID = queued.ID

		if words == "" {
			task.Prompt = queued.Prompt
		}
	}

	o = o.forQueued(queued)

	var j *job.Facts
	if queued != nil || len(o.After) > 0 {
		j, err = r.queue(ctx, task, o.After)
	} else {
		j, err = r.start(ctx, task, m.Review)
	}

	// A job that could not start may still be there, for someone to start it anew.
	noted := r.book.Update(context.WithoutCancel(ctx), func(b *book.Book) error {
		if now, _ := b.Facts(task.ID); now == nil || now.Over() {
			return nil // it was dropped while its tab opened, say, and the monitor has to leave the item alone
		}

		w := b.Watch(m.Name)
		w.Dropped = slices.DeleteFunc(w.Dropped, func(dropped string) bool { return dropped == item })

		if usesSince(m) && !slices.Contains(w.Told, item) {
			w.Told = append(w.Told, item)
		}

		return nil
	})
	if err != nil {
		return nil, errors.Join(err, noted)
	}

	return j, noted
}

// bugReport matches the path of a bugReport.
var bugReport = regexp.MustCompile(`^` + settings.Reports + `/[^/\n]+\.md$`)

var notAlphanumeric = regexp.MustCompile(`[^a-z0-9]+`)

// check runs a monitor's check at main's tip. unchecked is whether it could not even begin.
func (r *Repo) check(
	ctx context.Context, m settings.Monitor, since string,
) (items []string, unchecked bool, err error) {
	tree := r.worktree(".main")
	if err := shell.Clean(ctx, tree, git.Main); err != nil {
		return nil, true, fmt.Errorf("kiln could not check out main for the check: %w", err)
	}

	items, err = monitor.Check(ctx, m, tree.Dir, since)

	return items, false, err
}

// look runs a monitor's check at main's tip, and starts sessions on what it finds. A look that was cut off before it
// started any never took place, so the next [Repo.Tick] looks again.
func (r *Repo) look(ctx context.Context, m settings.Monitor) (book.Watch, error) {
	// No session can start without the settings. A look would then be used up for nothing.
	if _, err := r.configToWork(ctx); err != nil {
		return book.Watch{}, err
	}

	b, err := r.book.Read()
	if err != nil {
		return book.Watch{}, err
	}

	tip, err := r.git.MainTip(ctx)
	if err != nil {
		return book.Watch{}, err
	}

	items, unchecked, failed := r.check(ctx, m, b.Watch(m.Name).Tip)
	if ctx.Err() != nil {
		return book.Watch{}, ctx.Err()
	}

	now := book.Watch{At: time.Now(), What: book.Healthy}

	switch {
	case failed != nil:
		now.What, now.Note = book.Broken, failed.Error()
	case len(items) > 0:
		now.What, now.Note = book.Found, cmp.Or(summary(items), m.Name)
	}

	// The check may have taken minutes, so it is the jobs of now that count.
	jobs, _, err := r.jobs(ctx)
	if err != nil {
		return book.Watch{}, err
	}

	// A job that was there before the check keeps its item, even if it is gone since. The check saw main without its
	// work.
	for _, j := range b.Jobs() {
		if !slices.ContainsFunc(jobs, func(now JobNow) bool { return now.ID == j.ID }) {
			jobs = append(jobs, JobNow{Facts: j})
		}
	}

	var (
		next       []string
		left, more bool
	)

	err = r.book.Update(ctx, func(b *book.Book) error {
		// Sessions and the developer add to Dropped while the check runs, so it is the book's of now that counts.
		last := b.Watch(m.Name)
		gone := func(item string) bool { return failed == nil && !slices.Contains(items, item) }
		now.Tip = last.Tip
		now.Dropped = slices.DeleteFunc(last.Dropped, gone)
		now.Told = slices.DeleteFunc(last.Told, gone)
		next, left = monitor.Pick(m, items, slices.Concat(now.Dropped, now.Told), jobsOf(m.Name, jobs))
		more = left && m.Lines                    // the one session of a monitor without Lines may work for days
		now.More = more || m.Lines && next != nil // in case kiln is killed before it started them all
		*b.Watch(m.Name) = now

		return nil
	})
	if err != nil {
		return now, err
	}

	var told, given []string // given are the jobs of this look, where two items may make the same name

	taken := func(id string) bool {
		_, err := b.Job(id)
		return err == nil || slices.Contains(given, id)
	}

	for _, item := range next {
		task := taskFor(m, item, taken)
		given = append(given, task.ID)

		if _, err := r.start(ctx, task, m.Review); err != nil {
			on := cmp.Or(summary([]string{item}), m.Name)
			failed = errors.Join(failed, fmt.Errorf("no session could start on %s: %w", on, err))
			now.What, now.Note = book.Broken, failed.Error()

			continue
		}

		told = append(told, item)
	}

	// KILN_SINCE moves on only once sessions were told all that this look found. Until then, the next look finds it
	// again, and Told keeps it from starting on the same item twice. Without KILN_SINCE, an item that the check still
	// finds after its session is work again.
	err = r.book.Update(context.WithoutCancel(ctx), func(b *book.Book) error {
		w := b.Watch(m.Name)
		w.What, w.Note = now.What, now.Note
		w.More = more || unchecked || ctx.Err() != nil && len(told) < len(next)

		switch {
		case !left && failed == nil:
			w.Tip, w.Told = tip, nil
		case usesSince(m):
			w.Told = append(w.Told, told...)
		}

		b.Log(book.Event{What: w.What, From: m.Name, Note: w.Note})
		now = *w

		return nil
	})

	return now, errors.Join(failed, err)
}

// lookForRest has a monitor that is on look again where its last look found more work than it could start.
func (r *Repo) lookForRest(ctx context.Context, name string) error {
	unlock, err := r.book.Lock(ctx, book.Looking(name))
	if err != nil {
		return err
	}

	defer unlock()

	b, err := r.book.Read()
	if err != nil {
		return err
	}

	last := b.Watch(name)
	if !last.More || !b.On[name] {
		return nil
	}

	m, err := settings.ReadMonitor(ctx, r.git, name)
	if err != nil {
		return err
	}

	jobs, _, err := r.jobs(ctx)
	if err != nil || !monitor.Due(m, time.Now(), *last, jobsOf(m.Name, jobs)) {
		return err
	}

	_, err = r.look(ctx, m)

	return err
}

// jobsOf picks the jobs that have a monitor's name.
func jobsOf(name string, jobs []JobNow) []monitor.Job {
	var its []monitor.Job

	for _, j := range jobs {
		if j.From == name {
			its = append(its, monitor.Job{Item: j.Item, Spec: j.Spec, Works: j.State == job.Working && !j.Waits()})
		}
	}

	return its
}

// slug makes a job's ID of a monitor's name and what it found. It keeps all of that, since only the check knows which
// part tells one item from the next. An ID that is longer than [claude.MaxName] loses its middle. taken are the IDs in
// use.
func slug(monitor, item string, taken func(id string) bool) string {
	const half = claude.MaxName / 2

	name := notAlphanumeric.ReplaceAllString(strings.ToLower(strings.TrimSuffix(item, ".md")), "-")
	// The monitor bugs finds bugs/a-report.md, and one bugs in the name is enough.
	name = strings.TrimPrefix(strings.Trim(name, "-"), monitor+"-")
	id := strings.Trim(monitor+"-"+name, "-")
	if all := []rune(id); len(all) > 2*half {
		id = strings.Trim(string(all[:half]), "-") + "-" + strings.Trim(string(all[len(all)-half+1:]), "-")
	}

	if !taken(id) {
		return id
	}

	for n := 2; ; n++ {
		if next := fmt.Sprintf("%s-%d", id, n); !taken(next) {
			return next
		}
	}
}

func summary(items []string) string {
	first, _, _ := strings.Cut(items[0], "\n")
	if len(items) == 1 {
		return first
	}

	return fmt.Sprintf("%s, and %d more", first, len(items)-1)
}

// taskFor is what the job is for that works on an item. taken are the IDs in use.
func taskFor(m settings.Monitor, item string, taken func(id string) bool) job.Task {
	t := job.Task{ID: m.Name, From: m.Name, Item: item, Agent: m.Agent,
		Prompt: strings.ReplaceAll(m.Prompt, "{{found}}", item)}
	if m.Lines {
		t.ID = slug(m.Name, item, taken)
	}

	if bugReport.MatchString(item) {
		t.Source = item
	}

	return t
}

// usesSince is whether a monitor's check goes by KILN_SINCE. Such a check finds an item at each look until KILN_SINCE
// moves on, also once a session is done with it. So Told has to hold the item until then.
func usesSince(m settings.Monitor) bool { return strings.Contains(m.Check, "KILN_SINCE") }
