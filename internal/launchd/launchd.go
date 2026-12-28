// Package launchd has macOS run kiln by itself: now, every few minutes, and again after each login, with no terminal
// open. launchd is the part of macOS that does so.
//
// kiln on starts a [Job] for its repository. While that is on, a Mac holds this of it:
//
//   - a file in ~/Library/LaunchAgents, by which launchd takes the job up again at the next login. It has the job's
//     label for its name, and ends in .plist
//   - the job, which launchd itself keeps until the user logs out
//   - the log, with what the job printed
//
// kiln off, with no name, takes all of it away, and so does a start after which the job does not begin. That is
// [Job.Stop].
//
// Start leaves a job alone that launchd runs already as it should, since it may be at work. Runs is whether launchd has
// the job. A job runs in the user's login shell, so it finds the same programs as in a terminal.
package launchd

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"html"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"time"

	"github.com/fwilkerson/kiln/internal/launchd/internal/limit"
)

// ErrNotMac is the error where there is no launchd.
var ErrNotMac = errors.New("only macOS has launchd")

// Job is a command of kiln's that launchd runs. Runs and Stop need only its Label, Command and Log.
type Job struct {
	// Label is what launchd knows the job by. No other job of the user has it.
	Label string
	// Kiln is the path of the kiln to run, and Command the one word that it gets.
	Kiln, Command string
	// Dir is the folder that it runs in.
	Dir string
	// Every is the time from one run to the next, in whole seconds.
	Every time.Duration
	// Log is the file for what it prints.
	Log string
}

// NotBegun is the error where launchd took a job that then did not begin.
type NotBegun struct {
	// Err is what else went wrong, or nil.
	Err error
	// Printed is all that the job printed. A login shell that fails says why there.
	Printed string
}

// Runs is whether launchd has the job, in whatever form it was last started.
func (j Job) Runs(ctx context.Context) bool {
	return runtime.GOOS == "darwin" && loaded(ctx, j.Label)
}

// Start has launchd run the job, and returns once it began. The job leaves a sign when it begins, which the caller
// chooses: began looks for that sign, and forget removes the one that an earlier run left. Where launchd runs this very
// job already, Start leaves it alone. Where the job does not begin, nothing of it is left. The error is a [NotBegun] if
// launchd took it.
func (j Job) Start(ctx context.Context, forget func() error, began func() (bool, error)) error {
	file, err := j.file()
	if err != nil {
		return err
	}

	ran, err := began()
	if err != nil {
		return err
	}

	// Only launchd knows what it has, and only a job that began shows that it can.
	plist := j.plist()
	if was, err := os.ReadFile(file); err == nil && string(was) == plist && ran && j.Runs(ctx) {
		return nil
	}

	// launchd takes a changed file only for a job that it does not have. Until it lets go of that, the old file stays.
	if err := j.release(ctx); err != nil {
		return err
	}

	// What an old job did until now does not count.
	err = forget()
	if err == nil {
		err = j.launch(ctx, file, plist)
	}

	if err == nil {
		err = j.wait(ctx, began)
	}

	if err == nil {
		return nil
	}

	left := j.Stop(context.WithoutCancel(ctx))
	if none, ok := errors.AsType[*NotBegun](err); ok {
		none.Err = errors.Join(none.Err, left)
		return none
	}

	return errors.Join(err, left)
}

// Stop has launchd no longer run the job, and deletes its file and its log. It does as much of that as it can.
func (j Job) Stop(ctx context.Context) error {
	file, err := j.file()
	if err != nil {
		return err
	}

	var failed []error

	// The file goes first, so that launchd does not take it up again at the next login, whatever comes of the rest.
	for _, do := range []func() error{
		func() error { return os.Remove(file) },
		func() error { return j.release(ctx) },
		func() error { return os.Remove(j.Log) },
	} {
		if err := do(); !errors.Is(err, fs.ErrNotExist) {
			failed = append(failed, err)
		}
	}

	return errors.Join(failed...)
}

func (n *NotBegun) Error() string {
	return fmt.Sprintf("launchd took the job, but it did not begin: %v. It printed: %s", n.Err, n.Printed)
}

func (n *NotBegun) Unwrap() error { return n.Err }

// agentFile runs kiln by a variable, since shells differ in how they quote a path and in what they call an argument.
const agentFile = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
	<key>Label</key><string>%s</string>
	<key>ProgramArguments</key>
	<array><string>%s</string><string>-lc</string><string>exec "$KILN" %s</string></array>
	<key>EnvironmentVariables</key><dict><key>KILN</key><string>%s</string></dict>
	<key>WorkingDirectory</key><string>%s</string>
	<key>StartInterval</key><integer>%d</integer>
	<key>RunAtLoad</key><true/>
	<key>StandardOutPath</key><string>%s</string>
	<key>StandardErrorPath</key><string>%s</string>
</dict>
</plist>
`

// file is where launchd looks for the job at each login.
func (j Job) file() (string, error) {
	if runtime.GOOS != "darwin" {
		return "", ErrNotMac
	}

	home, err := os.UserHomeDir()

	return filepath.Join(home, "Library", "LaunchAgents", j.Label+".plist"), err
}

// launch gives launchd the job in a file.
func (j Job) launch(ctx context.Context, file, plist string) error {
	if err := os.Remove(j.Log); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil { // which a new account may lack
		return err
	}

	if err := os.WriteFile(file, []byte(plist), 0o644); err != nil {
		return err
	}

	return launchctl(ctx, "bootstrap", domain(), file)
}

// plist is the content of the job's file, which tells launchd what to run and how often.
func (j Job) plist() string {
	e, log := html.EscapeString, html.EscapeString(j.Log)
	shell := cmp.Or(os.Getenv("SHELL"), "/bin/zsh")

	return fmt.Sprintf(agentFile,
		e(j.Label), e(shell), e(j.Command), e(j.Kiln), e(j.Dir), int(j.Every.Seconds()), log, log)
}

// release has launchd let go of the job, and waits until it did.
func (j Job) release(ctx context.Context) error {
	if loaded(ctx, j.Label) {
		err := launchctl(ctx, "bootout", domain()+"/"+j.Label)
		for end := time.Now().Add(limit.Wait); loaded(ctx, j.Label); time.Sleep(100 * time.Millisecond) {
			if ctx.Err() != nil || time.Now().After(end) {
				return cmp.Or(err, fmt.Errorf("launchd still runs kiln %s", j.Command))
			}
		}
	}

	// Once ctx is cancelled, loaded is false even for a job that launchd still has.
	return ctx.Err()
}

// wait returns once the job began. launchd also takes one that cannot run, such as where the login shell fails, or
// where macOS keeps launchd out of the job's folder.
func (j Job) wait(ctx context.Context, began func() (bool, error)) error {
	for end := time.Now().Add(limit.Wait); ; time.Sleep(50 * time.Millisecond) {
		if ok, err := began(); err != nil || ok {
			return err
		}

		if ctx.Err() != nil || time.Now().After(end) {
			printed, err := os.ReadFile(j.Log)
			if errors.Is(err, fs.ErrNotExist) {
				err = nil // launchd did not get as far as the shell
			}

			return &NotBegun{Printed: string(printed), Err: errors.Join(ctx.Err(), err)}
		}
	}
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
