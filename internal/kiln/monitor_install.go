package kiln

import (
	"bytes"
	"context"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/fwilkerson/kiln/internal/proc"
)

// MonitorInstall sets up a launchd job that keeps kiln monitor daemon running in the checkout. It writes the job to
// ~/Library/LaunchAgents/, named for a hash of the checkout's path, and loads it with launchctl bootstrap. launchd
// starts the daemon at once and at login. launchd starts the daemon again each time the daemon exits, while the
// checkout's top exists. The job runs with the PATH of the kiln monitor install that set it up. It keeps that command's
// TMPDIR too, when it has one. The daemon writes what it prints to monitor.log, beside kiln's ledger. Installed again,
// MonitorInstall replaces the job. It answers an error when kiln cannot write the job, or launchctl bootstrap fails.
func (r *Repo) MonitorInstall(ctx context.Context, out io.Writer) error {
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
	var said bytes.Buffer
	bootstrap := proc.Command{Path: "launchctl", Args: []string{"bootstrap", domain, plist}, Stdout: &said,
		Stderr: &said}
	if err := proc.Run(ctx, bootstrap); err != nil {
		return fmt.Errorf("launchctl bootstrap %s %s: %w: %s", domain, plist, err, strings.TrimSpace(said.String()))
	}

	fmt.Fprintf(out, "installed %s, which keeps kiln monitor daemon running in %s\n", plist, r.top)
	return nil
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
	b.WriteString("  <key>EnvironmentVariables</key>\n  <dict>\n")
	for _, name := range jobEnv {
		if value := envValue(r.env, name); value != "" {
			fmt.Fprintf(&b, "    <key>%s</key>\n    <string>%s</string>\n", name, escaped(value))
		}
	}

	b.WriteString("  </dict>\n")
	b.WriteString("  <key>RunAtLoad</key>\n  <true/>\n")
	fmt.Fprintf(&b, "  <key>KeepAlive</key>\n  <dict>\n    <key>PathState</key>\n    <dict>\n      <key>%s</key>\n"+
		"      <true/>\n    </dict>\n  </dict>\n", escaped(r.top))
	key("StandardOutPath", log)
	key("StandardErrorPath", log)
	b.WriteString("</dict>\n</plist>\n")
	return []byte(b.String())
}

// jobEnv names the variables the launchd job keeps from the environment of kiln monitor install. launchd gives a job
// neither. TMPDIR is where the gate's tests write, which a developer may keep on a volume Spotlight never reads.
var jobEnv = []string{"PATH", "TMPDIR"}

// escaped is s, escaped for XML's character data.
func escaped(s string) string {
	var b strings.Builder
	_ = xml.EscapeText(&b, []byte(s))
	return b.String()
}
