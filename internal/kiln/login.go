package kiln

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/fwilkerson/kiln/internal/git"
	"github.com/fwilkerson/kiln/internal/proc"
)

// DaemonVar is set in the environment of kiln monitor daemon, and of each look it starts. A look is one kiln monitor
// run. A kiln monitor run that has DaemonVar reads the login shell's environment, as readLogin does. With DaemonVar,
// Open skips its check of git's version. The look checks the git it finds on the login shell's PATH instead.
const DaemonVar = "KILN_DAEMON"

// loginWait is how long kiln waits for the login shell to print its environment. The timeout in kiln.json never
// changes it.
const loginWait = 30 * time.Second

// loginMark is what the login shell prints before its environment. A startup file may print above it.
const loginMark = "kiln: the login shell's environment follows"

// loginShell is the shell that SHELL names in env, when it is zsh or bash, and /bin/zsh otherwise. readLogin runs the
// shell with -l -c, and inSession with -c alone. Each passes a script that reads "$1", a form zsh and bash both take.
// Claude Code runs a session's commands in one of the two. Another shell, such as tcsh, does not take that form.
func loginShell(env []string) string {
	if shell := envValue(env, "SHELL"); slices.Contains([]string{"zsh", "bash"}, filepath.Base(shell)) {
		return shell
	}

	return "/bin/zsh"
}

// login is what kiln read of the login shell: the environment it exports, and the git on that PATH.
type login struct {
	env []string
	git *git.Git
}

// readLogin starts the login shell from env, in dir. It answers the environment the shell prints, and the git on the
// PATH there. The shell inherits env, so the answer keeps each variable of env that the shell does not export. The
// answer holds no DaemonVar. readLogin answers a *loginFailed when the shell cannot start, exits with an error, prints
// no environment, or runs past loginWait. It answers one too when that PATH holds no claude, or no git kiln can use.
// It answers ctx's error once ctx ends.
func readLogin(ctx context.Context, dir string, env []string) (login, error) {
	shell := loginShell(env)
	var stdout, stderr bytes.Buffer
	waits, stop := context.WithTimeoutCause(ctx, loginWait, &ranPast{limit: loginWait, bound: "kiln's wait for it"})
	defer stop()
	// exec replaces the shell with /usr/bin/env, so no logout file prints after the environment. The PATH that a
	// startup file exports may lack /usr/bin, so the script names env by its path.
	err := proc.Run(waits, proc.Command{Path: shell, Args: []string{"-l", "-c",
		`printf '%s\0' "$1"; exec /usr/bin/env -0`, "kiln", loginMark}, Dir: dir, Env: env, Stdout: &stdout,
		Stderr: &stderr})
	said := output{stdout: stdout.String(), stderr: stderr.String()}
	_, printed, marked := strings.Cut(said.stdout, loginMark+"\x00")
	ranPast, killed := errors.AsType[*ranPast](err)
	_, exited := errors.AsType[*proc.Exited](err)
	switch {
	case killed:
		return login{}, &loginFailed{shell: shell, why: ranPast.Error()}
	case exited:
		return login{}, &loginFailed{shell: shell, why: said.ended("ended with " + err.Error())}
	case ctx.Err() != nil:
		return login{}, ctx.Err()
	case err != nil:
		return login{}, &loginFailed{shell: shell, why: "could not start: " + err.Error()}
	case !marked:
		return login{}, &loginFailed{shell: shell, why: said.ended("printed no environment")}
	}

	read := slices.DeleteFunc(strings.Split(printed, "\x00"), func(kv string) bool {
		return kv == "" || strings.HasPrefix(kv, DaemonVar+"=")
	})

	return readTools(ctx, shell, dir, read)
}

// readTools answers env, the login shell's environment, with the git kiln found on the PATH there. It answers a
// *loginFailed when that PATH holds no claude, or no git kiln can use.
func readTools(ctx context.Context, shell, dir string, env []string) (login, error) {
	if _, err := proc.Look(env, claudeProgram); err != nil {
		return login{}, &loginFailed{shell: shell, why: "printed a PATH that holds no claude: " + envValue(env, "PATH")}
	}

	g, err := git.New(dir, env)
	if err == nil {
		err = g.Check(ctx)
	}

	switch {
	case ctx.Err() != nil:
		return login{}, ctx.Err()
	case err != nil:
		return login{}, &loginFailed{shell: shell, why: "printed a PATH with no git kiln can use: " + err.Error()}
	}

	return login{env: env, git: g}, nil
}

// ended answers why, which says how a login shell ended. The last line in o follows, when o holds one.
func (o output) ended(why string) string {
	if last := o.why(); last != "" {
		return why + ": " + last
	}

	return why
}

// loginFailed is a read of the login shell's environment that failed. why says how, such as "ended with exit status 1:
// <the last line it printed>".
type loginFailed struct {
	shell, why string
}

func (e *loginFailed) Error() string {
	return fmt.Sprintf("the login shell %s %s", e.shell, e.why)
}

// inLogin makes l, as readLogin read it, r's environment. It replaces r's git and claude with those on the PATH of l.
// Each process r starts then inherits l's environment.
func (r *Repo) inLogin(l login) {
	r.env, r.git = l.env, l.git
	r.claude = newClaude(l.env, r.store.dir)
}

// daemonLook reads the login shell's environment, as readLogin does, when r's environment holds DaemonVar. It makes
// the read r's environment, as inLogin does. It answers nil then, and nil with no DaemonVar. Otherwise, it answers
// readLogin's error.
func (r *Repo) daemonLook(ctx context.Context) error {
	if envValue(r.env, DaemonVar) == "" {
		return nil
	}

	l, err := readLogin(ctx, r.top, r.env)
	if err != nil {
		return err
	}

	r.inLogin(l)
	return nil
}
