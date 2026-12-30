package claude

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/fwilkerson/kiln/internal/rex"
)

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

	if p.State != rex.Blocked || !p.Same(asked) || question(saw) == "" || !SameQuestion(screen, saw) {
		return errors.New("the session no longer asks what the board showed, so the key was not sent")
	}

	if err := server.Key(ctx, block, key); err != nil {
		return err
	}

	awaitChange(ctx, server, block, saw)

	return nil
}

// Reply is [Say] for words that the developer wrote while they read the session's screen. asked and saw are as [Press]
// takes them. The words must not answer a question that the developer did not see. saw is "" where something that they
// sent has led on from what they saw, as to the next part of a question. Then only the status can tell.
func Reply(ctx context.Context, server *rex.Server, block, words string, asked rex.Status, saw string) error {
	answered, err := say(ctx, server, block, words, func(p rex.Program, screen string) bool {
		return p.Same(asked) && (saw == "" || question(saw) != "" && SameQuestion(screen, saw))
	})
	if err == nil && answered != "" {
		awaitChange(ctx, server, block, answered)
	}

	return err
}

// Say sends words to a session's tab. A return may also allow a command, submit the answers to a question or pick from
// a menu. So Say presses it only once the screen shows that it sends the words.
//
// A session that asks a question takes them for the answer. Whoever calls Say sees no screen, so it takes every step
// that needs no words, up to sending the answers off. asks is the [Part] that is open after that, or "".
func Say(ctx context.Context, server *rex.Server, block, words string) (asks string, err error) {
	answered, err := say(ctx, server, block, words, func(rex.Program, string) bool { return true })
	for err == nil && answered != "" {
		var step string

		step, err = nextStep(ctx, server, block, answered)
		if err == nil && !needsNoWords(step) {
			return Part(step), nil
		}

		if err == nil {
			err = server.Key(ctx, block, "enter")
		}

		if err != nil {
			// Not wrapped, since a caller may send words again where the tab is gone, and these have arrived.
			return "", fmt.Errorf("the session got the words, but may still ask something: %v", err)
		}

		answered = step
	}

	return "", err
}

// TakesWords is whether [Say] may get words to a session, by what that says of itself. One that asks for a permission
// takes none.
func TakesWords(s rex.Status) bool { return s.State != rex.Blocked || s.Kind == rex.Question }

// maxDraw is the most that Claude Code may take to show what a key or a paste did. A test shortens it.
var maxDraw = time.Second

// awaitChange returns once a tab no longer asks what a screen of it showed, or soon after. The key that leads on from
// it has arrived by then, so a look that fails is no error.
func awaitChange(ctx context.Context, server *rex.Server, block, shown string) {
	for start := time.Now(); time.Since(start) < maxDraw; {
		time.Sleep(50 * time.Millisecond)

		if screen, err := server.Screen(ctx, block); err != nil || !SameQuestion(screen, shown) {
			return
		}
	}
}

// look returns what Claude Code says in a tab, and what the tab shows then.
func look(ctx context.Context, server *rex.Server, block string) (rex.Program, string, error) {
	programs, err := server.All(ctx)
	if err != nil {
		return rex.Program{}, "", err
	}

	at := slices.IndexFunc(programs, func(p rex.Program) bool { return p.Block == block })
	if at < 0 {
		return rex.Program{}, "", rex.ErrGone
	}

	// Once Claude Code has ended, a shell may be left, which would run what kiln types.
	if programs[at].App != App {
		return rex.Program{}, "", errors.New("no Claude Code runs in that tab")
	}

	screen, err := server.Screen(ctx, block)

	return programs[at], screen, err
}

// nextStep waits until a session has gone on from a step of a question, and returns the screen of the next one, or ""
// where it asks no more. Its status and its screen change at different times, so only the two together tell.
func nextStep(ctx context.Context, server *rex.Server, block, from string) (screen string, err error) {
	for start := time.Now(); time.Since(start) < 5*maxDraw; time.Sleep(50 * time.Millisecond) {
		var p rex.Program

		p, screen, err = look(ctx, server, block)
		if err != nil || SameQuestion(screen, from) {
			continue
		}

		if p.State != rex.Blocked || p.Kind != rex.Question {
			return "", nil
		}

		if question(screen) != "" {
			return screen, nil
		}
	}

	return "", cmp.Or(err, errors.New("its tab does not show what came of them"))
}

// openField returns the field of a session, and whether it takes words. The status says that a session asks before the
// screen does, so the two have to agree.
func openField(p rex.Program, screen string) (f field, ok bool) {
	f, ok = fieldOf(suggested.ReplaceAllString(screen, ""))
	if p.State == rex.Blocked {
		return f, ok && TakesWords(p.Status) && !f.input
	}

	return f, ok && f.input
}

// say sends words as [Say] does, unless the session asks a question that the developer did not see. answered is the
// screen on which a return gave them for an answer, or "" where they went to the input.
func say(ctx context.Context, server *rex.Server, block, words string,
	seen func(p rex.Program, screen string) bool) (answered string, err error) {
	if strings.TrimSpace(words) == "" {
		return "", errors.New("there are no words to send") // return alone would pick a choice
	}

	p, screen, err := look(ctx, server, block)
	if err != nil {
		return "", err
	}

	if p.State == rex.Blocked && p.Kind == rex.Question && !seen(p, screen) {
		return "", errors.New("it asks something now that was not on the screen yet: read that first")
	}

	if p.State == rex.Blocked && Submits(question(screen)) {
		return "", errors.New("the session takes no words now: " + sendsOff)
	}

	was, ok := openField(p, screen)
	if !ok {
		return "", errors.New("the session shows something that takes no words, such as a permission to give: " +
			"see to that first")
	}

	if was.cut {
		return "", errors.New("the session's input holds a long text already: send or clear that in its tab first")
	}

	if was.input && strings.HasPrefix(strings.TrimSpace(words), "!") {
		return "", errors.New("Claude Code would run words that start with ! as a command: do that in its tab")
	}

	left := words
	if was.input {
		left = unsaid(words, was.text)
	}

	if left != "" {
		if err := server.Paste(ctx, block, left); err != nil {
			return "", err
		}

		// Claude Code takes a return that arrives with the text for a line break in it.
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}

	for start := time.Now(); time.Since(start) < maxDraw; time.Sleep(50 * time.Millisecond) {
		p, screen, err := look(ctx, server, block)
		if err != nil {
			return "", err
		}

		if now, ok := openField(p, screen); ok && now.input == was.input && (left == "" || now.took(words, was)) {
			if err := server.Key(ctx, block, "enter"); err != nil || was.input {
				return "", err
			}

			return screen, nil
		}
	}

	return "", errors.New("the session shows something that takes no words, so return was not pressed. " +
		"Go to its tab, where your words may stand")
}
