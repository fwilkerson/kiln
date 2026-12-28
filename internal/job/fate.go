package job

// This file holds what becomes of a job's accept, its landing, its reviews and what its session has yet to hear as
// something happens to the job.
//
// Kiln's own words change nothing of a job at work. While its work is landing, neither does a session that is closed or
// does not start, since a landing takes none. Nor does one that is closed before it heard why its work was refused,
// since kiln opens its tab again to say so. A job whose first tab cannot open is gone from the book.

// What becomes of accept, landing, held, reviews, tries and unsaid, in this order, where:
var (
	// the developer accepts work that waits for them
	onAccept = fate{begins, begins, stays, stays, ends, ends}
	// a person says something to the session. What it does from then on is what they asked for, and its work is judged
	// anew after that
	onWords = fate{ends, ends, stays, closes, ends, ends}
	// a job that does not work goes back to work, since anyone speaks to its session
	onWake = fate{ends, stays, stays, stays, stays, stays}

	// a turn ends with work to land. What the developer accepted lasts, as the session may have repaired just
	// that. Its work needs no other review, so what follows is repairs again, whatever was asked for before
	onTurn = fate{stays, begins, stays, resumes, stays, stays}
	// a turn ends with work to land, and the session was told more since. That turn ends too, and is the one to judge
	onOvertakenTurn = fate{stays, ends, stays, stays, stays, stays}

	// the work is refused, and the session is to be told what to do
	onRefusal = fate{stays, ends, stays, stays, stays, begins}
	// the session was told that, or cannot be
	onSaid = fate{stays, stays, stays, stays, stays, ends}
	// the session gets a spec or a report that changed. What it does from then on may be what is new there
	onNewVersion = fate{stays, stays, stays, closes, stays, stays}
	// the work comes to main just as a person says more, which has ended the accept and the landing
	onLateLanding = fate{stays, stays, ends, ends, stays, ends}
	// nothing is left to land, so what the session does next is new work
	onNothingLeft = fate{ends, ends, ends, ends, stays, ends}
	// the job comes to any other state by a verdict of kiln, or as its session says that there is nothing to land
	onVerdict = map[State]fate{
		Landed: onNothingLeft,
		Asks:   onNothingLeft,
		Done:   onNothingLeft,
		Ready:  {ends, ends, begins, stays, stays, ends},
		Stuck:  {ends, ends, stays, stays, stays, ends},
	}

	// the developer drops the job
	onDrop = fate{ends, ends, ends, ends, ends, ends}
	// the job cannot go on without the developer, as where its session did not start, was closed or could not be told
	onCannotGoOn = fate{ends, stays, stays, stays, stays, ends}
)

// part says what becomes of a part of a job.
type part int

const (
	stays part = iota
	ends
	begins
	closes  // only for reviews: each covers what the session did so far, and nothing after that
	resumes // only for reviews: each that closed covers again all that the session does
)

// fate says what becomes of each part of a job as something happens to it. Each is written without the names of the
// parts, since Go then builds none that leaves one out.
type fate struct {
	accept  part // Accepted. It begins with the change in Held.
	landing part // Lands
	held    part // Held, the change that the job waits with
	reviews part // Reviews, and each review that still runs, as [Review] has it. Once it ends, neither counts.
	tries   part // Rounds, Told and Reopened. Once they end, kiln counts from 0 again.
	unsaid  part // Unsaid
}

// first is what the parts begin with that an event begins. It names only those.
type first struct {
	work   string  // the commit with which a landing begins, or the last that the reviews cover as they close
	held   *Change // the change with which the job begins to wait
	unsaid *Unsaid
}

// applyFate changes each part of the job as its fate says. Nothing begins again for a job that was dropped.
func (j *Job) applyFate(f fate, with first) {
	if j.is.State == Dropped {
		return
	}

	applyPart(f.accept, &j.is.Accepted, j.is.Held)
	applyPart(f.landing, &j.is.Lands, with.work)
	applyPart(f.held, &j.is.Held, with.held)
	applyPart(f.unsaid, &j.is.Unsaid, with.unsaid)

	switch f.reviews {
	case ends:
		j.is.Reviews, j.is.Begun = nil, nil
		// Kiln cannot tell whether one that still runs is of the work that ended here, so the session runs another.
		for task := range j.is.Unheard {
			j.is.Unheard[task] = nil
		}
	case resumes:
		for _, v := range j.is.Reviews {
			v.Until = ""
		}
	case closes:
		for _, v := range j.is.Reviews {
			v.close(with.work)
		}

		for _, v := range j.is.Unheard {
			v.close(with.work)
		}
	}

	if f.tries != stays {
		j.is.Rounds, j.is.Told, j.is.Reopened = 0, "", 0
	}
}

// applyPart changes one part of a job as its fate says. first is what the part begins with.
func applyPart[T any](p part, is *T, first T) {
	switch p {
	case ends:
		*is = *new(T)
	case begins:
		*is = first
	}
}
