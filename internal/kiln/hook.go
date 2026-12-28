package kiln

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/plain"
	"github.com/fwilkerson/kiln/internal/rex"
)

// reviews is whether a skill is the project's review.
func (c Config) reviews(skill string) bool {
	review, _ := c.reviewer()
	return skill != "" && skill == review
}

// hears is whether an event is of the job's own session. A session may start another Claude Code in its tab, such as to
// try a plugin. That one gives kiln its events for the same job, and so does each agent of the session.
func (j *Job) hears(e claude.Event) bool {
	if e.Agent {
		return false
	}

	if e.Kind == claude.Started {
		return j.Starts || j.Session == "" || !e.New
	}

	return j.Session == "" || e.Session == "" || e.Session == j.Session
}

// Hook takes an event of the session of a job, in the JSON that Claude Code gives a hook, and writes the answer to out.
func (r *Repo) Hook(ctx context.Context, id string, in io.Reader, out io.Writer) error {
	e, err := claude.Hear(in)
	if err != nil {
		return fmt.Errorf("the hook's event: %w", err)
	}

	answer, err := r.hear(ctx, id, e)

	return errors.Join(err, answer.Write(out))
}

// died sees to a job whose tab outlived its session, and closes that tab. The job keeps what Claude Code said last.
func (r *Repo) died(ctx context.Context, id, block string) error {
	said, err := rex.Text(ctx, block)
	if err != nil {
		return err
	}

	err = r.update(ctx, func(b *book) error {
		j, err := b.job(id)
		if err == nil {
			b.died(j, r.whySessionDidNotStart(said),
				"Claude Code broke off. Its tab showed:\n\n"+Fence("text", plain.Tail(said, 20)))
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
func (r *Repo) early(ctx context.Context, j *Job, e claude.Event) (claude.Answer, error) {
	c, m, err := r.rules(ctx, j)
	if !c.reviews(e.Skill) {
		return claude.Answer{}, err
	}

	if err == nil && !j.mayOweReview(c, m) {
		return claude.Answer{}, nil
	}

	var (
		ahead string
		v     verdict
	)
	if err == nil {
		ahead, v, err = r.committed(ctx, j)
	}

	why := v.tell
	switch {
	case err != nil:
		why = quoted("kiln could not look at your work", err) // a hook that only fails would let the review run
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

	b, err := r.read()
	if err != nil {
		return claude.Answer{}, err
	}

	if j, err := b.job(id); err != nil || !j.hears(e) {
		return claude.Answer{}, err
	}

	switch e.Kind {
	case claude.Stopped:
		return r.stop(ctx, b.Jobs[id], e)
	case claude.Tries:
		return r.early(ctx, b.Jobs[id], e)
	}

	reviews, err := r.reviewed(ctx, b.Jobs[id], e)
	if err != nil {
		return claude.Answer{}, err
	}

	var (
		work    string
		review  *reviewScope
		unknown error
	)

	if reviews || e.Kind == claude.Told {
		if work, err = r.worktree(id).Head(ctx); err != nil {
			return claude.Answer{}, err
		}

		unknown = r.noteFoundVersions(ctx, b.Jobs[id]) // a person's words count all the same
	}

	if reviews {
		review, err = r.scope(ctx, b.Jobs[id], work)
		if err := errors.Join(unknown, err); err != nil {
			return claude.Answer{}, err
		}
	}

	return claude.Answer{}, errors.Join(unknown, r.update(ctx, func(b *book) error {
		j, err := b.job(id)
		if err == nil {
			b.applySessionEvent(j, e, review, work)
		}

		if err == nil && e.Kind == claude.Started && block != "" {
			j.Block = block
		}

		return err
	}))
}

// reviewed is whether an event is of a review of a job's work. Once that landed, the session may review it again. This
// says nothing of the work that follows.
func (r *Repo) reviewed(ctx context.Context, j *Job, e claude.Event) (bool, error) {
	if e.Kind != claude.Used {
		return false, nil
	}

	c, err := r.Config(ctx)
	if err != nil || !c.reviews(e.Skill) {
		return false, err
	}

	return r.news(ctx, j, ref(j.ID))
}

// scope is what a review covers that starts on a job's work up to a commit. One that finds only what another covers
// already has yet to see what the session was asked for since, so that still needs a review.
func (r *Repo) scope(ctx context.Context, j *Job, work string) (*reviewScope, error) {
	if j.Reviewed == nil || j.Reviewed.open() {
		return &reviewScope{}, nil
	}

	changed, err := r.hasChangedSince(ctx, work, j.Reviewed.Until)
	if err != nil || changed {
		return &reviewScope{}, err
	}

	return &reviewScope{Until: work}, nil
}

// still has a session end the commands that it no longer needs, since kiln judges its work only once none runs. A
// server never ends by itself. still says so once, as the session may well wait for a command.
func (r *Repo) still(ctx context.Context, id string, running []claude.Task) (tell string, err error) {
	told, list := "running", ""
	for _, t := range running {
		told += " " + t.ID
		list += "\n- " + t.About
	}

	err = r.update(ctx, func(b *book) error {
		j, err := b.job(id)
		if err == nil && j.noteTold(told) {
			tell = "Commands of yours still run in the background, and your work is judged only once none does. " +
				"Stop those that you no longer need, such as a server. If you wait for one to end, end your turn " +
				"again.\n" + list
		}

		return err
	})

	return tell, err
}

// stop answers the end of a session's turn: it lands the work, or says what is missing.
func (r *Repo) stop(ctx context.Context, j *Job, e claude.Event) (claude.Answer, error) {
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

	b, err := r.read()
	if err != nil {
		return claude.Answer{}, err
	}

	if j, err = b.job(id); err != nil {
		return claude.Answer{}, err
	}

	answer := claude.Answer{Shows: fmt.Sprintf("kiln: %s is %s.", id, j.State)}
	switch {
	case j.State == Working:
		return answer, nil
	case j.State == Landed:
		answer.Shows = "kiln: the work is on main. This tab closes in a minute."
	case j.State == Ready:
		answer.Shows = fmt.Sprintf("kiln: the work passed, and lands with kiln accept %s. %s", id, j.Note)
	case j.State == Stuck:
		answer.Shows = "kiln: this needs you: " + j.Note
	}

	return answer, r.soon(j)
}

// whySessionDidNotStart says why a session did not start, from what its tab shows.
func (r *Repo) whySessionDidNotStart(said string) string {
	if claude.LacksAgent(said) {
		return "its session did not start, since Claude Code does not trust this folder yet, or main lacks the " +
			"agent. Run `claude` in " + span(r.Top) + " once and trust it, or commit your own agent on main. " +
			"Then press ⏎ here.\n\nClaude Code said:\n\n" +
			Fence("text", plain.Tail(said, 10))
	}

	return "its session did not start. Its tab showed:\n\n" + Fence("text", plain.Tail(said, 20))
}

// applySessionEvent changes a job by what Claude Code reports of its session: that it started or closed, was told
// something, ran a skill, heard from an agent, or failed. That may change whether the job's work lands. A message from
// a person, and not from kiln, calls off a landing and takes back the developer's accept. A review that completed
// counts for the job. review is what a review of the job's work covers, or nil where the event is of none. work matters
// only for a message: it is the session's last commit as that came, and what a person asks for after it needs a new
// review.
func (b *book) applySessionEvent(j *Job, e claude.Event, review *reviewScope, work string) {
	switch e.Kind {
	case claude.Started:
		j.startsAnew(e.Session, e.Keeps)
	case claude.Heard:
		j.recordBackgroundTaskEnded(e.Task, e.Completed)
	case claude.Told:
		kilns := len(e.Words) > 0 && !slices.ContainsFunc(e.Words, func(words string) bool {
			return !strings.HasPrefix(words, voice)
		})
		b.spoke(j, !kilns, work)
	case claude.Used:
		j.ranSkill(e.Task, review)
	case claude.Failed:
		j.Note = "Claude Code: " + span(e.Error)
	case claude.Closed:
		b.closed(j)
	}
}
