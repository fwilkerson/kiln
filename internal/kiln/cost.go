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
// out, and keeps what that says of a job for the board. So their line stays as it is, whatever goes wrong with kiln's
// notes. The error is that of their command alone, and unnoted is why kiln could not note something. dir is the main
// checkout.
func StatusLine(ctx context.Context, dir, id string, in io.Reader, out io.Writer) (unnoted, err error) {
	said, err := io.ReadAll(in)
	if err != nil {
		return nil, err
	}

	// Claude Code ends a status line as soon as there is more to show, and by then the cost may be half noted. So that
	// goes on to its end.
	noting, cancel := context.WithTimeout(context.WithoutCancel(ctx), costTime)
	defer cancel()

	r, unnoted := Find(noting, dir)

	s, uncounted := claude.HearStatus(bytes.NewReader(said))
	if unnoted == nil && uncounted == nil {
		uncounted = r.noteCost(noting, id, s)
	}

	unnoted = errors.Join(unnoted, uncounted)

	var printed bytes.Buffer

	if own := claude.OwnStatusLine(dir, s.Project); own != "" {
		line := exec.CommandContext(ctx, "sh", "-c", own)
		line.Stdin, line.Stdout, line.Stderr = bytes.NewReader(said), io.MultiWriter(out, &printed), os.Stderr
		line.WaitDelay = leaveTime

		if err = line.Run(); errors.Is(err, exec.ErrWaitDelay) {
			err = nil // it did well, and left a program running, such as one that fills a cache
		}
	}

	// What a command had printed as it was cut off may be half a line.
	if r == nil || id == "" || ctx.Err() != nil {
		return unnoted, err
	}

	if err != nil {
		printed.Reset() // Claude Code shows nothing of a command that fails
	}

	return errors.Join(unnoted, r.keepStatusLine(id, s.Session, printed.Bytes())), err
}

// leaveTime is how long kiln still reads what the developer's command prints, once that has ended.
const leaveTime = 100 * time.Millisecond

// costTime is how long the developer's status line waits at most for kiln to note a cost.
const costTime = 2 * time.Second

// keepStatusLine keeps what a session's status line says, for the board, where the session is the job's own. It keeps
// nothing for a job that is gone, so that none is left for a later job of that name.
func (r *Repo) keepStatusLine(id, session string, says []byte) error {
	b, err := r.book.Read()
	if err != nil {
		return err
	}

	if j, _ := b.Facts(id); j == nil || !j.IsOwn(session) {
		return nil
	}

	return r.book.KeepStatusLine(id, says)
}

// noteCost notes what a session cost so far, where that is news.
func (r *Repo) noteCost(ctx context.Context, id string, s claude.Status) error {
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
// do unasked. It hears refuses where it would ask for any other permission, or does ask where that is "".
func (r *Repo) sessionSettings(project string, allow []string, refuses string) string {
	return claude.Settings(r.Top, project, `"$KILN" statusline`, allow, refuses)
}
