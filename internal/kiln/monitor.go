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

// report matches the path of a report.
var report = regexp.MustCompile(`^` + settings.Reports + `/[^/\n]+\.md$`)

var unsafe = regexp.MustCompile(`[^a-z0-9]+`)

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
		next, left = pick(m, items, slices.Concat(now.Dropped, now.Told), jobs)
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

// next has a monitor that is on look again where its last look found more work than it could start.
func (r *Repo) next(ctx context.Context, monitor string) error {
	unlock, err := r.book.Lock(ctx, book.Looking(monitor))
	if err != nil {
		return err
	}

	defer unlock()

	b, err := r.book.Read()
	if err != nil {
		return err
	}

	last := b.Watch(monitor)
	if !last.More || !b.On[monitor] {
		return nil
	}

	m, err := settings.ReadMonitor(ctx, r.git, monitor)
	if err != nil {
		return err
	}

	jobs, _, err := r.jobs(ctx)
	if err != nil || !isDue(m, time.Now(), *last, jobs) {
		return err
	}

	_, err = r.look(ctx, m)

	return err
}

// freeSessions is how many more sessions of a monitor may start beside those in jobs.
func freeSessions(m settings.Monitor, jobs []JobNow) int {
	free := m.Sessions
	for _, j := range jobs {
		if j.From != m.Name || j.Spec {
			continue
		}

		if !m.Lines {
			return 0
		}

		// A job that waits for the developer keeps its item, and holds up no other.
		if j.State == job.Working && !j.Waits() {
			free--
		}
	}

	return free
}

// isDue is whether a monitor may look at a time, after its last look. More work has it look early, once a session is
// free for it.
func isDue(m settings.Monitor, now time.Time, last book.Watch, jobs []JobNow) bool {
	since := last.At.Add(m.Every)
	if last.At.IsZero() {
		since = last.Met
	}

	if m.From != m.To {
		hour := now.Hour()
		if m.From < m.To && (hour < m.From || hour >= m.To) || m.From > m.To && hour < m.From && hour >= m.To {
			return now.Sub(since) >= 24*time.Hour
		}
	}

	return last.More && freeSessions(m, jobs) > 0 || !now.Before(since)
}

// pick chooses the items to start on now, and passes over those in skip. more is true where it leaves some for later.
func pick(m settings.Monitor, items, skip []string, jobs []JobNow) (next []string, more bool) {
	free := freeSessions(m, jobs)

	for _, item := range items {
		taken := slices.Contains(skip, item)
		for _, j := range jobs {
			taken = taken || j.From == m.Name && j.Item == item
		}

		switch {
		case taken:
		case free > 0:
			next = append(next, item)
			free--
		default:
			more = true
		}
	}

	return next, more
}

// slug makes a job's ID of a monitor's name and what it found. It keeps all of that, since only the check knows which
// part tells one item from the next. An ID that is longer than [claude.MaxName] loses its middle. taken are the IDs in
// use.
func slug(monitor, item string, taken func(id string) bool) string {
	const half = claude.MaxName / 2

	name := unsafe.ReplaceAllString(strings.ToLower(strings.TrimSuffix(item, ".md")), "-")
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

	if report.MatchString(item) {
		t.Source = item
	}

	return t
}
