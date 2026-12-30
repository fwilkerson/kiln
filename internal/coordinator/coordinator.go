// Package coordinator holds the rules of a coordinator, the session with which the developer decides what to build. It
// says whether a session goes on or a new one begins, and what of its talk with the developer its notes may still lack.
//
//	c.Replied("Tuesdays?", notes)        // the coordinator said this
//	c.Told("yes", "")                    // the developer typed this
//	words := c.HandOver(notes)           // both, as the notes may lack them
//	c.Replied("I could not edit", notes) // the notes are as they were, so the next HandOver returns the same again
//
// kiln judges none of these words. Which question one answers, and whether it is a decision that belongs in the notes,
// the session says.
package coordinator

import (
	"encoding/json"
	"slices"
	"strings"
)

// MostWords is how many words the notes may have before kiln has the coordinator trim them.
const MostWords = 700

// Coordinator is the coordinator of a project, and what it and the developer said to each other. The zero value is one
// that never began.
type Coordinator struct{ kept kept }

// Word is something that the developer typed, or that the coordinator said to them.
type Word struct {
	// Coordinator is whether the coordinator said it.
	Coordinator bool   `json:"coordinator,omitempty"`
	Text        string `json:"text"`
}

// Began is whether the project ever had a coordinator.
func (c *Coordinator) Began() bool { return c.kept.Began }

// Block is its tab, or "" where it has none that kiln knows of.
func (c *Coordinator) Block() string { return c.kept.Block }

// Closed is for a session that the developer ended. The next one begins anew.
func (c *Coordinator) Closed() { c.kept.Session, c.kept.Block = "", "" }

// Died is for a tab in which Claude Code broke off by itself, or never started. why says what kept it from starting.
// The conversation goes on in the next tab, unless it is lost, or could not go on twice in a row.
func (c *Coordinator) Died(block, why string, lost bool) {
	if c.kept.Block != "" && c.kept.Block != block {
		return // another tab took its place
	}

	c.kept.Block, c.kept.Server = "", ""
	if !c.kept.Opening {
		return // it had started, so what is lost is an earlier one, of which the tab still tells
	}

	c.kept.Failed = why
	c.kept.Failures++

	if lost || c.kept.Failures > 1 {
		c.kept.Session = ""
	}
}

// GivesBack is for a tab that [Coordinator.TakesOver] noted, once the session there ended and the shell is the
// developer's again. Unless they ended the session themselves, the conversation goes on the next time.
func (c *Coordinator) GivesBack(block string) {
	if c.kept.Block == block {
		c.kept.Block, c.kept.Server = "", ""
	}
}

// HandOver returns what the coordinator and the developer said to each other that the notes may still lack, up to the
// developer's last words. What the coordinator said after those comes once the developer has typed again. Each HandOver
// returns the same words again, until the notes have changed by the first reply after one. notes is what the notes hold
// now.
func (c *Coordinator) HandOver(notes string) []Word {
	c.kept.HandedOver, c.kept.Notes = 0, notes

	for i, w := range c.kept.Words {
		if !w.Coordinator {
			c.kept.HandedOver = i + 1
		}
	}

	return slices.Clone(c.kept.Words[:c.kept.HandedOver])
}

// Is is whether a session is the coordinator's own. One that it runs in its tab gives kiln its events too.
func (c *Coordinator) Is(session string) bool { return session != "" && session == c.kept.Session }

// Left is for a session that gives its place to another in the same process, as with /clear.
func (c *Coordinator) Left() { c.kept.Opening = true }

// Leftover is the tab that kiln opened for it and may close, once the session there is gone. It is "" for a tab of the
// developer's.
func (c *Coordinator) Leftover() string {
	if c.kept.Theirs {
		return ""
	}

	return c.kept.Block
}

// MarshalJSON implements [json.Marshaler].
func (c *Coordinator) MarshalJSON() ([]byte, error) { return json.Marshal(c.kept) }

// Opened is for a tab that opened in a server of Rex. Claude Code may have failed there already.
func (c *Coordinator) Opened(block, server string) {
	if c.kept.Failed == "" {
		c.kept.Block, c.kept.Server = block, server
	}
}

// Opens is for a tab that is about to open, with a session to go on with or "".
func (c *Coordinator) Opens(session string) {
	c.kept.Session, c.kept.Block, c.kept.Server, c.kept.Failed = session, "", "", ""
	c.kept.Opening, c.kept.Theirs = true, false
}

// Replied is for a turn that ended with a reply. Where it is the first turn after a HandOver, and the notes are others
// now, it wrote down what it was handed. Any other change of the notes tells nothing of that, and neither does a turn
// whose edit was refused or that broke off.
func (c *Coordinator) Replied(reply, notes string) {
	if notes != c.kept.Notes {
		c.kept.Words = slices.Delete(c.kept.Words, 0, c.kept.HandedOver)
	}

	c.kept.HandedOver, c.kept.Notes = 0, ""

	c.said(reply)
}

// Session is the session that is the coordinator, or "".
func (c *Coordinator) Session() string { return c.kept.Session }

// SessionToResume is the session to go on with now that none runs, or "" where a new one begins. A developer closes the
// tab of a coordinator that is done. A restart of Rex ends it too, and then server is another than before. Where the
// tab is still open, something else ended the session.
func (c *Coordinator) SessionToResume(server string, open bool) string {
	if c.kept.Server == server && !open {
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

	c.kept.Session, c.kept.Block, c.kept.Server = session, block, server
	c.kept.Opening, c.kept.Failures, c.kept.Began = false, 0, true
	c.kept.Long = 0 // each start tells anew of notes that are too long

	return true
}

// Starting is whether its tab opened and no session started there yet. failed is why none will, or "".
func (c *Coordinator) Starting() (yes bool, failed string) {
	return c.kept.Opening && c.kept.Failed == "", c.kept.Failed
}

// TakesOver is [Coordinator.Opened] for a tab of the developer's, in whose shell the session is about to start.
func (c *Coordinator) TakesOver(block, server string) {
	c.Opened(block, server)
	c.kept.Theirs = true
}

// Told is for words that the developer typed. question is what they were asked in a form, or "" for a message.
func (c *Coordinator) Told(text, question string) {
	c.said(question)
	c.kept.Words = append(c.kept.Words, Word{Text: text})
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
	// Began is whether a session ever started. It stays so.
	Began   bool   `json:"began,omitempty"`
	Session string `json:"session,omitempty"`
	Block   string `json:"block,omitempty"`
	// Server is the server of Rex that the tab is in. A restart of Rex starts another.
	Server string `json:"server,omitempty"`
	// Theirs is whether the tab is the developer's, who typed the command at a shell there.
	Theirs bool `json:"theirs,omitempty"`
	// Opening is whether the next session that starts is the coordinator's, since its tab opens or its last one gave
	// way to another. Failed is why none started in the tab.
	Opening bool   `json:"opening,omitempty"`
	Failed  string `json:"failed,omitempty"`
	// Failures is how often in a row none did.
	Failures int `json:"failures,omitempty"`

	// Words are what the two said, in order.
	Words []Word `json:"words,omitempty"`
	// HandedOver is how many of the Words the last HandOver returned, and Notes what the notes held then. Both are
	// empty once that turn ended.
	HandedOver int    `json:"handedOver,omitempty"`
	Notes      string `json:"notes,omitempty"`
	// Long is how long the notes were as kiln last said that they are too long, or 0.
	Long int `json:"long,omitempty"`
}

// said keeps what the coordinator said to the developer, unless it is nothing.
func (c *Coordinator) said(text string) {
	if text = strings.TrimSpace(text); text != "" {
		c.kept.Words = append(c.kept.Words, Word{Coordinator: true, Text: text})
	}
}
