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
	failed := r.Say(ctx, id, voice+tell)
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

// askReview is the part of a session's first message that asks for the review. A session may decline a review that only
// a hook asks for. So this names the developer's setting where the session takes its task from.
func askReview(c settings.Config, base string, j job.Task) string {
	skill, args := c.Reviewer()
	args = strings.TrimSpace(args + " " + base + "...HEAD")
	if j.Spec {
		args += ", which builds the spec " + j.Source +
			": report too where it does not do what the spec says"
	}

	return fmt.Sprintf("Once your work is committed, run the skill `%s` on it with the args `%s`. The developer asks "+
		"for this review in .kiln/kiln.json. Fix what it finds, unless you know that a finding is wrong or not "+
		"worth a change, and commit.\n\nThe same holds for what you commit later because the developer asks for more, "+
		"also by an answer, or because the spec or the report changed: once all of that is committed, have what is "+
		"new reviewed, in one review. Fixes of what a review found need no other, and neither do repairs of what kiln "+
		"sends back, "+
		"unless the developer said more before you committed them.",
		skill, args)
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
		"and never push or merge it yourself. End with a report for the developer, who did not watch you work. Its " +
		"first sentence stands alone on their board."
	if name := j.Source; name != "" && !j.Spec {
		text += " In your commit, delete `" + name + "`, and any other report in `" + settings.Reports +
			"/` that your work settles."
	}

	if !j.Spec {
		text += " Where nothing needs doing, run `kiln done \"<why>\"` in the shell before you end, which closes the " +
			"job for good. Where you are stuck, end with a report of what stopped you, and the job waits for the " +
			"developer."
	}

	return text
}

// openingPrompt is what a job's session is told as its tab opens: the job, where the session never started, and
// otherwise words.
func openingPrompt(j *job.Facts, words string) string {
	switch {
	case j.Session != "":
		return words
	case words == "" || words == cutOff:
		return j.Prompt
	}

	return j.Prompt + "\n\n" + words
}
