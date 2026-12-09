package kiln

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/fwilkerson/kiln/internal/proc"
)

// MonitorInstall sets up a launchd job that keeps kiln monitor daemon running in the checkout. It writes the job to
// ~/Library/LaunchAgents/, named for a hash of the checkout's path, and loads it with launchctl bootstrap. launchd
// starts the daemon at once and at login. launchd starts the daemon again each time the daemon exits, while the
// checkout's top exists. The job records no variable of the developer's environment. launchd gives it HOME, USER,
// LOGNAME, SHELL and the PATH /usr/bin:/bin:/usr/sbin:/sbin. Each look of the daemon reads the rest from the login
// shell, as MonitorRun says. The daemon writes what it prints to monitor.log, beside kiln's ledger. Installed again,
// MonitorInstall replaces the job: it boots the old job out, and loads the new one as bootstrap says. It answers an
// error when kiln cannot write the job, or launchctl bootstrap still fails after bootstrapWait.
// launchd runs on macOS alone. On any other system, MonitorInstall writes nothing and runs nothing. Its refusal says
// to run kiln monitor daemon in the checkout, under a supervisor such as a systemd user unit.
func (r *Repo) MonitorInstall(ctx context.Context, out io.Writer) error {
	if runtime.GOOS != "darwin" {
		return fmt.Errorf("%w: kiln monitor install needs launchd, which only macOS has; run kiln monitor daemon "+
			"in %s under a supervisor, such as a systemd user unit", errRefused, r.top)
	}

	label, plist, err := r.launchdPlist()
	if err != nil {
		return err
	}

	if err := os.MkdirAll(filepath.Dir(plist), 0o755); err != nil {
		return err
	}

	job := r.launchdJob(label)
	if err := os.WriteFile(plist, job, 0o644); err != nil {
		return err
	}

	domain := fmt.Sprintf("gui/%d", os.Getuid())
	// A job installed before is booted out first. One that isn't loaded makes bootout fail, which changes nothing.
	_ = proc.Run(ctx, proc.Command{Path: "launchctl", Args: []string{"bootout", domain + "/" + label}})
	if err := bootstrap(ctx, domain, plist); err != nil {
		return err
	}

	fmt.Fprintf(out, "installed %s, which keeps kiln monitor daemon running in %s\n", plist, r.top)
	return nil
}

// bootstrapRetry is how long bootstrap waits between two tries, and bootstrapWait how long it keeps trying.
const (
	bootstrapRetry = 200 * time.Millisecond
	bootstrapWait  = 10 * time.Second
)

// bootstrap loads the job at plist into domain, with launchctl bootstrap. launchd refuses the job while it still
// removes one of the same label, which bootout named. So bootstrap tries again each bootstrapRetry, until
// bootstrapWait has passed or ctx ends. It then answers the last refusal.
func bootstrap(ctx context.Context, domain, plist string) error {
	deadline := time.Now().Add(bootstrapWait)
	for {
		var said bytes.Buffer
		err := proc.Run(ctx, proc.Command{Path: "launchctl", Args: []string{"bootstrap", domain, plist},
			Stdout: &said, Stderr: &said})
		if err == nil {
			return nil
		}

		refusal := fmt.Errorf("launchctl bootstrap %s %s: %w: %s", domain, plist, err, strings.TrimSpace(said.String()))
		if time.Now().After(deadline) {
			return refusal
		}

		select {
		case <-ctx.Done():
			return refusal
		case <-time.After(bootstrapRetry):
		}
	}
}

// launchdPrefix starts the label of each launchd job kiln monitor install sets up.
const launchdPrefix = "dev.kiln.monitor."

// launchdPlist names the launchd job that kiln monitor install sets up for r, and the path of its property list.
func (r *Repo) launchdPlist() (label, plist string, err error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", "", err
	}

	label = launchdPrefix + hashOf(r.top)
	return label, filepath.Join(home, "Library", "LaunchAgents", label+".plist"), nil
}

// launchdJob is the property list of the launchd job named label. It keeps kiln monitor daemon running while the
// checkout's top exists.
func (r *Repo) launchdJob(label string) []byte {
	log := filepath.Join(r.store.dir, "monitor.log")
	var b strings.Builder
	b.WriteString(xml.Header)
	b.WriteString(`<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" ` +
		`"http://www.apple.com/DTDs/PropertyList-1.0.dtd">` + "\n<plist version=\"1.0\">\n<dict>\n")
	key := func(k, v string) { fmt.Fprintf(&b, "  <key>%s</key>\n  <string>%s</string>\n", k, escaped(v)) }
	key("Label", label)
	b.WriteString("  <key>ProgramArguments</key>\n  <array>\n")
	for _, arg := range []string{r.exe, "monitor", "daemon"} {
		fmt.Fprintf(&b, "    <string>%s</string>\n", escaped(arg))
	}

	b.WriteString("  </array>\n")
	key("WorkingDirectory", r.top)
	b.WriteString("  <key>RunAtLoad</key>\n  <true/>\n")
	fmt.Fprintf(&b, "  <key>KeepAlive</key>\n  <dict>\n    <key>PathState</key>\n    <dict>\n      <key>%s</key>\n"+
		"      <true/>\n    </dict>\n  </dict>\n", escaped(r.top))
	key("StandardOutPath", log)
	key("StandardErrorPath", log)
	b.WriteString("</dict>\n</plist>\n")
	return []byte(b.String())
}

// escaped is s, escaped for XML's character data.
func escaped(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}
