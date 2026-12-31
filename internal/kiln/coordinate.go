package kiln

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/charmbracelet/x/term"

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
// where none is there, and goes on with one that a restart of Rex or of the laptop cut off. Where the developer typed
// the command at a shell in Rex, the coordinator runs right there, and Coordinate returns once it ended.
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

	// The tab in whose shell the developer typed the command. An agent's commands know their tab too. A shell in tmux
	// knows the one where tmux started, which need not show it.
	shell := ""
	if r.env.get(claude.InSession) == "" && r.env.get("TMUX") == "" &&
		term.IsTerminal(os.Stdin.Fd()) && term.IsTerminal(os.Stdout.Fd()) {
		shell = r.env.get(rex.EnvBlock)
	}

	block, did, run, err := r.openCoordinator(ctx, c, shell)
	if err != nil {
		return "", err
	}

	if run != nil {
		return "", run()
	}

	shown := r.rex.Focus(ctx, block)
	if err := r.awaitCoordinator(ctx); err != nil {
		return "", err // which says more than that its tab could not be shown
	}

	return r.coordinatorName() + did, shown
}

// HookCoordinator is [Repo.Hook] for the session of the coordinator. With each message that this one gets, from
// whomever, it also hears how jobs ended of which it has yet to hear, as [book.Book] holds them in Unheard. write puts
// that in words.
func (r *Repo) HookCoordinator(ctx context.Context, in io.Reader, out io.Writer,
	write func([]book.Event) string) error {
	e, err := claude.Hear(in)
	if err != nil {
		return fmt.Errorf("the hook's event: %w", err)
	}

	block := r.env.get("KILN_BLOCK")

	switch {
	case e.Agent:
		return nil
	case e.Kind == claude.Died:
		return r.coordinatorDied(ctx, block)
	}

	answer, err := r.hearCoordinator(ctx, e, block)
	if err != nil || e.Kind != claude.Told && e.Kind != claude.Heard {
		return errors.Join(err, answer.Write(out, e))
	}

	b, err := r.book.Read()
	if err != nil || !b.Coordinator.Is(e.Session) || len(b.Unheard) == 0 {
		return errors.Join(err, answer.Write(out, e))
	}

	return r.tellUnheard(ctx, func(unheard []book.Event) error {
		if len(unheard) > 0 {
			answer.Knows = strings.TrimSpace(answer.Knows + "\n\n" + unheardNews + "\n\n" + write(unheard))
		}

		return answer.Write(out, e)
	})
}

// What kiln tells a coordinator. What holds for each of them stands in the plugin, in agents/coordinator.md.
const (
	beginCoordinating = voice + "You coordinate this project from now on. Begin."
	goOnCoordinating  = cutOff + " Then tell the developer in a few lines how things stand."
	missedNews        = voice + "This conversation goes on after a break, in which you heard nothing of the jobs. " +
		"How any of them ended comes with your next message, and kiln status tells how the others stand by now."
	unheardNews = voice + "This is how jobs ended that you have not heard of yet."
)

// awaitCoordinator returns once the coordinator's session started. The error says why it did not, or not yet.
func (r *Repo) awaitCoordinator(ctx context.Context) error {
	for start := time.Now(); time.Since(start) < startupTime; {
		b, err := r.book.Read()
		if err != nil {
			return err
		}

		if starting, failed := b.Coordinator.Starting(); failed != "" {
			return fmt.Errorf("%w. Its tab showed:\n\n%s", didNotStart(b.Coordinator), failed)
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
// goes on. A tab where the developer typed the command stays open as the session ends, with their shell in it. A Mac
// that shuts down may end the tab a moment before Rex, so this looks again after one.
func (r *Repo) closedByHand(ctx context.Context, block string) bool {
	b, err := r.book.Read()
	if err != nil || block != b.Coordinator.Block() {
		return false
	}

	for range 2 {
		time.Sleep(r.endTime)

		if _, err := r.rex.Instance(ctx); err != nil {
			return false
		}

		if open, err := r.rex.IsOpen(ctx, block); open || err != nil {
			return false
		}
	}

	return true
}

// coordinateHere runs the coordinator in the developer's own tab until it ends. The error says why, unless the
// developer ended it.
func (r *Repo) coordinateHere(ctx context.Context, block string, session *exec.Cmd) error {
	// A signal for the session gets to kiln too, such as the one of a tab that closes. The book has to hear of the end.
	ctx = context.WithoutCancel(ctx)

	ran := session.Run()
	if exit := new(exec.ExitError); errors.As(ran, &exit) {
		ran = nil // the book tells more of how it ended
	}

	closed := r.closedByHand(ctx, block)

	var why error

	err := r.book.Update(ctx, func(b *book.Book) error {
		c := b.Coordinator
		if closed {
			c.Closed()
		}

		c.GivesBack(block)
		b.CoordinatorCost.ClosePart() // also where it was cut off, since no other may follow for long

		if _, failed := c.Starting(); failed != "" {
			why = didNotStart(c)
		} else if c.Session() != "" {
			why = errors.New("the coordinator was cut off. The next kiln coordinate goes on with the conversation")
		}

		return nil
	})

	return errors.Join(ran, err, why)
}

// coordinates is whether the coordinator runs in the tab of a program. A tab that kiln opened closes as it ends. That
// of the developer's shell stays, and there a kiln holds a lock meanwhile, which goes with it however it ends.
func (r *Repo) coordinates(b *book.Book, p rex.Program) bool {
	if p.Block != b.Coordinator.Block() || !p.Restored {
		return p.Block == b.Coordinator.Block()
	}

	held, err := r.book.Held(book.Coordinating())

	return held && err == nil
}

// coordinatorDied notes that Claude Code broke off in the coordinator's tab, or never started there. A tab that kiln
// opened closes by itself, as this process is the last thing that runs in it.
func (r *Repo) coordinatorDied(ctx context.Context, block string) error {
	said, err := r.rex.Text(ctx, block)
	if err != nil {
		return err
	}

	// The last lines alone, since the developer's shell may still show above them how an earlier session ended.
	end := plain.Tail(said, 20)

	return r.book.Update(ctx, func(b *book.Book) error {
		// An empty reason would stand for a coordinator that still starts.
		b.Coordinator.Died(block, cmp.Or(end, "nothing"), claude.LacksSession(end))
		return nil
	})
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
		server, _ = r.rex.Instance(ctx) // without it, the session goes on once more than it has to
	case claude.Ended:
		if !r.closedByHand(ctx, block) {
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

	permissions := ""
	if e.Kind == claude.Started {
		permissions = r.permissionsMessage(ctx)
	}

	started := false
	long := len(strings.Fields(notes))
	tooLong := fmt.Sprintf("%s has %d words, and at most %d keep it worth reading.", settings.Notes, long,
		coordinator.MostWords)

	err = r.book.Update(ctx, func(b *book.Book) error {
		c := b.Coordinator
		if e.Kind == claude.Started {
			if started = c.Started(e.Session, block, server); !started {
				return nil
			}

			b.CoordinatorCost.Began(e.Session, e.Forgets)

			answer.Knows = missedNews
			if e.Forgets {
				answer.Knows = askForNotes(notes, c.HandOver(notes))
			}

			if c.WarnOfLength(long) {
				answer.Knows = voice + tooLong + " Trim it as you next change it.\n\n" + answer.Knows
				answer.Shows = "kiln: " + tooLong
			}

			answer.Knows = permissions + "\n\n" + answer.Knows // first, since Claude Code may cut off a long answer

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
			b.CoordinatorCost.ClosePart()
		case claude.Left:
			c.Left()
		}

		return nil
	})

	if err == nil && started {
		err = claude.ExportTab(r.env.get(claude.EnvFile), block)
	}

	return answer, err
}

// openCoordinator returns the tab of the coordinator, and what it did to have one, in words that follow its name. shell
// is the tab in whose shell the developer typed the command, or "". Where the coordinator is to run there, the caller
// calls run, which returns once it ended. Else run is nil.
func (r *Repo) openCoordinator(ctx context.Context, c settings.Config, shell string) (
	block, did string, run func() error, err error) {
	unlock, err := r.book.Lock(ctx, book.MovingTabs()) // or two would start
	if err != nil {
		return "", "", nil, err
	}

	defer unlock()

	b, err := r.book.Read()
	if err != nil {
		return "", "", nil, err
	}

	place, err := r.place(ctx, b) // which starts Rex where it does not run
	if err != nil {
		return "", "", nil, err
	}

	server, err := r.rex.Instance(ctx)
	if err != nil {
		return "", "", nil, err
	}

	programs, err := r.rex.All(ctx)
	if err != nil {
		return "", "", nil, err
	}

	was := b.Coordinator.Block()
	at := slices.IndexFunc(programs, func(p rex.Program) bool { return p.Block == was })
	if at >= 0 && r.coordinates(b, programs[at]) { // or it is about to, once the developer trusts the folder
		return was, " is open already, in its tab", nil, nil
	}

	self, err := os.Executable()
	if err != nil {
		return "", "", nil, err
	}

	on := c.Coordinator.WithEnv()
	session := b.Coordinator.SessionToResume(server, at >= 0)
	name, prompt, did := r.coordinatorName(), beginCoordinating, " coordinates this project now, in a tab of its own"

	if session != "" {
		prompt, did = goOnCoordinating, " goes on where it was cut off, in a new tab"
	}

	// Rex brings the tab back after a restart, with only a shell in it. It closes first, as that of a job does.
	if left := b.Coordinator.Leftover(); left != "" && left != r.env.get(rex.EnvBlock) {
		if err := r.rex.Close(ctx, left); err != nil {
			return "", "", nil, err
		}
	}

	err = r.book.Update(ctx, func(b *book.Book) error {
		b.Coordinator.Opens(session)

		if shell != "" {
			b.Coordinator.TakesOver(shell, server)
		}

		return nil
	})
	if err != nil {
		return "", "", nil, err
	}

	tab := rex.Tab{Place: place, Label: name, Dir: r.Top, Command: claude.InTab(c.Session),
		Env: map[string]string{"KILN": self, "KILN_REPO": r.Top, CoordinatorEnv: "1", "KILN_TITLE": name,
			"KILN_JOB":   "", // which a shell has where Rex brought back the tab of a job
			"KILN_AGENT": "kiln:coordinator", "KILN_MODEL": on.Model, "KILN_EFFORT": on.Effort,
			"KILN_PLUGIN": filepath.Join(r.Top, pluginDir), "KILN_SESSION": session, "KILN_PROMPT": prompt,
			"KILN_SETTINGS": r.sessionSettings(r.Top, on.Allow, ""), claude.AgentEffort: on.AgentEffort}}
	if shell != "" {
		ended, err := r.book.Lock(ctx, book.Coordinating())
		if err != nil {
			return "", "", nil, err
		}

		return shell, "", func() error {
			defer ended()

			return r.coordinateHere(ctx, shell, tab.CommandHere(r.env))
		}, nil
	}

	ctx = context.WithoutCancel(ctx) // once Rex has opened the tab, the book has to say so

	made, block, err := r.openTab(ctx, b, tab)
	if err != nil {
		return "", "", nil, err
	}

	return block, did, nil, r.book.Update(ctx, func(b *book.Book) error {
		b.Place = made
		b.Coordinator.Opened(block, server)

		return nil
	})
}

// permissionsMessage tells the coordinator what main's kiln.json lets it do unasked. An empty list gets a message too,
// since a conversation that goes on may hold an earlier one. Auto mode goes by the list that the session started with,
// so the message tells of that one too where the two differ.
func (r *Repo) permissionsMessage(ctx context.Context) string {
	c, err := settings.ReadConfig(ctx, r.git)
	if err != nil {
		return voice + "kiln cannot read what the developer lets you do unasked, so ask them. " + err.Error()
	}

	allow, atStart := c.Coordinator.Allow, claude.Allowed(r.env.get("KILN_SETTINGS"))

	text := voice + "The developer has listed nothing in " + settings.File + " that you may do unasked."
	if len(allow) > 0 {
		text = voice + "The developer lets you do this unasked, by \"coordinator\" in " + settings.File + ":" +
			bullets(allow)
	}

	if slices.Equal(allow, atStart) {
		return text
	}

	text += "\n\nAuto mode in this session "
	if len(atStart) == 0 {
		text += "knows of no such list, since there was none as the session started."
	} else {
		text += "still goes by the list as it was when the session started:" + bullets(atStart) + "\n"
	}

	return text + "\nTell the developer, unless they know. Once they end this session, the next kiln coordinate " +
		"starts one where auto mode goes by the list of today."
}

// askForNotes is the message that asks the coordinator for its one edit of the notes. words is what the coordinator and
// the developer said to each other, which the message quotes.
func askForNotes(notes string, words []coordinator.Word) string {
	text := voice + "It is time to bring " + settings.Notes + " up to date, as you were told to. "
	if notes == "" {
		text = voice + "This project has no " + settings.Notes + " yet. It is time to write it, as you were told to. "
	}

	if len(words) == 0 {
		return text + "The developer typed nothing since the last time, but an entry may be out of date all the same."
	}

	text += "Below stands what you and the developer said to each other since the last time that led to a change of " +
		"that file, in order. An answer may be to something that you said long before it. If it is cut off, read the " +
		"rest in the file that is named with it, to its end."

	for _, w := range words {
		who := "The developer"
		if w.Coordinator {
			who = "You"
		}

		text += "\n\n---\n" + who + ": " + w.Text
	}

	return text
}

// bullets is a list in Markdown, to follow the line that introduces it.
func bullets(items []string) string { return "\n\n- " + strings.Join(items, "\n- ") }

// didNotStart is the error for a coordinator that never started.
func didNotStart(c *coordinator.Coordinator) error {
	next := "begins a new one"
	if c.Session() != "" {
		next = "tries once more to go on with the same conversation, and then a new one begins"
	}

	return fmt.Errorf("the coordinator did not start. The next kiln coordinate %s", next)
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

		c.Told(words, question)
	}
}
