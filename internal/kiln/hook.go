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

// early refuses the review that a job owes until its work is committed, since the review would miss the rest. A job
// whose work landed owes none until its session does more.
func (r *Repo) early(ctx context.Context, j *job.Facts, e claude.Event) (claude.Answer, error) {
	c, m, err := r.rules(ctx, j)
	if !c.Reviews(e.Skill) {
		return claude.Answer{}, err
	}

	if err == nil && !j.OwesReview(asksReview(c, m, j)) {
		return claude.Answer{}, nil
	}

	var (
		ahead string
		v     job.Verdict
	)
	if err == nil {
		ahead, v, err = r.committed(ctx, j)
	}

	why := v.Tell
	switch {
	case err != nil:
		why = plain.Quoted("kiln could not look at your work", err) // a hook that only fails would let the review run
	case why == "" && ahead == "" && j.Landed == "":
		why = "Your branch holds no commit that main lacks."
	case why == "":
		return claude.Answer{}, nil
	}

	return claude.Answer{Refuses: "kiln: the review did not start, since it looks only at what is committed. Start " +
		"it again once all of your work is. " + why}, nil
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
		return r.early(ctx, j, e)
	}

	reviews, err := r.reviewed(ctx, j, e)
	if err != nil {
		return claude.Answer{}, err
	}

	var (
		work    string
		review  *job.Review
		unknown error
	)

	if reviews || e.Kind == claude.Told {
		if work, err = r.worktree(id).Head(ctx); err != nil {
			return claude.Answer{}, err
		}

		unknown = r.noteFoundVersions(ctx, j) // a person's words count all the same
	}

	if reviews {
		review, err = r.scope(ctx, j, work)
		if err := errors.Join(unknown, err); err != nil {
			return claude.Answer{}, err
		}
	}

	return claude.Answer{}, errors.Join(unknown, r.book.Update(ctx, func(b *book.Book) error {
		j, err := b.Job(id)
		if err == nil {
			applySessionEvent(j, e, block, review, work)
		}

		return err
	}))
}

// reviewed is whether an event is of a review of a job's work. Once that landed, the session may review it again. This
// says nothing of the work that follows.
func (r *Repo) reviewed(ctx context.Context, j *job.Facts, e claude.Event) (bool, error) {
	if e.Kind != claude.Used {
		return false, nil
	}

	c, err := r.Config(ctx)
	if err != nil || !c.Reviews(e.Skill) {
		return false, err
	}

	return r.news(ctx, j, job.Branch(j.ID))
}

// scope is what a review covers that starts on a job's work up to a commit. One that finds only what another covers
// already has yet to see what the session was asked for since, so that still needs a review.
func (r *Repo) scope(ctx context.Context, j *job.Facts, work string) (*job.Review, error) {
	if j.Reviewed == nil || j.Reviewed.Until == "" {
		return &job.Review{}, nil
	}

	changed, err := r.hasChangedSince(ctx, work, j.Reviewed.Until)
	if err != nil || changed {
		return &job.Review{}, err
	}

	return &job.Review{Until: work}, nil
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
		tell, err = r.finish(ctx, id, e.Said)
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

// applySessionEvent tells a job what Claude Code reports of its session: that it started or closed, was told something,
// ran a skill, heard from an agent, or failed. That may change whether the job's work lands. tab is the one that the
// event comes from, or "". review is what a review of the job's work covers, or nil where the event is of none. work
// matters only for a message: it is the session's last commit as that came, and what a person asks for after it needs a
// new review.
func applySessionEvent(j *job.Job, e claude.Event, tab string, review *job.Review, work string) {
	switch e.Kind {
	case claude.Started:
		j.SessionStarted(e.Session, tab, e.Keeps)
	case claude.Heard:
		j.HeardBack(e.Task, e.Completed)
	case claude.Told:
		kilns := len(e.Words) > 0 && !slices.ContainsFunc(e.Words, func(words string) bool {
			return !strings.HasPrefix(words, voice)
		})
		j.Told(!kilns, work)
	case claude.Used:
		j.RanSkill(e.Task, review)
	case claude.Failed:
		j.BrokeOff("Claude Code: " + plain.Span(e.Error))
	case claude.Closed:
		j.Closed()
	}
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
