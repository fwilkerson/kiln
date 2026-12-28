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

// bugReport matches the path of a bugReport.
var bugReport = regexp.MustCompile(`^` + settings.Reports + `/[^/\n]+\.md$`)

var notAlphanumeric = regexp.MustCompile(`[^a-z0-9]+`)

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

	var items []string

	tree := r.worktree(".main")
	failed := shell.Clean(ctx, tree, git.Main)

	unchecked := failed != nil
	if unchecked {
		failed = fmt.Errorf("kiln could not check out main for the check: %w", failed)
	} else {
		items, failed = monitor.Check(ctx, m, tree.Dir, b.Watch(m.Name).Tip)
	}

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
		case strings.Contains(m.Check, "KILN_SINCE"):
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
