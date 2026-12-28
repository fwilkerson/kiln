package kiln

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/plain"
	"github.com/fwilkerson/kiln/internal/rex"
)

// Hook takes an event of the session of a job, in the JSON that Claude Code gives a hook, and writes the answer to out.
func (r *Repo) Hook(ctx context.Context, id string, in io.Reader, out io.Writer) error {
	e, err := claude.Hear(in)
	if err != nil {
		return fmt.Errorf("the hook's event: %w", err)
	}

	answer, err := r.hear(ctx, id, e)
	if err := errors.Join(err, answer.Write(out)); err != nil || answer.Next == "" {
		return err
	}

	return r.noteHeard(ctx, id, strings.TrimPrefix(answer.Next, voice))
}

// died sees to a job whose tab outlived its session, and closes that tab. The job keeps what Claude Code said last.
func (r *Repo) died(ctx context.Context, id, block string) error {
	said, err := rex.Text(ctx, block)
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

	return rex.Close(ctx, block) // this process runs in it, so nothing may follow
}

// hear sees to an event of a job's session, and returns what the session or the developer is to hear.
func (r *Repo) hear(ctx context.Context, id string, e claude.Event) (claude.Answer, error) {
	block := os.Getenv("KILN_BLOCK")
	if e.Kind == claude.Died {
		return claude.Answer{}, r.died(ctx, id, block)
	}

	if e.Kind == claude.Started {
		if err := claude.NameTab(os.Getenv(claude.EnvFile), block); err != nil {
			return claude.Answer{}, err
		}
	}

	b, err := r.book.Read()
	if err != nil {
		return claude.Answer{}, err
	}

	j, err := b.Facts(id)
	if err != nil || !hears(j, e) {
		return claude.Answer{}, err
	}

	switch e.Kind {
	case claude.Stopped:
		return r.stop(ctx, j, e)
	case claude.Tries:
		why, err := r.landing.TooEarly(ctx, id, e.Skill)
		if err != nil || why == "" {
			return claude.Answer{}, err
		}

		return claude.Answer{Refuses: "kiln: the review did not start, since it looks only at what is committed. " +
			"Start it again once all of your work is. " + why}, nil
	case claude.Told:
		return claude.Answer{}, r.landing.Told(ctx, id, !fromKiln(e.Words))
	case claude.Used:
		return claude.Answer{}, r.landing.RanSkill(ctx, id, e.Skill, e.Task)
	}

	return claude.Answer{}, r.book.Update(ctx, func(b *book.Book) error {
		j, err := b.Job(id)
		if err == nil {
			applySessionEvent(j, e, block)
		}

		return err
	})
}

// still has a session end the commands that it no longer needs, since kiln judges its work only once none runs. A
// server never ends by itself. still says so once, as the session may well wait for a command.
func (r *Repo) still(ctx context.Context, id string, running []claude.Task) (tell string, err error) {
	told, list := "running", ""
	for _, t := range running {
		told += " " + t.ID
		list += "\n- " + t.About
	}

	err = r.book.Update(ctx, func(b *book.Book) error {
		j, err := b.Job(id)
		if err == nil && j.Remind(told) {
			tell = "Commands of yours still run in the background, and your work is judged only once none does. " +
				"Stop those that you no longer need, such as a server. If you wait for one to end, end your turn " +
				"again.\n" + list
		}

		return err
	})

	return tell, err
}

// stop answers the end of a session's turn: it lands the work, or says what is missing.
func (r *Repo) stop(ctx context.Context, j *job.Facts, e claude.Event) (claude.Answer, error) {
	id := j.ID
	if len(j.Unheard) > 0 || slices.ContainsFunc(e.Running, func(t claude.Task) bool { return !t.Command }) {
		return claude.Answer{}, nil // the turn goes on once the session hears that its workflow ended
	}

	var (
		tell string
		err  error
	)
	if len(e.Running) > 0 {
		if tell, err = r.still(ctx, id, e.Running); err == nil && tell == "" {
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

	return answer, r.soon(j)
}

// whySessionDidNotStart says why a session did not start, from what its tab shows.
func (r *Repo) whySessionDidNotStart(said string) string {
	if claude.LacksAgent(said) {
		return "its session did not start, since Claude Code does not trust this folder yet, or main lacks the " +
			"agent. Run `claude` in " + plain.Span(r.Top) + " once and trust it, or commit your own agent on main. " +
			"Then press ⏎ here.\n\nClaude Code said:\n\n" +
			plain.Fence("text", plain.Tail(said, 10))
	}

	return "its session did not start. Its tab showed:\n\n" + plain.Fence("text", plain.Tail(said, 20))
}

// applySessionEvent tells a job what Claude Code reports of its session: that it started or closed, heard from an
// agent, or failed. tab is the one that the event comes from, or "". What bears on the way to main, such as that the
// session was told something, goes to the package landing.
func applySessionEvent(j *job.Job, e claude.Event, tab string) {
	switch e.Kind {
	case claude.Started:
		j.SessionStarted(e.Session, tab, e.Keeps)
	case claude.Heard:
		j.HeardBack(e.Task, e.Completed)
	case claude.Failed:
		j.BrokeOff("Claude Code: " + plain.Span(e.Error))
	case claude.Closed:
		j.Closed()
	}
}

// fromKiln is whether each of the words that a session got is kiln's own.
func fromKiln(words []string) bool {
	return len(words) > 0 && !slices.ContainsFunc(words, func(w string) bool { return !strings.HasPrefix(w, voice) })
}

// hears is whether an event is of a job's own session. A session may start another Claude Code in its tab, such as to
// try a plugin. That one gives kiln its events for the same job, and so does each agent of the session.
func hears(j *job.Facts, e claude.Event) bool {
	if e.Agent {
		return false
	}

	if e.Kind == claude.Started {
		return j.Starts || j.Session == "" || !e.New
	}

	return j.Session == "" || e.Session == "" || e.Session == j.Session
}
