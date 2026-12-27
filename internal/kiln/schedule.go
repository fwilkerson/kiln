package kiln

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"hash/fnv"
	"html"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"
)

// tickEvery is how many seconds lie between two runs of kiln tick.
const tickEvery = 300

// stopTime is how long launchd may take to end a tick that is under way. It kills one after 20 seconds.
const stopTime = 30 * time.Second

const agentFile = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>%s</string>
	<key>ProgramArguments</key>
	<array><string>%s</string><string>-lc</string><string>exec "$0" tick</string><string>%s</string></array>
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

	if monitor == "" {
		none := func(b *book) error { clear(b.On); return nil }
		return errors.Join(r.update(ctx, none), r.unschedule(ctx))
	}

	if _, err := r.monitor(ctx, monitor); err != nil {
		return err
	}

	return r.update(ctx, func(b *book) error { delete(b.On, monitor); return nil })
}

// On has a monitor look by itself whenever it is due, and launchd run this kiln for it. With no name, it does so for
// each monitor that main holds now. Where launchd refuses, it turns none on.
func (r *Repo) On(ctx context.Context, monitor string) error {
	all, bad := r.Monitors(ctx)
	if monitor != "" {
		m, err := r.monitor(ctx, monitor)
		if err != nil {
			return err
		}

		all, bad = []Monitor{m}, nil
	}

	if err := r.schedule(ctx); err != nil {
		return err
	}

	return errors.Join(bad, r.update(ctx, func(b *book) error {
		for _, m := range all {
			b.On[m.Name] = true
		}

		return nil
	}))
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

// schedule has launchd run kiln tick every 5 minutes, in a login shell. Where launchd does so already, it leaves the
// tick alone that may be under way.
func (r *Repo) schedule(ctx context.Context) error {
	file, label, err := r.agent()
	if err != nil {
		return err
	}

	self, err := os.Executable()
	if err != nil {
		return err
	}

	shell := os.Getenv("SHELL")
	if shell == "" {
		shell = "/bin/zsh"
	}

	e, log := html.EscapeString, html.EscapeString(r.path("tick.log"))
	text := fmt.Sprintf(agentFile, e(label), e(shell), e(self), e(r.Top), tickEvery, log, log)
	if was, err := os.ReadFile(file); err == nil && string(was) == text && loaded(ctx, label) {
		return nil
	}

	// launchd takes a changed file only for a job that it does not have.
	if err := r.unschedule(ctx); err != nil {
		return err
	}

	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		return err
	}

	if err := launchctl(ctx, "bootstrap", domain(), file); err != nil {
		return errors.Join(err, os.Remove(file)) // which would say that launchd runs kiln
	}

	return nil
}

// scheduled is whether launchd runs kiln tick. The file tells, since the board asks each second, and launchctl would
// be a process each time.
func (r *Repo) scheduled() bool {
	file, _, err := r.agent()
	if err != nil {
		return false
	}

	_, err = os.Stat(file)
	return err == nil
}

// unschedule has launchd no longer run kiln tick, and deletes the file once that is so.
func (r *Repo) unschedule(ctx context.Context) error {
	file, label, err := r.agent()
	if err != nil {
		return err
	}

	if loaded(ctx, label) {
		err := launchctl(ctx, "bootout", domain()+"/"+label)
		for end := time.Now().Add(stopTime); loaded(ctx, label); time.Sleep(100 * time.Millisecond) {
			if ctx.Err() != nil || time.Now().After(end) {
				return cmp.Or(err, errors.New("launchd still runs kiln tick"))
			}
		}
	}

	if err := ctx.Err(); err != nil {
		return err // so nothing asked launchd, which may still run it
	}

	if err := os.Remove(file); !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	return nil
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
