package kiln

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"html"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/fwilkerson/kiln/internal/plain"
)

// tickEvery is how many seconds lie between two runs of kiln tick.
const tickEvery = 300

// launchTime is how long launchd may take to begin a tick, or to end the one under way. It kills one after 20 seconds.
var launchTime = 30 * time.Second

// agentFile runs kiln by a variable, since shells differ in how they quote a path and in what they call an argument.
const agentFile = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>%s</string>
	<key>ProgramArguments</key>
	<array><string>%s</string><string>-lc</string><string>exec "$KILN" tick</string></array>
	<key>EnvironmentVariables</key><dict><key>KILN</key><string>%s</string></dict>
	<key>WorkingDirectory</key><string>%s</string>
	<key>StartInterval</key><integer>%d</integer>
	<key>RunAtLoad</key><true/>
	<key>StandardOutPath</key><string>%s</string>
	<key>StandardErrorPath</key><string>%s</string>
</dict>
</plist>
`

// Off keeps a monitor from looking by itself until [Repo.On]. With no name, none looks, and launchd no longer runs kiln
// tick, also where kiln cannot change its book. [Repo.Run] still has a monitor look.
func (r *Repo) Off(ctx context.Context, monitor string) error {
	if err := os.MkdirAll(r.dir, 0o755); err != nil { // which Find leaves to be made
		return err
	}

	unlock, err := lock(ctx, r.path("launchd.lock"))
	if err == nil {
		defer unlock()
	}

	if monitor == "" {
		none := func(b *book) error { clear(b.On); return nil }
		return errors.Join(err, r.update(ctx, none), r.unschedule(ctx))
	}

	if err != nil {
		return err
	}

	if _, err := r.monitor(ctx, monitor); err != nil {
		return err
	}

	return r.update(ctx, func(b *book) error { delete(b.On, monitor); return nil })
}

// On has a monitor look by itself whenever it is due, and launchd run this kiln for it. With no name, it does so for
// each monitor that main holds now. Where launchd does not run kiln, it turns none on.
func (r *Repo) On(ctx context.Context, monitor string) error {
	all, bad := r.Monitors(ctx)
	if monitor != "" {
		m, err := r.monitor(ctx, monitor)
		if err != nil {
			return err
		}

		all, bad = []Monitor{m}, nil
	}

	unlock, err := lock(ctx, r.path("launchd.lock")) // or one On would undo what another has launchd do
	if err != nil {
		return err
	}

	defer unlock()

	// The book comes first. A board that quits in the meantime then leaves them on if launchd runs kiln, and else off.
	var was map[string]bool

	err = r.update(ctx, func(b *book) error {
		was = maps.Clone(b.On)
		for _, m := range all {
			b.On[m.Name] = true
		}

		return nil
	})
	if err != nil {
		return err
	}

	if err := r.schedule(ctx); err != nil {
		undo := func(b *book) error { b.On = was; return nil }
		return errors.Join(err, r.update(context.WithoutCancel(ctx), undo))
	}

	return bad
}

// agent returns launchd's file for this repository, and the label in it.
func (r *Repo) agent() (file, label string, err error) {
	if runtime.GOOS != "darwin" {
		return "", "", errors.New("a monitor looks by itself only on macOS, where launchd runs kiln")
	}

	home, err := os.UserHomeDir()
	if err != nil {
		return "", "", err
	}

	sum := fnv.New32a()
	sum.Write([]byte(r.Top))
	label = fmt.Sprintf("dev.kiln.tick.%s.%08x", r.Name(), sum.Sum32())

	return filepath.Join(home, "Library", "LaunchAgents", label+".plist"), label, nil
}

// launch gives launchd a file, and waits until the kiln tick in it began. launchd also takes one that cannot run, such
// as where the login shell fails, or where macOS keeps launchd out of the repository's folder.
func (r *Repo) launch(ctx context.Context, file, text string) error {
	if err := r.update(ctx, func(b *book) error { b.Ticks = false; return nil }); err != nil {
		return err
	}

	if err := os.Remove(r.path("tick.log")); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil { // which a new account may lack
		return err
	}

	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		return err
	}

	if err := launchctl(ctx, "bootstrap", domain(), file); err != nil {
		return err
	}

	for end := time.Now().Add(launchTime); ; time.Sleep(50 * time.Millisecond) {
		b, err := r.read()
		if err != nil || b.Ticks {
			return err
		}

		if ctx.Err() != nil || time.Now().After(end) {
			printed, err := os.ReadFile(r.path("tick.log"))
			if errors.Is(err, fs.ErrNotExist) {
				err = nil // launchd did not get as far as the shell
			}

			none := fmt.Errorf("launchd took kiln tick, but none began. It printed: %s",
				cmp.Or(plain.Tail(string(printed), 10), "nothing"))

			return errors.Join(none, ctx.Err(), err)
		}
	}
}

// schedule has launchd run kiln tick every 5 minutes, in a login shell, and returns once one began. Where launchd does
// so already, it leaves the tick alone that may be under way. Where none begins, nothing of it is left.
func (r *Repo) schedule(ctx context.Context) error {
	file, label, err := r.agent()
	if err != nil {
		return err
	}

	self, err := os.Executable()
	if err != nil {
		return err
	}

	b, err := r.read()
	if err != nil {
		return err
	}

	e, log := html.EscapeString, html.EscapeString(r.path("tick.log"))
	shell := cmp.Or(os.Getenv("SHELL"), "/bin/zsh")

	text := fmt.Sprintf(agentFile, e(label), e(shell), e(self), e(r.Top), tickEvery, log, log)
	if was, err := os.ReadFile(file); err == nil && string(was) == text && r.scheduled(ctx, b) {
		return nil
	}

	// launchd takes a changed file only for a job that it does not have. Until it lets go of that, the old file stays.
	if err := stop(ctx, label); err != nil {
		return err
	}

	if err := r.launch(ctx, file, text); err != nil {
		return errors.Join(err, r.unschedule(context.WithoutCancel(ctx)))
	}

	return nil
}

// scheduled is whether launchd runs kiln tick. Only launchd knows what it has, and only a tick shows that it can run.
func (r *Repo) scheduled(ctx context.Context, b *book) bool {
	_, label, err := r.agent()
	return err == nil && b.Ticks && loaded(ctx, label)
}

// unschedule has launchd no longer run kiln tick, and deletes what [Repo.schedule] made. The file goes first, so that
// launchd does not take it up again at the next login, whatever comes of the rest.
func (r *Repo) unschedule(ctx context.Context) error {
	file, label, err := r.agent()
	if err != nil {
		return err
	}

	var failed []error

	for _, do := range []func() error{
		func() error { return os.Remove(file) },
		func() error { return stop(ctx, label) },
		func() error { return os.Remove(r.path("tick.log")) },
	} {
		if err := do(); !errors.Is(err, fs.ErrNotExist) {
			failed = append(failed, err)
		}
	}

	return errors.Join(failed...)
}

// domain is where launchd keeps the jobs of this user.
func domain() string { return fmt.Sprintf("gui/%d", os.Getuid()) }

func launchctl(ctx context.Context, args ...string) error {
	out, err := exec.CommandContext(ctx, "launchctl", args...).CombinedOutput()
	if err != nil {
		return fmt.Errorf("launchctl %s: %w: %s", args[0], err, out)
	}

	return nil
}

// loaded is whether launchd has a job.
func loaded(ctx context.Context, label string) bool {
	return launchctl(ctx, "print", domain()+"/"+label) == nil
}

// stop has launchd let go of a job, and waits until it did.
func stop(ctx context.Context, label string) error {
	if loaded(ctx, label) {
		err := launchctl(ctx, "bootout", domain()+"/"+label)
		for end := time.Now().Add(launchTime); loaded(ctx, label); time.Sleep(100 * time.Millisecond) {
			if ctx.Err() != nil || time.Now().After(end) {
				return cmp.Or(err, errors.New("launchd still runs kiln tick"))
			}
		}
	}

	return ctx.Err() // after which nothing asked launchd, which may still run it
}
