package kiln

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"testing/synctest"
	"time"

	"github.com/fwilkerson/practices/claim"
)

// TestDaemonLooks holds when kiln monitor daemon looks. It looks as it starts, and not again within the hour. It
// looks once the hour changes, and soon after a sleep, whose time no timer counts. Each look starts the program at
// the daemon's path anew. Once that file changes, the daemon looks no more, and exits.
func TestDaemonLooks(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		d, looked, slept := testDaemon(t)
		done := make(chan struct{})
		go func() {
			d.run(t.Context())
			close(done)
		}()

		for _, step := range []struct {
			name  string
			wait  time.Duration
			sleep time.Duration
			looks int
		}{
			{name: "as it starts", looks: 1},
			{name: "within the hour", wait: 59 * time.Minute, looks: 1},
			{name: "once the hour changed", wait: 2 * time.Minute, looks: 2},
			{name: "within a minute of a wake", sleep: 3 * time.Hour, wait: time.Minute, looks: 3},
		} {
			slept.Add(int64(step.sleep))
			time.Sleep(step.wait)
			synctest.Wait()
			if got := looked(); len(got) != step.looks {
				t.Fatalf("%s: the daemon looked %d times, want %d", step.name, len(got), step.looks)
			}
		}

		for i, exe := range looked() {
			if exe != d.exe {
				t.Errorf("look %d ran %s, want the daemon's own path %s", i+1, exe, d.exe)
			}
		}

		if err := os.WriteFile(d.exe, []byte("a newer kiln\n"), 0o755); err != nil {
			t.Fatal(err)
		}

		time.Sleep(time.Hour)
		synctest.Wait()
		exited(t, d, done, "kiln changed at "+d.exe+", exiting so the job starts it")
		if len(looked()) != 3 {
			t.Errorf("the daemon looked %d times, want no look once kiln changed", len(looked()))
		}
	})
}

// TestDaemonLeavesWithItsCheckout holds that a daemon whose checkout is gone looks no more, and exits.
func TestDaemonLeavesWithItsCheckout(t *testing.T) {
	d, looked, _ := testDaemon(t)
	d.top = filepath.Join(t.TempDir(), "gone")
	done := make(chan struct{})
	d.run(t.Context())
	close(done)
	exited(t, d, done, d.top+" is gone, exiting")
	if len(looked()) != 0 {
		t.Errorf("the daemon looked %d times, want none", len(looked()))
	}
}

// exited holds that the daemon d closed done once it ended, and said why it exited.
func exited(t *testing.T, d daemon, done chan struct{}, why string) {
	t.Helper()
	select {
	case <-done:
	default:
		t.Fatal("the daemon still runs")
	}

	if said := d.out.(*bytes.Buffer).String(); !strings.Contains(said, "kiln monitor daemon: "+why) {
		t.Errorf("the daemon said %q, want %q", said, why)
	}
}

// testDaemon is a daemon whose program is a file of its own. Its clock starts at the top of an hour. looked
// answers the path each look ran, in order. Adding to slept moves the clock on, as a sleep does. No timer counts it.
func testDaemon(t *testing.T) (d daemon, looked func() []string, slept *atomic.Int64) {
	exe := filepath.Join(t.TempDir(), "kiln")
	if err := os.WriteFile(exe, []byte("kiln\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	started, err := os.Stat(exe)
	if err != nil {
		t.Fatal(err)
	}

	var paths []string
	var mu sync.Mutex
	slept = &atomic.Int64{}
	base, start := time.Date(2026, 12, 5, 10, 0, 0, 0, time.Local), time.Now()
	d = daemon{exe: exe, started: started, top: t.TempDir(), out: &bytes.Buffer{},
		now: func() time.Time { return base.Add(time.Since(start) + time.Duration(slept.Load())) },
		look: func(_ context.Context, exe string) error {
			mu.Lock()
			defer mu.Unlock()
			paths = append(paths, exe)
			return nil
		}}

	return d, func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(paths)
	}, slept
}

// TestDaemonKnowsItsOwnFile holds that a daemon compares the file at its path to the file kiln started as. A kiln
// installed while the daemon waited for the lock makes it look once, then exit.
func TestDaemonKnowsItsOwnFile(t *testing.T) {
	r := daemonRepo(t)
	synctest.Test(t, func(t *testing.T) {
		unlock, err := r.store.lock(daemonLock, syscall.LOCK_EX)
		if err != nil {
			t.Fatal(err)
		}

		var out bytes.Buffer
		done := make(chan struct{})
		go func() {
			_ = r.MonitorDaemon(t.Context(), &out)
			close(done)
		}()

		synctest.Wait()
		if err := os.WriteFile(r.exe, []byte("#!/bin/sh\necho a newer kiln\n"), 0o755); err != nil {
			t.Fatal(err)
		}

		unlock()
		time.Sleep(time.Hour + daemonRetry)
		synctest.Wait()
		d := daemon{out: &out}
		exited(t, d, done, "kiln changed at "+r.exe+", exiting so the job starts it")
		if looks := strings.Count(out.String(), "looked\n") + strings.Count(out.String(), "newer"); looks != 1 {
			t.Errorf("the daemon looked %d times, want once:\n%s", looks, out.String())
		}
	})
}

// daemonRepo is a repository whose kiln is a program of its own, which prints "looked". Its clock is the test's.
func daemonRepo(t *testing.T) *Repo {
	r, _ := scratchRepo(t)
	r.exe = filepath.Join(t.TempDir(), "kiln")
	if err := os.WriteFile(r.exe, []byte("#!/bin/sh\necho looked\n"), 0o755); err != nil {
		t.Fatal(err)
	}

	var err error
	if r.exeFile, err = os.Stat(r.exe); err != nil {
		t.Fatal(err)
	}

	r.env = slices.DeleteFunc(slices.Clone(r.env), func(kv string) bool { return strings.HasPrefix(kv, nowVar+"=") })
	return r
}

// TestOneDaemon holds that one kiln monitor daemon runs in a repository. A second says once that a daemon already
// runs, and waits for the lock. It looks not at all, and the first runs on, until each one's context ends.
func TestOneDaemon(t *testing.T) {
	r := daemonRepo(t)
	synctest.Test(t, func(t *testing.T) {
		ctx, cancel := context.WithCancel(t.Context())
		var first, second bytes.Buffer
		firstDone, secondDone := make(chan struct{}), make(chan struct{})
		go func() {
			_ = r.MonitorDaemon(ctx, &first)
			close(firstDone)
		}()

		synctest.Wait()
		go func() {
			_ = r.MonitorDaemon(ctx, &second)
			close(secondDone)
		}()

		time.Sleep(10 * time.Minute)
		synctest.Wait()
		const waits = "kiln monitor daemon already runs in this repository: waiting for it to exit\n"
		if !claim.Holds(first.String() == "looked\n", second.String() == waits, !closed(firstDone),
			!closed(secondDone)) {
			t.Errorf("the first daemon said %q, and ended %v; the second said %q, and ended %v; want the first to "+
				"look once and run on, and the second to wait, saying %q", first.String(), closed(firstDone),
				second.String(), closed(secondDone), waits)
		}

		cancel()
		synctest.Wait()
		if !claim.Holds(closed(firstDone), closed(secondDone)) {
			t.Errorf("once their context ended, the first daemon ended %v, the second %v; want both ended",
				closed(firstDone), closed(secondDone))
		}
	})
}

// closed is whether done is closed.
func closed(done chan struct{}) bool {
	select {
	case <-done:
		return true
	default:
		return false
	}
}
