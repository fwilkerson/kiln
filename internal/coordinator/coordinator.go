// Package coordinator holds the rules of a coordinator, the session with which the developer decides what to build. It
// says whether a session goes on or a new one begins, and what of the developer's words its notes may still lack.
//
//	c.Told(now, "yes", "")              // the developer typed this
//	words := c.HandOver(now, notes)     // all that they typed since the notes last followed their words
//	c.HandOver(later, notes)            // the same again, since the notes did not change
//
// kiln judges none of these words. Whether one is a decision that belongs in the notes, the session says.
package coordinator

import (
	"encoding/json"
	"slices"
	"strings"
	"time"
)

// MostWords is how many words the notes may have before kiln has the coordinator trim them.
const MostWords = 700

// Coordinator is the coordinator of a project, and what the developer typed to it. The zero value is one that never
// began.
type Coordinator struct{ kept kept }

// Word is something that the developer typed.
type Word struct {
	At time.Time `json:"at"`
	// Before is what it answers: the question, or the last paragraph of the reply before it.
	Before string `json:"before,omitempty"`
	Text   string `json:"text"`
}

// Block is its tab, or "" where it has none that kiln knows of.
func (c *Coordinator) Block() string { return c.kept.Block }

// Closed is for a session that the developer ended. The next one begins anew.
func (c *Coordinator) Closed() { c.kept.Session, c.kept.Block = "", "" }

// Died is for a session that broke off by itself. One that never started has nothing to go on with, and why says what
// kept it from starting. Any other goes on.
func (c *Coordinator) Died(why string) {
	c.kept.Block, c.kept.Server = "", ""
	if c.kept.Opening {
		c.kept.Session, c.kept.Failed = "", why
	}
}

// HandOver returns what the developer typed since the last HandOver that a change of the notes followed. So nothing is
// lost where the edit was refused, or where the session broke off before it. notes is what they hold now.
func (c *Coordinator) HandOver(now time.Time, notes string) []Word {
	if last := c.kept.Handed; !last.IsZero() && notes != c.kept.Notes {
		c.kept.Words = slices.DeleteFunc(c.kept.Words, func(w Word) bool { return !w.At.After(last) })
	}

	c.kept.Handed, c.kept.Notes = now, notes

	return slices.Clone(c.kept.Words)
}

// Is is whether a session is the coordinator's own. One that it runs in its tab gives kiln its events too.
func (c *Coordinator) Is(session string) bool { return session != "" && session == c.kept.Session }

// Left is for a session that gives its place to another in the same process, as with /clear.
func (c *Coordinator) Left() { c.kept.Opening = true }

// MarshalJSON implements [json.Marshaler].
func (c *Coordinator) MarshalJSON() ([]byte, error) { return json.Marshal(c.kept) }

// Opened is for a tab that opened in a server of Rex.
func (c *Coordinator) Opened(block, server string) { c.kept.Block, c.kept.Server = block, server }

// Opens is for a tab that is about to open, with a session to go on with or "".
func (c *Coordinator) Opens(session string) {
	c.kept.Session, c.kept.Block, c.kept.Server, c.kept.Failed = session, "", "", ""
	c.kept.Opening = true
}

// Said is for a reply of the session. What the developer types next may answer the end of it.
func (c *Coordinator) Said(reply string) {
	parts := strings.Split(strings.TrimSpace(reply), "\n\n")
	c.kept.Said = strings.TrimSpace(parts[len(parts)-1])
}

// Session is the session that is the coordinator, or "".
func (c *Coordinator) Session() string { return c.kept.Session }

// SessionToResume is the session to go on with now that its tab is gone, or "" where a new one begins. A developer
// closes the tab of a coordinator that is done. A restart of Rex closes it too, and then server is another than before.
func (c *Coordinator) SessionToResume(server string) string {
	if c.kept.Server == server {
		return ""
	}

	return c.kept.Session
}

// Started is for a session that started in a tab, or goes on there. It is false for one that is not the coordinator's,
// but that this runs in its tab.
func (c *Coordinator) Started(session, block, server string) bool {
	if !c.kept.Opening && !c.Is(session) {
		return false
	}

	c.kept.Session, c.kept.Server, c.kept.Opening = session, server, false
	if block != "" { // which Rex does not say where it goes on with the session by itself, in the same tab
		c.kept.Block = block
	}

	c.kept.Long = 0 // each start tells anew of notes that are too long

	return true
}

// Starting is whether its tab opened and no session started there yet. failed is why none will, or "".
func (c *Coordinator) Starting() (yes bool, failed string) {
	return c.kept.Opening && c.kept.Failed == "", c.kept.Failed
}

// Told is for words that the developer typed. question is what they answer, or "" for the end of the last reply.
func (c *Coordinator) Told(at time.Time, text, question string) {
	if question == "" {
		question = c.kept.Said
	}

	c.kept.Words = append(c.kept.Words, Word{At: at, Before: question, Text: text})
}

// UnmarshalJSON implements [json.Unmarshaler].
func (c *Coordinator) UnmarshalJSON(text []byte) error { return json.Unmarshal(text, &c.kept) }

// WarnOfLength is whether to tell the coordinator that its notes are too long, and notes that it was told. It is true
// once for each length, so that a coordinator which cannot trim them still gets to work.
func (c *Coordinator) WarnOfLength(words int) bool {
	if words <= MostWords {
		c.kept.Long = 0
		return false
	}

	grown := words > c.kept.Long
	c.kept.Long = max(words, c.kept.Long)

	return grown
}

// kept is what the disk holds of a [Coordinator].
type kept struct {
	Session string `json:"session,omitempty"`
	Block   string `json:"block,omitempty"`
	// Server is the server of Rex that the tab is in. A restart of Rex starts another.
	Server string `json:"server,omitempty"`
	// Opening is whether the next session that starts is the coordinator's, since its tab opens or its last one gave
	// way to another. Failed is why none started in the tab.
	Opening bool   `json:"opening,omitempty"`
	Failed  string `json:"failed,omitempty"`

	// Said is the last paragraph of the last reply.
	Said  string `json:"said,omitempty"`
	Words []Word `json:"words,omitempty"`
	// Handed is when the Words were last handed over, and Notes what the notes held then.
	Handed time.Time `json:"handed,omitzero"`
	Notes  string    `json:"notes,omitempty"`
	// Long is how long the notes were as kiln last said that they are too long, or 0.
	Long int `json:"long,omitempty"`
}
