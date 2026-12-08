package kiln

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/fwilkerson/kiln/internal/proc"
)

// daemonLock is the lock file held by the one kiln monitor daemon of a repository. The file holds the text "kiln
// monitor daemon".
const daemonLock = "daemon.lock"

// daemonTick is how often kiln monitor daemon reads the clock. daemonRetry is how often a second daemon tries the lock.
const (
	daemonTick  = time.Minute
	daemonRetry = time.Second
)

// MonitorDaemon is kiln monitor daemon. It holds daemon.lock, and waits for the lock while another daemon of the
// repository holds it. Then it looks once, and again each time the hour of the clock changes, as daemon.run says. A
// look is one kiln monitor run with no name, by the program at the path the daemon started from. The look runs with
// DaemonVar set, so it reads the login shell's environment, as MonitorRun says. The look prints to out. MonitorDaemon
// answers nil once ctx ends, kiln changed at its path, or the checkout's top is gone. It answers an error when kiln
// cannot take daemon.lock, write into it, or read the file at its path.
func (r *Repo) MonitorDaemon(ctx context.Context, out io.Writer) error {
	unlock, err := r.store.waitLock(ctx, daemonLock, daemonRetry, func() {
		fmt.Fprintln(out, "kiln monitor daemon already runs in this repository: waiting for it to exit")
	})

	switch {
	case ctx.Err() != nil:
		return nil
	case err != nil:
		return err
	}

	defer unlock()
	if err := os.WriteFile(filepath.Join(r.store.dir, daemonLock), []byte("kiln monitor daemon"), 0o600); err != nil {
		return err
	}

	if r.exeFile == nil {
		return fmt.Errorf("kiln could not read %s, the file it started from", r.exe)
	}

	d := daemon{exe: r.exe, started: r.exeFile, top: r.top, now: r.now, out: out,
		look: func(ctx context.Context, exe string) error {
			return proc.RunRelayed(ctx, proc.Command{Path: exe, Args: []string{"monitor", "run"}, Dir: r.top,
				Env: append(slices.Clone(r.env), DaemonVar+"=1"), Stdout: out, Stderr: out})
		}}

	d.run(ctx)
	return nil
}

// daemon holds the paths, the clock and the look of kiln monitor daemon, so a test can give its own.
type daemon struct {
	// exe is the path of the kiln the daemon started from. started is the file at exe when the daemon started.
	exe     string
	started os.FileInfo
	// top is the top of the checkout the daemon runs in.
	top string
	now func() time.Time
	// look runs one kiln monitor run with no name, by the program at exe, until it ends.
	look func(ctx context.Context, exe string) error
	out  io.Writer
}

// run looks once, then reads the clock each minute, until ctx ends. It looks again once the hour differs from the
// hour its last look began in. Go's timers do not count the time a machine sleeps. So once the hour changed in a
// sleep, a look follows within a minute after the wake. Before each look, run ends once the checkout's top is gone.
// Before each look after its first, run ends once the file at exe differs from the file it started as. The launchd job
// of kiln monitor install then starts the daemon of the kiln now at exe.
func (d daemon) run(ctx context.Context) {
	tick := time.NewTicker(daemonTick)
	defer tick.Stop()
	for first := true; ctx.Err() == nil; first = false {
		if why := d.leaves(first); why != "" {
			fmt.Fprintf(d.out, "kiln monitor daemon: %s\n", why)
			return
		}

		began := d.now()
		// A look that fails changes nothing: kiln monitor run said why, and the next hour looks again.
		if err := d.look(ctx, d.exe); err != nil && !isExited(err) {
			fmt.Fprintf(d.out, "kiln monitor daemon: %v\n", err)
		}

		for ctx.Err() == nil && sameHour(d.now(), began) {
			select {
			case <-ctx.Done():
			case <-tick.C:
			}
		}
	}
}

// leaves says why the daemon exits before its next look, or answers "". first is whether no look came before.
func (d daemon) leaves(first bool) string {
	if _, err := os.Stat(d.top); err != nil {
		return fmt.Sprintf("%s is gone, exiting", d.top)
	}

	now, err := os.Stat(d.exe)
	changed := err != nil || !os.SameFile(now, d.started) || !now.ModTime().Equal(d.started.ModTime()) ||
		now.Size() != d.started.Size()
	if !first && changed {
		return fmt.Sprintf("kiln changed at %s, exiting so the job starts it", d.exe)
	}

	return ""
}

// isExited is whether err is a *proc.Exited. The program then exited with a status other than 0, or a signal ended it.
// Either way, kiln monitor run printed what it had to say.
func isExited(err error) bool {
	_, exited := errors.AsType[*proc.Exited](err)
	return exited
}

// sameHour is whether a and b fall in one hour of one day, in the machine's time zone.
func sameHour(a, b time.Time) bool {
	a, b = a.Local(), b.Local()
	return a.YearDay() == b.YearDay() && a.Year() == b.Year() && a.Hour() == b.Hour()
}
