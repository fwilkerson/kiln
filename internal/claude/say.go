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
	p, screen, err := look(ctx, server, block)
	if err != nil {
		return err
	}

	if p.State != rex.Blocked || !p.Same(asked) || Question(saw) == "" || !SameQuestion(screen, saw) {
		return errors.New("the session no longer asks what the board showed, so the key was not sent")
	}

	if err := rex.Key(ctx, block, key); err != nil {
		return err
	}

	moves(ctx, server, block, saw)
	return nil
}

// Reply is [Say] for words that the developer wrote while they read the session's screen. asked and saw are as [Press]
// takes them. The words must not answer a question that the developer did not see. saw is "" where something that they
// sent has led on from what they saw, as to the next part of a question. Then only the status can tell.
func Reply(ctx context.Context, server *rex.Server, block, words string, asked rex.Status, saw string) error {
	return say(ctx, server, block, words, func(p rex.Program, screen string) bool {
		return p.Same(asked) && (saw == "" || Question(saw) != "" && SameQuestion(screen, saw))
	})
}

// Say sends words to a session's tab. A return may also allow a command, submit the answers to a question or pick from
// a menu. So Say presses it only once the screen shows that it sends the words. A session that asks a question takes
// them for the answer.
func Say(ctx context.Context, server *rex.Server, block, words string) error {
	return say(ctx, server, block, words, func(rex.Program, string) bool { return true })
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

	moves(ctx, server, block, screen)
	return nil
}

// look returns what Claude Code says in a tab, and what the tab shows then.
func look(ctx context.Context, server *rex.Server, block string) (rex.Program, string, error) {
	p, err := program(ctx, server, block)
	if err != nil {
		return rex.Program{}, "", err
	}

	screen, err := server.Screen(ctx, block)
	return p, screen, err
}

// moves returns once a tab no longer asks what a screen of it showed, or soon after. The key that leads on from it has
// arrived by then, so a look that fails is no error.
func moves(ctx context.Context, server *rex.Server, block, shown string) {
	for start := time.Now(); time.Since(start) < drawn; {
		time.Sleep(50 * time.Millisecond)
		if screen, err := server.Screen(ctx, block); err != nil || !SameQuestion(screen, shown) {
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

// say is [Say], unless the session asks a question that the developer did not see.
func say(ctx context.Context, server *rex.Server, block, words string,
	seen func(p rex.Program, screen string) bool) error {
	if strings.TrimSpace(words) == "" {
		return errors.New("there are no words to send") // return alone would pick a choice
	}

	p, screen, err := look(ctx, server, block)
	if err != nil {
		return err
	}

	if p.State == rex.Blocked && p.Kind == rex.Question && !seen(p, screen) {
		return errors.New("the session asks something now that was not on the screen as you wrote: read that first")
	}

	if key := step(p, screen, words); key != "" {
		return Press(ctx, server, block, key, p.Status, screen)
	}

	was, ok := takes(p, screen)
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
		p, screen, err := look(ctx, server, block)
		if err != nil {
			return err
		}

		if now, ok := takes(p, screen); ok && now.input == was.input && (left == "" || now.took(words, was)) {
			if was.input {
				return rex.Key(ctx, block, "enter")
			}

			return answer(ctx, server, block)
		}
	}

	return errors.New("the session shows something that takes no words, so return was not pressed. " +
		"Go to its tab, where your words may stand")
}

// step is the key that leads on from a part of a question, where words name just that, or "". It is that of Next below
// several choices, or of Submit answers on the last step. Whoever answered each part by words could not send the
// answers off otherwise.
func step(p rex.Program, screen, words string) string {
	words = strings.TrimSpace(words)
	switch asked := Question(screen); {
	case p.State != rex.Blocked || p.Kind != rex.Question:
		return ""
	case strings.EqualFold(words, submits) && Submits(asked):
		return "1"
	case strings.EqualFold(words, "Next") && next.MatchString(asked):
		return "enter"
	}

	return ""
}

// takes returns the field of a session, and whether it takes words. The status says that a session asks before the
// screen does, so the two have to agree.
func takes(p rex.Program, screen string) (f field, ok bool) {
	f, ok = fieldOf(suggested.ReplaceAllString(screen, ""))
	if p.State == rex.Blocked {
		return f, ok && p.Kind == rex.Question && !f.input
	}

	return f, ok && f.input
}
