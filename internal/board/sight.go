package board

import (
	"time"

	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/rex"
)

// glance is how long a person takes to see that the board shows something else, and to act on that.
const glance = 500 * time.Millisecond

type deed int

// The deeds are what a person may do to what the board shows, by what they have to have seen for it. See [model.saw].
const (
	picks   deed = iota // goes by the list, as a click does, and each key but those of words
	judges              // goes by the text of the row too, such as a key that turns a monitor on
	closes              // ends the job that the text shows
	answers             // answers what the text asks
	tells               // sends words, which a session that asks takes for the answer
)

// asks notes when something came up on the screen that the person has yet to see. What they sent may have led to the
// next part of a question. They wait for that one, and write words for it before it is there.
func (m model) asks(now detailed) model {
	was := m.shown
	if now.of.key != was.of.key || !now.of.live().Same(was.of.live()) ||
		now.led == was.led && !claude.SameQuestion(now.text, was.text) {
		m.asked = time.Now()
	}

	return m
}

// closed closes the help. Nobody saw what came up behind it.
func (m model) closed() model {
	if m.help {
		m.help, m.asked = false, time.Now()
	}

	return m
}

// heeded is [model.saw] for words. Only a question has to be on the screen, for as long as it takes to see. Words may
// follow a key or other words at once, to the next part of the same question. Its text is not there yet, so the one
// that they saw is left out.
func (m model) heeded(r row) (seen detailed, why string) {
	if m.shows() && m.key == r.key { // a click may select another row while they write
		seen = m.shown
	}

	if r.asks() == rex.Question && (!seen.of.live().Same(r.live()) || time.Since(m.asked) < glance) {
		_, name := r.session()
		return detailed{}, name + " asks something now. Read that first, then ⏎ answers it. esc keeps your words for m"
	}

	if seen.led != m.led[r.key] || m.busy(r.key) {
		seen.text = ""
	}

	return seen, ""
}

// saw is the one place that decides whether a person has seen what they act on. It returns the text of the row as they
// saw it. The [Repo] checks that again, since a session may move on after the board looked. why says why they may not
// have seen it, or is "". Nothing may be done unless it is.
//
// Three keys ask nothing of it. m and / only begin words, whatever the board shows, and y answers the foot, which names
// its job.
func (m model) saw(does deed, r row) (seen detailed, why string) {
	if does == tells {
		return m.heeded(r) // the row that they write to stays, though another left
	}

	left := m.unnoticed(m.moved)
	if left == nil && does != picks {
		left = m.unnoticed(m.came)
	}

	_, name := r.session()

	switch {
	case left != nil:
		return detailed{}, "nothing was done, since " + left.name() + " just left the board: look again"
	case does == closes && (!m.shows() || m.shown.of.job == nil): // a tab stood in for the job, as in kept
		return detailed{}, "nothing was done, since the text of " + r.name() + " is not on the screen yet: look again"
	case does == answers && !m.stands():
		return detailed{}, "the key was not sent, since " + name + " moved on from what the board shows: look again"
	}

	return m.shown, ""
}

// shows is whether the text of the selected row is on the screen, be it as the row is now or as it was.
func (m model) shows() bool { return m.shown.of.key == m.key && m.shown.sheet == m.sheet }

// stands is whether the text on the screen is of the selected row as it is now. Since the read of the text began, the
// row's job must not have changed. Its session has to say what it said then, and nothing may have gone there.
func (m model) stands() bool {
	r, ok := m.selected()

	return ok && m.shows() && m.shown.of.changed().Equal(r.changed()) && m.shown.of.live().Same(r.live()) &&
		m.shown.sent == m.sent[r.key] && !m.busy(r.key)
}

// unnoticed is the row that left, where what took its place came up so lately that the person may not have seen it, or
// nil. What they do is still meant for the row that left.
func (m model) unnoticed(since time.Time) *row {
	if time.Since(since) < glance {
		return m.left
	}

	return nil
}
