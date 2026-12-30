package kiln

import (
	"context"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/plain"
	"github.com/fwilkerson/kiln/internal/report"
)

// Hook takes an event of the session of a job, in the JSON that Claude Code gives a hook, and writes the answer to out.
func (r *Repo) Hook(ctx context.Context, id string, in io.Reader, out io.Writer) error {
	e, err := claude.Hear(in)
	if err != nil {
		return fmt.Errorf("the hook's event: %w", err)
	}

	answer, err := r.hear(ctx, id, e)
	if err := errors.Join(err, answer.Write(out, e)); err != nil || answer.Next == "" {
		return err
	}

	return r.noteHeard(ctx, id, strings.TrimPrefix(answer.Next, voice))
}

// closeDeadTab sees to a job whose tab outlived its session, and closes that tab. The job keeps what Claude Code said
// last.
func (r *Repo) closeDeadTab(ctx context.Context, id, block string) error {
	said, err := r.rex.Text(ctx, block)
	if err != nil {
		return err
	}

	err = r.book.Update(ctx, func(b *book.Book) error {
		j, err := b.Job(id)
		if err == nil {
			j.Died(r.whySessionDidNotStart(said),
				"Claude Code broke off. Its tab showed:\n\n"+plain.Fence("text", plain.Tail(said, 20)))
		}

		return err
	})
	if err != nil {
		return err
	}

	return r.rex.Close(ctx, block) // this process runs in it, so nothing may follow
}

// hear sees to an event of a job's session, and returns what the session or the developer is to hear.
func (r *Repo) hear(ctx context.Context, id string, e claude.Event) (claude.Answer, error) {
	block := r.env.get("KILN_BLOCK")
	if e.Kind == claude.Died {
		return claude.Answer{}, r.closeDeadTab(ctx, id, block)
	}

	if e.Agent {
		return claude.Answer{}, nil
	}

	if e.Kind == claude.Started {
		return claude.Answer{}, r.sessionStarted(ctx, id, e, block)
	}

	b, err := r.book.Read()
	if err != nil {
		return claude.Answer{}, err
	}

	j, err := b.Facts(id)
	if err != nil || !j.IsOwn(e.Session) {
		return claude.Answer{}, err
	}

	// A review that the session Tries may be refused. So it is noted below, once it is not.
	if e.Kind != claude.Tries {
		r.noteReview(ctx, id, e)
	}

	switch e.Kind {
	case claude.Stopped:
		return r.turnEnded(ctx, j, e)
	case claude.Tries:
		why, err := r.landing.TooEarly(ctx, id, e.Skill)
		if err != nil || why == "" {
			r.noteReview(ctx, id, e)
			return claude.Answer{}, errors.Join(err, r.landing.ReviewBegins(ctx, id, e.Skill, e.Args))
		}

		return claude.Answer{Refuses: "kiln: the review did not start, since it looks only at what is committed. " +
			"Start it again once all of your work is. " + why}, nil
	case claude.Told:
		return claude.Answer{}, r.landing.Told(ctx, id, !fromKiln(e.Words))
	case claude.Used:
		return claude.Answer{}, r.landing.RanSkill(ctx, id, e.Skill, e.Task)
	}

	// What bears on the way to main went to the package landing, above. These are for the job itself.
	return claude.Answer{}, r.book.Update(ctx, func(b *book.Book) error {
		j, err := b.Job(id)
		if err != nil {
			return err
		}

		switch e.Kind {
		case claude.Heard:
			j.HeardBack(e.Task, e.Completed)
		case claude.Failed:
			j.BrokeOff("Claude Code: " + plain.CodeSpan(e.Error))
		case claude.Closed:
			j.Closed()
		case claude.Left:
			j.Left()
		}

		return nil
	})
}

// remindOfRunning has a session end the commands that it no longer needs, since kiln judges its work only once none
// runs. A server never ends by itself. remindOfRunning says so once, as the session may well wait for a command. What
// the session reported stays, since it may say only that it stopped the server next.
func (r *Repo) remindOfRunning(ctx context.Context, id string, e claude.Event) (tell string, err error) {
	told, list := "running", ""
	for _, t := range e.Running {
		told += " " + t.ID
		list += "\n- " + t.About
	}

	err = r.book.Update(ctx, func(b *book.Book) error {
		j, err := b.Job(id)
		if err != nil {
			return err
		}

		j.ReportedEarly(e.Said)

		if j.Remind(told) {
			tell = "Commands of yours still run in the background, and your work is judged only once none does. " +
				"Stop those that you no longer need, such as a server. If you wait for one to end, end your turn " +
				"again.\n" + list
		}

		return nil
	})

	return tell, err
}

// sessionStarted notes a session that started, and tells its commands their tab. It leaves alone one that is not the
// job's own: that may run in another tab.
func (r *Repo) sessionStarted(ctx context.Context, id string, e claude.Event, block string) error {
	own := false

	err := r.book.Update(ctx, func(b *book.Book) error {
		j, err := b.Job(id)
		if err != nil {
			return err
		}

		if own = j.SessionStarted(e.Session, block, e.Keeps); own {
			account := b.JobCost(id)
			account.Began(e.Session, e.Forgets)

			if !e.Keeps {
				account.ReviewsLost()
			}
		}

		return nil
	})
	if err != nil || !own {
		return err
	}

	return claude.ExportTab(r.env.get(claude.EnvFile), block)
}

// turnEnded answers the end of a session's turn: it lands the work, or says what is missing.
func (r *Repo) turnEnded(ctx context.Context, j *job.Facts, e claude.Event) (claude.Answer, error) {
	id := j.ID
	if len(j.Unheard) > 0 || slices.ContainsFunc(e.Running, func(t claude.Task) bool { return !t.Command }) {
		// The turn goes on once the session hears that its workflow ended. Most say only that they wait for it.
		if len(report.Read(e.Said).Items) == 0 {
			return claude.Answer{}, nil
		}

		return claude.Answer{}, r.book.Update(ctx, func(b *book.Book) error {
			j, err := b.Job(id)
			if err == nil {
				j.ReportedEarly(e.Said)
			}

			return err
		})
	}

	var (
		tell string
		err  error
	)
	if len(e.Running) > 0 {
		if tell, err = r.remindOfRunning(ctx, id, e); err == nil && tell == "" {
			return claude.Answer{}, nil // the turn goes on once its command ends
		}
	} else {
		tell, err = r.landing.EndTurn(ctx, id, e.Said)
	}

	if err != nil {
		return claude.Answer{}, err
	}

	if tell != "" {
		return claude.Answer{Next: voice + tell}, nil
	}

	b, err := r.book.Read()
	if err != nil {
		return claude.Answer{}, err
	}

	if j, err = b.Facts(id); err != nil {
		return claude.Answer{}, err
	}

	if err := r.startDue(); err != nil { // what waited for this landing
		return claude.Answer{}, err
	}

	answer := claude.Answer{Shows: fmt.Sprintf("kiln: %s is %s.", id, j.State)}
	switch {
	case j.State == job.Working:
		return answer, nil
	case j.State == job.Landed:
		answer.Shows = "kiln: the work is on main. This tab closes in a minute."
	case j.State == job.Ready:
		answer.Shows = fmt.Sprintf("kiln: the work passed, and lands with kiln accept %s. %s", id, j.Note)
	case j.State == job.Stuck:
		answer.Shows = "kiln: this needs you: " + j.Note
	}

	return answer, r.detachFollow(j)
}

// whySessionDidNotStart says why a session did not start, from what its tab shows.
func (r *Repo) whySessionDidNotStart(said string) string {
	if claude.LacksAgent(said) {
		return "its session did not start, since Claude Code does not trust this folder yet, or main lacks the " +
			"agent. Run `claude` in " + plain.CodeSpan(r.Top) + " once and trust it, or commit your own agent " +
			"on main. Then press ⏎ here.\n\nClaude Code said:\n\n" +
			plain.Fence("text", plain.Tail(said, 10))
	}

	return "its session did not start. Its tab showed:\n\n" + plain.Fence("text", plain.Tail(said, 20))
}
