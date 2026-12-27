package kiln

import (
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
)

// tickEvery is how many seconds lie between two runs of kiln tick.
const tickEvery = 300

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

// Off keeps a monitor from looking until On. With no name, launchd no longer runs kiln tick, so none looks.
func (r *Repo) Off(ctx context.Context, monitor string) error {
	if err := os.MkdirAll(r.dir, 0o755); err != nil { // which Find leaves to be made
		return err
	}

	if monitor != "" {
		return r.Switch(ctx, monitor, false)
	}

	file, _, err := r.agent()
	if err != nil {
		return err
	}

	if err := launchctl(ctx, "bootout", file); err != nil {
		return err
	}

	// Otherwise each session that ends would have its monitor start the next.
	err = r.update(ctx, func(b *book) error {
		for _, w := range b.Monitors {
			w.More = false
		}

		return nil
	})
	if err != nil {
		return err
	}

	if err := os.Remove(file); !errors.Is(err, fs.ErrNotExist) {
		return err
	}

	return nil
}

// On lets a monitor look again. With no name, it has launchd run kiln tick every 5 minutes, in a login shell.
func (r *Repo) On(ctx context.Context, monitor string) error {
	if monitor != "" {
		return r.Switch(ctx, monitor, true)
	}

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
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		return err
	}

	// launchd takes a changed file only for a job that it does not have. One that it lacks is no failure.
	_ = launchctl(ctx, "bootout", file)
	return launchctl(ctx, "bootstrap", file)
}

// Switch turns one monitor on or off. A monitor that is off looks only when [Repo.Run] has it look.
func (r *Repo) Switch(ctx context.Context, monitor string, on bool) error {
	if _, err := r.monitor(ctx, monitor); err != nil {
		return err
	}

	return r.update(ctx, func(b *book) error {
		if delete(b.Off, monitor); !on {
			b.Off[monitor] = true
		}

		return nil
	})
}

// agent returns launchd's file for this repository, and the label in it.
func (r *Repo) agent() (file, label string, err error) {
	if runtime.GOOS != "darwin" {
		return "", "", fmt.Errorf("kiln sets up a schedule only on macOS. Run kiln tick in %s every 5 minutes, "+
			"such as with cron", r.Top)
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

func (r *Repo) scheduled() bool {
	file, _, err := r.agent()
	if err != nil {
		return false
	}

	_, err = os.Stat(file)
	return err == nil
}

func launchctl(ctx context.Context, verb, file string) error {
	out, err := exec.CommandContext(ctx, "launchctl", verb, fmt.Sprintf("gui/%d", os.Getuid()), file).CombinedOutput()
	if err != nil {
		return fmt.Errorf("launchctl %s: %w: %s", verb, err, out)
	}

	return nil
}
