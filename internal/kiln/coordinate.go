package kiln

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/coordinator"
	"github.com/fwilkerson/kiln/internal/plain"
	"github.com/fwilkerson/kiln/internal/rex"
	"github.com/fwilkerson/kiln/internal/settings"
)

// CoordinatorEnv is the variable that is set in the session of a coordinator. kiln's plugin goes by it.
const CoordinatorEnv = "KILN_COORDINATOR"

// Coordinate takes the developer to the project's coordinator, and says in a line what it did for that. It starts one
// where none is there, and goes on with one that a restart of Rex or of the laptop cut off.
func (r *Repo) Coordinate(ctx context.Context) (did string, err error) {
	c, err := settings.ReadConfig(ctx, r.git)
	if err != nil {
		return "", err
	}

	// The session loads the plugin from the main checkout, where the kiln that wrote it may be older.
	if _, err := os.Stat(filepath.Join(r.Top, pluginDir, "agents/coordinator.md")); err != nil {
		return "", fmt.Errorf("the plugin in %s knows no coordinator. Run kiln init, and commit it on main: %s",
			pluginDir, r.ToCommit(pluginDir))
	}

	block, did, err := r.openCoordinator(ctx, c)
	if err != nil {
		return "", err
	}

	shown := rex.Focus(ctx, block)
	if err := r.awaitCoordinator(ctx); err != nil {
		return "", err // which says more than that its tab could not be shown
	}

	return r.coordinatorName() + did, shown
}

// HookCoordinator is [Repo.Hook] for the session of the coordinator.
func (r *Repo) HookCoordinator(ctx context.Context, in io.Reader, out io.Writer) error {
	e, err := claude.Hear(in)
	if err != nil {
		return fmt.Errorf("the hook's event: %w", err)
	}

	block := os.Getenv("KILN_BLOCK")

	switch {
	case e.Agent:
		return nil
	case e.Kind == claude.Died:
		return r.coordinatorDied(ctx, block)
	case e.Kind == claude.Started:
		if err := claude.ExportTab(os.Getenv(claude.EnvFile), block); err != nil {
			return err
		}
	}

	answer, err := r.hearCoordinator(ctx, e, block)

	return errors.Join(err, answer.Write(out))
}

// endTime is how long a program and the server of Rex may end one after the other.
var endTime = 500 * time.Millisecond

// What kiln tells a coordinator. What holds for each of them stands in the plugin, in agents/coordinator.md.
const (
	beginCoordinating = voice + "You coordinate this project from now on. Begin."
	goOnCoordinating  = cutOff + " Then tell the developer in a few lines how things stand."
	missedNews        = voice + "This conversation goes on after a break, in which you heard nothing of the jobs. " +
		"kiln status tells how they stand by now."
)

// awaitClaudeInTab is whether the coordinator's tab is there, and whether Claude Code runs in it. It gives Claude Code
// a few seconds to start, since Rex opens the tab first after a restart.
func (r *Repo) awaitClaudeInTab(ctx context.Context, c *coordinator.Coordinator) (there, runs bool, err error) {
	if c.Block() == "" {
		return false, false, nil
	}

	for start := time.Now(); ; {
		programs, err := r.rex.All(ctx)
		if err != nil {
			return false, false, err
		}

		at := slices.IndexFunc(programs, func(p rex.Program) bool { return p.Block == c.Block() })
		if at < 0 {
			return false, false, nil
		}

		if programs[at].App == claude.App {
			return true, true, nil
		}

		if time.Since(start) >= steady {
			return true, false, nil
		}

		select {
		case <-ctx.Done():
			return false, false, ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

// awaitCoordinator returns once the coordinator's session started. The error says why it did not, or not yet.
func (r *Repo) awaitCoordinator(ctx context.Context) error {
	for start := time.Now(); time.Since(start) < startupTime; {
		b, err := r.book.Read()
		if err != nil {
			return err
		}

		if starting, failed := b.Coordinator.Starting(); failed != "" {
			next := "begins a new one"
			if b.Coordinator.Session() != "" {
				next = "tries once more to go on with the same conversation, and then a new one begins"
			}

			return fmt.Errorf("%s\n\nThe next kiln coordinate %s", failed, next)
		} else if !starting {
			return nil
		}

		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}

	return errors.New("the coordinator has not started yet. See in its tab what Claude Code asks, such as whether " +
		"you trust this folder")
}

// closedByHand is whether a person closed the coordinator's tab, as its session ends. Then the tab is gone, and Rex
// goes on. A Mac that shuts down may end the tab a moment before Rex, so this looks again after one.
func (r *Repo) closedByHand(ctx context.Context) bool {
	b, err := r.book.Read()
	if err != nil {
		return false
	}

	for range 2 {
		time.Sleep(endTime)

		if _, err := rex.Instance(ctx); err != nil {
			return false
		}

		if there, err := rex.Exists(ctx, b.Coordinator.Block()); there || err != nil {
			return false
		}
	}

	return true
}

// coordinatorDied closes the tab of a coordinator where Claude Code broke off, or never started.
func (r *Repo) coordinatorDied(ctx context.Context, block string) error {
	said, err := rex.Text(ctx, block)
	if err != nil {
		return err
	}

	why := "the coordinator did not start. Its tab showed:\n\n" + plain.Tail(said, 20)

	err = r.book.Update(ctx, func(b *book.Book) error {
		b.Coordinator.Died(block, why, claude.LacksSession(said))
		return nil
	})
	if err != nil {
		return err
	}

	return rex.Close(ctx, block) // this process runs in it, so nothing may follow
}

// coordinatorName is what the coordinator's session is called. Those of other projects find it by that.
func (r *Repo) coordinatorName() string {
	const end = "-c"

	name := []rune(r.name())

	return string(name[:min(len(name), claude.MaxName-len(end))]) + end
}

// hearCoordinator notes an event of the coordinator's session, and returns what the session or the developer is to
// hear.
func (r *Repo) hearCoordinator(ctx context.Context, e claude.Event, block string) (claude.Answer, error) {
	server := ""

	switch e.Kind {
	case claude.Started:
		server, _ = rex.Instance(ctx) // without it, the session goes on once more than it has to
	case claude.Ended:
		if !r.closedByHand(ctx) {
			return claude.Answer{}, nil // the next kiln coordinate goes on with it
		}
	case claude.Told, claude.Stopped, claude.Closed, claude.Left:
	default:
		return claude.Answer{}, nil
	}

	text, err := os.ReadFile(filepath.Join(r.Top, settings.Notes))
	if err != nil && !errors.Is(err, fs.ErrNotExist) { // a project may have none yet
		return claude.Answer{}, err
	}

	notes := string(text)

	var answer claude.Answer

	long := len(strings.Fields(notes))
	tooLong := fmt.Sprintf("%s has %d words, and at most %d keep it worth reading.", settings.Notes, long,
		coordinator.MostWords)

	err = r.book.Update(ctx, func(b *book.Book) error {
		c := b.Coordinator
		if e.Kind == claude.Started {
			if !c.Started(e.Session, block, server) {
				return nil
			}

			answer.Knows = missedNews
			if e.Forgets {
				answer.Knows = askForNotes(notes, c.HandOver(time.Now(), notes))
			}

			if c.WarnOfLength(long) {
				answer.Knows = voice + tooLong + " Trim it as you next change it.\n\n" + answer.Knows
				answer.Shows = "kiln: " + tooLong
			}

			return nil
		}

		if !c.Is(e.Session) {
			return nil
		}

		switch e.Kind {
		case claude.Told:
			noteTyped(c, e)
		case claude.Stopped:
			c.Replied(e.Said, notes)

			if c.WarnOfLength(long) {
				answer.Next, answer.Shows = voice+tooLong+" Trim it now.", "kiln: "+tooLong
			}
		case claude.Closed, claude.Ended:
			c.Closed()
		case claude.Left:
			c.Left()
		}

		return nil
	})

	return answer, err
}

// openCoordinator returns the tab of the coordinator, and what it did to have one, in words that follow its name.
func (r *Repo) openCoordinator(ctx context.Context, c settings.Config) (block, did string, err error) {
	unlock, err := r.book.Lock(ctx, book.MovingTabs()) // or two would start
	if err != nil {
		return "", "", err
	}

	defer unlock()

	b, err := r.book.Read()
	if err != nil {
		return "", "", err
	}

	place, err := r.place(ctx, b) // which starts Rex where it does not run
	if err != nil {
		return "", "", err
	}

	server, err := rex.Instance(ctx)
	if err != nil {
		return "", "", err
	}

	if b.Coordinator.StartsIn(server) {
		if here, err := rex.Exists(ctx, b.Coordinator.Block()); err != nil {
			return "", "", err
		} else if here {
			return b.Coordinator.Block(), " is about to start, in its tab", nil
		}
	}

	session := b.Coordinator.SessionToResume(server)

	switch there, runs, err := r.awaitClaudeInTab(ctx, b.Coordinator); {
	case err != nil:
		return "", "", err
	case runs:
		return b.Coordinator.Block(), " is open already, in its tab", nil
	case there:
		session = b.Coordinator.Session() // Rex may have put a shell in place of it
	}

	self, err := os.Executable()
	if err != nil {
		return "", "", err
	}

	on := c.Coordinator.WithEnv()
	name, prompt, did := r.coordinatorName(), beginCoordinating, " coordinates this project now, in a tab of its own"

	if session != "" {
		prompt, did = goOnCoordinating, " goes on where it was cut off, in a new tab"
	}

	err = r.book.Update(ctx, func(b *book.Book) error { b.Coordinator.Opens(session); return nil })
	if err != nil {
		return "", "", err
	}

	// Rex may go on with the session by itself after a restart. It then keeps these variables, and most flags.
	tab := rex.Tab{Place: place, Label: name, Dir: r.Top, Command: claude.InTab(c.Session),
		Env: map[string]string{"KILN": self, "KILN_REPO": r.Top, CoordinatorEnv: "1", "KILN_TITLE": name,
			"KILN_AGENT": "kiln:coordinator", "KILN_MODEL": on.Model, "KILN_EFFORT": on.Effort,
			"KILN_PLUGIN": filepath.Join(r.Top, pluginDir), "KILN_SESSION": session, "KILN_PROMPT": prompt,
			claude.AgentEffort: on.AgentEffort}}
	ctx = context.WithoutCancel(ctx) // once Rex has opened the tab, the book has to say so

	made, block, err := r.openTab(ctx, b, tab)
	if err != nil {
		return "", "", err
	}

	return block, did, r.book.Update(ctx, func(b *book.Book) error {
		b.Place = made
		b.Coordinator.Opened(block, server)

		return nil
	})
}

// askForNotes is the message that asks the coordinator for its one edit of the notes. It holds what the developer
// typed.
func askForNotes(notes string, words []coordinator.Word) string {
	text := voice + "It is time to bring " + settings.Notes + " up to date, as you were told to. "
	if notes == "" {
		text = voice + "This project has no " + settings.Notes + " yet. It is time to write it, as you were told to. "
	}

	if len(words) == 0 {
		return text + "The developer typed nothing since the last time, but an entry may be out of date all the same."
	}

	text += "Below stands all that the developer typed since the last time that led to a change of that file, each " +
		"with what it answers. If it is cut off, read the rest in the file that is named with it, to its end."
	for _, w := range words {
		text += "\n\n---\n"
		if w.Before != "" {
			text += "You had said: " + w.Before + "\n"
		}

		text += "The developer: " + w.Text
	}

	return text
}

// noteTyped notes what the developer typed, and leaves out what kiln or another session did.
func noteTyped(c *coordinator.Coordinator, e claude.Event) {
	if e.Relayed {
		return
	}

	for i, words := range e.Words {
		if strings.TrimSpace(words) == "" || fromKiln([]string{words}) {
			continue
		}

		question := ""
		if i < len(e.Questions) {
			question = e.Questions[i]
		}

		c.Told(time.Now(), words, question)
	}
}
