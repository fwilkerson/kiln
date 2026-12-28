package kiln

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"time"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/cost"
	"github.com/fwilkerson/kiln/internal/settings"
)

// StatusLine takes what Claude Code gives the command of a status line, and notes what the session cost so far. id is
// its job, or "" for the coordinator. It then runs the developer's own command with the same input, which prints to
// out. So their line stays as it is, whatever goes wrong with the cost. The error is that of their command alone, and
// uncounted is why the cost could not be noted. dir is the main checkout.
func StatusLine(ctx context.Context, dir, id string, in io.Reader, out io.Writer) (uncounted, err error) {
	said, err := io.ReadAll(in)
	if err != nil {
		return nil, err
	}

	s, uncounted := claude.HearStatus(bytes.NewReader(said))
	if uncounted == nil {
		uncounted = noteCost(ctx, dir, id, s)
	}

	own := claude.OwnStatusLine(dir, s.Project)
	if own == "" {
		return uncounted, nil
	}

	line := exec.CommandContext(ctx, "sh", "-c", own)
	line.Stdin, line.Stdout, line.Stderr = bytes.NewReader(said), out, os.Stderr

	return uncounted, line.Run()
}

// costTime is how long the developer's status line waits at most for kiln to note a cost.
const costTime = 2 * time.Second

// noteReview notes where a review of a job's work begins and ends, so that its cost can be told from the rest. Whatever
// goes wrong with that is no reason to stop the session.
func (r *Repo) noteReview(ctx context.Context, id string, e claude.Event) {
	c, unread := settings.ReadConfig(ctx, r.git)
	begins := e.Kind == claude.Tries && unread == nil && c.IsReview(e.Skill)

	b, err := r.book.Read()
	if err != nil {
		return
	}

	if account := b.JobCost(id); account == nil || !begins && !account.Reviewing() {
		return
	}

	_ = r.book.Update(ctx, func(b *book.Book) error {
		account := b.JobCost(id)

		switch {
		case account == nil:
			return errors.New("the job is gone")
		case begins:
			account.ReviewBegan(e.Skill)
		case e.Kind == claude.Used && (!e.Forked || !c.IsReview(e.Skill)):
			// The session itself is at the review, until its next one or the end of its turn.
		case e.Kind == claude.Used && e.Task != "":
			account.ReviewWentOn(e.Task)
		case e.Kind == claude.Heard:
			account.ReviewEnded(e.Task)
		default:
			account.ReviewEnded("")
		}

		return nil
	})
}

// sessionSettings is what a session gets as KILN_SETTINGS. project is the folder where it starts, and allow what it may
// do unasked.
func (r *Repo) sessionSettings(project string, allow []string) string {
	return claude.Settings(r.Top, project, `"$KILN" statusline`, allow)
}

// noteCost notes what a session cost so far, where that is news. Claude Code ends a status line as soon as there is
// more to show, and by then the cost may be half noted. So this goes on to its end.
func noteCost(ctx context.Context, dir, id string, s claude.Status) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), costTime)
	defer cancel()

	r, err := Find(ctx, dir)
	if err != nil {
		return err
	}

	told := func(b *book.Book) bool {
		account := b.CoordinatorCost
		if id != "" {
			account = b.JobCost(id)
		}

		return account != nil &&
			account.Told(time.Now(), cost.Run{Session: s.Session, Model: s.Model, Effort: s.Effort}, s.USD)
	}

	// Nothing writes this b. It only shows whether there is news, since a status line runs every few seconds.
	b, err := r.book.Read()
	if err != nil || !told(b) {
		return err
	}

	return r.book.Update(ctx, func(b *book.Book) error { told(b); return nil })
}
