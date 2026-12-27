package claude

import (
	"context"
	"errors"
	"slices"
	"strings"
	"time"

	"github.com/fwilkerson/kiln/internal/rex"
)

// drawn is the most that Claude Code may take to show what a key or a paste did. A test shortens it.
var drawn = time.Second

// Press presses a key in a session's tab, such as "2" for the second answer to a question. It returns once the tab
// shows what the key did.
//
// asked is what the session asked when the developer chose the key, and saw is what [rex.Server.Screen] returned then.
// The key must not answer anything else that the session asks by now. Its status says so before its screen does, but
// does not tell two parts of a question apart. So both have to be as they were.
func Press(ctx context.Context, server *rex.Server, block, key string, asked rex.Status, saw string) error {
	p, err := program(ctx, server, block)
	if err != nil {
		return err
	}

	screen, err := server.Screen(ctx, block)
	if err != nil {
		return err
	}

	shown := Question(saw)
	if p.State != rex.Blocked || !p.Same(asked) || shown == "" || Question(screen) != shown {
		return errors.New("the session no longer asks what the board showed, so the key was not sent")
	}

	if err := rex.Key(ctx, block, key); err != nil {
		return err
	}

	moves(ctx, server, block, shown)
	return nil
}

// Say sends words to a session's tab. A return may also allow a command, submit the answers to a question or pick from
// a menu. So Say presses it only once the screen shows that it sends the words. A session that asks a question takes
// them for the answer.
func Say(ctx context.Context, server *rex.Server, block, words string) error {
	if strings.TrimSpace(words) == "" {
		return errors.New("there are no words to send") // return alone would pick a choice
	}

	if pressed, err := step(ctx, server, block, words); err != nil || pressed {
		return err
	}

	was, ok, err := takes(ctx, server, block)
	if err != nil {
		return err
	}

	if !ok {
		return errors.New("the session shows something that takes no words, such as a permission to give: " +
			"see to that first. The last step of a question takes only these: " + submits)
	}

	if was.cut {
		return errors.New("the session's input holds a long text already: send or clear that in its tab first")
	}

	if was.input && strings.HasPrefix(strings.TrimSpace(words), "!") {
		return errors.New("Claude Code would run words that start with ! as a command: do that in its tab")
	}

	left := words
	if was.input {
		left = unsaid(words, was.text)
	}

	if left != "" {
		if err := rex.Paste(ctx, block, left); err != nil {
			return err
		}

		// Claude Code takes a return that arrives with the text for a line break in it.
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}

	for start := time.Now(); time.Since(start) < drawn; time.Sleep(50 * time.Millisecond) {
		now, ok, err := takes(ctx, server, block)
		if err != nil {
			return err
		}

		if ok && now.input == was.input && (left == "" || now.took(words, was)) {
			if was.input {
				return rex.Key(ctx, block, "enter")
			}

			return answer(ctx, server, block)
		}
	}

	return errors.New("the session shows something that takes no words, so return was not pressed. " +
		"Go to its tab, where your words may stand")
}

// answer presses return on a question, and returns once the tab shows what that did, or soon after.
func answer(ctx context.Context, server *rex.Server, block string) error {
	screen, err := server.Screen(ctx, block)
	if err != nil {
		return err
	}

	if err := rex.Key(ctx, block, "enter"); err != nil {
		return err
	}

	moves(ctx, server, block, Question(screen))
	return nil
}

// moves returns once a tab no longer shows a question, or soon after. The key that leads on from it has arrived by
// then, so a look that fails is no error.
func moves(ctx context.Context, server *rex.Server, block, shown string) {
	for start := time.Now(); time.Since(start) < drawn; {
		time.Sleep(50 * time.Millisecond)
		if screen, err := server.Screen(ctx, block); err != nil || Question(screen) != shown {
			return
		}
	}
}

// program returns what Claude Code says in a tab. Once it has ended there, a shell may be left, which would run what
// kiln types.
func program(ctx context.Context, server *rex.Server, block string) (rex.Program, error) {
	programs, err := server.All(ctx)
	if err != nil {
		return rex.Program{}, err
	}

	at := slices.IndexFunc(programs, func(p rex.Program) bool { return p.Block == block })
	if at < 0 {
		return rex.Program{}, rex.ErrGone
	}

	if programs[at].App != App {
		return rex.Program{}, errors.New("no Claude Code runs in that tab")
	}

	return programs[at], nil
}

// step presses what leads on from a part of a question, where words name just that. It is Next below several choices,
// or Submit answers on the last step. Whoever answered each part by words could not send the answers off otherwise.
func step(ctx context.Context, server *rex.Server, block, words string) (pressed bool, err error) {
	key := ""
	var shows func(question string) bool
	switch words = strings.TrimSpace(words); {
	case strings.EqualFold(words, submits):
		key, shows = "1", Submits
	case strings.EqualFold(words, "Next"):
		key, shows = "enter", next.MatchString
	default:
		return false, nil
	}

	p, err := program(ctx, server, block)
	if err != nil {
		return false, err
	}

	screen, err := server.Screen(ctx, block)
	if err != nil || p.State != rex.Blocked || p.Kind != rex.Question || !shows(Question(screen)) {
		return false, err
	}

	return true, Press(ctx, server, block, key, p.Status, screen)
}

// takes returns the field of a session, and whether it takes words. The status says that a session asks before the
// screen does, so the two have to agree.
func takes(ctx context.Context, server *rex.Server, block string) (f field, ok bool, err error) {
	p, err := program(ctx, server, block)
	if err != nil {
		return field{}, false, err
	}

	screen, err := server.Screen(ctx, block)
	if err != nil {
		return field{}, false, err
	}

	f, ok = fieldOf(suggested.ReplaceAllString(screen, ""))
	if p.State == rex.Blocked {
		return f, ok && p.Kind == rex.Question && !f.input, nil
	}

	return f, ok && f.input, nil
}
