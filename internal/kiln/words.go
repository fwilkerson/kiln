package kiln

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/plain"
	"github.com/fwilkerson/kiln/internal/settings"
)

const (
	// voice starts each message that kiln itself writes to a session. All others are a person's words, so it is nothing
	// that a person would type, as they may "kiln: do not land this".
	voice  = "This is kiln, and not the developer: "
	cutOff = voice + "You were cut off. Go on from where you stopped."
)

// notPermitted is what a job's session hears in place of a prompt that would hold it up until the developer comes.
const notPermitted = voice + "This did not run. It needs a permission, and a job does not wait for one. Reach your " +
	"goal in another way that is safe, such as with a new folder where you would empty one, or go on without it. Do " +
	"not disguise the same command. Say in your report what you left out. Only where the work cannot go on without " +
	"it, ask the developer with the AskUserQuestion tool to run it themselves."

// askReport asks for the lines that the package report reads.
const askReport = `End with a report for the developer, who did not watch you work. Its first sentence stands
alone on their board. Close it with a line for each of these that there is, in this form, which kiln shows by itself:

- left (<review>): what you left open, or could not show to work. Why: <reason>
- changed: what you built other than you were asked to. Why: <reason>
- filed (<review>): <report of the bug>
- fixed (<review>, <number of finds>): what was wrong
- clean (<review>): it found nothing
- tried: how you saw it work

The parentheses name the skill of the review that found it, and go where none did. Once work came back to you, report
only what is new.`

// noteHeard notes that the session of a job was told what to do. A kiln that is killed before this has the next one say
// it again.
func (r *Repo) noteHeard(ctx context.Context, id, tell string) error {
	return r.book.Update(context.WithoutCancel(ctx), func(b *book.Book) error {
		if j, _ := b.Job(id); j != nil {
			j.Heard(tell)
		}

		return nil
	})
}

// tellSession tells a job's session what it has to do before its work can land, and notes that it heard. Where the
// session cannot be told, the board says so, and kiln has to say it anew.
func (r *Repo) tellSession(ctx context.Context, id, tell string) error {
	_, failed := r.Say(ctx, id, voice+tell)
	if failed == nil {
		return r.noteHeard(ctx, id, tell)
	}

	return errors.Join(failed, r.book.Update(context.WithoutCancel(ctx), func(b *book.Book) error {
		j, err := b.Job(id)
		if err == nil {
			j.NotTold(tell, plain.ErrorNote("its session has to see to its work, and could not be told", failed)+
				"\n\nWhat it has to do:\n\n"+tell)
		}

		return err
	}))
}

// askReviews is the part of a session's first message that asks for the project's reviews. A session may decline one
// that only a hook asks for. So this names the developer's setting where the session takes its task from.
func askReviews(c settings.Config, base string, j job.Task) string {
	var list strings.Builder

	for i, review := range c.Review {
		args := strings.TrimSpace(review.Args() + " " + base + "...HEAD")
		if j.Spec {
			args += ", which builds the spec " + j.Source +
				": report too where it does not do what the spec says"
		}

		fmt.Fprintf(&list, "%d. `%s` with the args `%s`\n", i+1, review.Skill(), args)
	}

	return "Once your work is committed, have it reviewed by each of these skills, in this order. The developer asks " +
		"for them in .kiln/kiln.json.\n\n" + list.String() + "\nFix what one finds, unless you know that a finding " +
		"is wrong or not worth a change, and commit before you go on to the next.\n\nThe same holds for what you " +
		"commit later because the developer asks for more, also by an answer, or because the spec or the report " +
		"changed: once all of that is committed, have what is new reviewed, once by each. Fixes of what a review " +
		"found need no other, and neither do repairs of what kiln sends back, unless the developer said more before " +
		"you committed them."
}

// fromKiln is whether each of the words that a session got is kiln's own.
func fromKiln(words []string) bool {
	return len(words) > 0 && !slices.ContainsFunc(words, func(w string) bool { return !strings.HasPrefix(w, voice) })
}

// howItLands is the part of a session's first message that tells what kiln does with its work, whatever agent it runs.
// Only a session that works on a report hears how to settle one. A build always has something to land, so only a
// monitor's session hears of kiln done. One that is stuck must not run it, since its monitor would then leave the
// problem alone.
func howItLands(j job.Task) string {
	text := "When you end your turn, kiln takes over: in a checkout of its own, it puts your commits on main, runs " +
		"the project's gate, and lands them. What fails comes back to you as your next message. So commit your work, " +
		"and never push or merge it yourself."
	if name := j.Source; name != "" && !j.Spec {
		text += " In your commit, delete `" + name + "`, and any other report in `" + settings.Reports +
			"/` that your work settles."
	}

	if !j.Spec {
		text += " Where nothing needs doing, run `kiln done \"<why>\"` in the shell before you end, which closes the " +
			"job for good. Where you are stuck, end with a report of what stopped you, and the job waits for the " +
			"developer."
	}

	return text + "\n\n" + askReport
}

// openingPrompt is what a job's session is told as its tab opens: the job, where the session never started, and
// otherwise words.
func openingPrompt(j *job.Facts, words string) string {
	first := strings.TrimSpace(j.Prompt + "\n\n" + j.Terms)

	switch {
	case j.Session != "":
		return words
	case words == "" || words == cutOff:
		return first
	}

	return first + "\n\n" + words
}
