package kiln

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"syscall"

	"github.com/fwilkerson/kiln/internal/git"
	"github.com/fwilkerson/kiln/internal/proc"
)

// Doctor prints each problem kiln's commands would refuse or fail on, in the project as its working tree holds it. Each
// names its fix. Doctor reads kiln.json, and refuses it as every kiln command would. It reads the build, verify and
// audit agents as kiln queue reads them. It reads the reviewers as kiln init does, with each reviewer's link in
// .claude/agents/. It reads each file kiln init recorded, for a conflict it left there. It reads each monitor under
// .kiln/monitors/ as kiln monitor run reads it at main's tip. It reads the files git would commit there, and agent.md
// and verify.md as the fix's sessions read them. Where a command of kiln.json starts with a path, such as the notify
// command, Doctor reads the script there. It needs the branch main, a claude on the PATH, and a pre-commit hook that
// runs kiln precommit. With a monitor, it notes when no launchd job runs in a checkout of the repository. With a
// monitor, it also reads the login shell's environment as a look of kiln monitor daemon does. It starts the shell from
// what launchd gives a job: HOME, USER, LOGNAME, SHELL, and the PATH /usr/bin:/bin:/usr/sbin:/sbin. A read that fails
// is a problem. It notes each program the daemon finds elsewhere than this terminal does. Those are claude, and each
// program a command of kiln.json runs by name. It runs each command of writablePathCommands with sh -c, once in each
// environment. It notes where the two print differently. Each such run is bounded by kiln.json's timeout. In the
// daemon's environment, a command may reach the network, as the daemon's own run would. A go env without
// GOTOOLCHAIN=local may fetch a toolchain there. With a name, Doctor reads that spec as kiln queue would, but not its
// Status. It notes each key of kiln.json that differs from main's, which kiln acts on. Doctor writes nothing of kiln's,
// and calls no model. It fails when it found a problem.
func (r *Repo) Doctor(ctx context.Context, name Spec, out io.Writer) error {
	d, err := r.diagnose(ctx, name)
	if err != nil {
		return err
	}

	for _, why := range d.found {
		fmt.Fprintln(out, why.String())
	}

	for _, note := range d.notes {
		fmt.Fprintln(out, "note: "+note)
	}

	if len(d.found) > 0 {
		return fmt.Errorf("found %s", plural(len(d.found), "problem"))
	}

	fmt.Fprintln(out, "found no problem")
	return nil
}

// diagnosis is what Doctor found: each problem, and each note, which is no problem.
type diagnosis struct {
	found refusals
	notes []string
}

// diagnose finds each problem and note Doctor prints. It answers an error only when kiln could not read a file or
// run git.
func (r *Repo) diagnose(ctx context.Context, name Spec) (diagnosis, error) {
	var d diagnosis
	raw, found, err := r.workingTree().read(ctx, configFile)
	if err != nil {
		return d, err
	}

	monitors, err := r.workingMonitors(ctx)
	if err := d.found.add(err); err != nil {
		return d, err
	}

	var c config
	readable := false
	if found {
		c, readable = d.config(raw)
	} else {
		d.found = append(d.found, refusal{"the working tree holds no " + configFile, initHint})
	}

	if readable {
		if err := r.diagnoseProject(ctx, c, monitors, &d); err != nil {
			return d, err
		}
	}

	refused, err := r.diagnoseSpec(ctx, c, name, monitorNames(monitors))
	if err != nil {
		return d, err
	}

	d.found = append(d.found, refused...)

	if err := r.diagnoseMain(ctx, raw, readable, &d); err != nil {
		return d, err
	}

	return d, r.diagnoseTools(ctx, c, len(monitors) > 0, &d)
}

// config reads raw, the working tree's kiln.json, and adds its refusals to d. It answers false for a file kiln cannot
// read, which then has nothing more to check.
func (d *diagnosis) config(raw []byte) (config, bool) {
	c, err := parseConfig(raw)
	if u, ok := errors.AsType[unreadable](err); ok {
		d.found = append(d.found, u.refusals...)
		return c, false
	}

	// parseConfig's only other error is its refusals.
	_ = d.found.add(err)
	return c, true
}

// diagnoseProject adds to d what kiln queue refuses in c and the agents' files. It adds what kiln init refuses in the
// reviewers, and each conflict kiln init left in a file it recorded. It adds what kiln monitor run refuses in each of
// monitors. It adds each agent.md or verify.md that a fix's session could not read. It adds each script of
// kiln.json's commands that is missing, or not executable.
func (r *Repo) diagnoseProject(ctx context.Context, c config, monitors []monitorDir, d *diagnosis) error {
	tree := r.workingTree()
	refused, err := c.readiness(ctx, tree)
	if err != nil {
		return err
	}

	d.found = append(d.found, refused...)
	reviewers, err := r.reviewers()
	if err := d.found.add(err); err != nil {
		return err
	}

	d.found = append(d.found, r.reviewerLinks(reviewers)...)

	conflicts, err := initConflicts(ctx, tree)
	if err != nil {
		return err
	}

	d.found = append(d.found, conflicts...)
	for _, dir := range monitors {
		m, err := c.readDir(ctx, tree, dir)
		if err := d.found.add(err); err != nil {
			return err
		}

		for _, file := range m.agentFiles() {
			_, err := tree.agent(ctx, m.path(file), "write it")
			if err := d.found.add(err); err != nil {
				return err
			}
		}
	}

	d.found = append(d.found, c.scriptRefusals(r.top)...)
	return nil
}

// reviewerLinks refuse each of files, reviewers' files in .kiln/reviewers/, whose link in .claude/agents/ reaches
// another file. /shape would run that file in the reviewer's place.
func (r *Repo) reviewerLinks(files []string) refusals {
	var refused refusals
	for _, f := range files {
		at := filepath.Join(r.top, ".claude", "agents", f)
		target, err := os.Readlink(at)
		if err != nil || sameFile(at, filepath.Join(r.top, kilnDir, "reviewers", f)) {
			continue
		}

		refused = append(refused, refusal{fmt.Sprintf(".claude/agents/%s links to %s, not %s/reviewers/%s, so /shape "+
			"runs another file", f, target, kilnDir, f), "remove the link, then run kiln init, which links the reviewer"})
	}

	return refused
}

// initConflicts refuse each file recordedFiles names that f holds with a conflict's marker. A record kiln cannot read
// is refused too.
func initConflicts(ctx context.Context, f files) (refusals, error) {
	raw, found, err := f.read(ctx, initFile)
	if err != nil || !found {
		return nil, err
	}

	rec, err := parseInit(raw)
	if err != nil {
		return refusals{{err.Error(), "restore it from git, as kiln init wrote it"}}, nil
	}

	var refused refusals
	for _, file := range recordedFiles(rec) {
		raw, _, err := f.read(ctx, file)
		if err != nil {
			return nil, err
		}

		refused = append(refused, conflictIn(string(raw)).about(file)...)
	}

	return refused, nil
}

// recordedFiles are the files rec records, by path from the checkout's top. They are each default, and each file of a
// monitor kiln monitor add wrote. They leave out the agents' files and the monitors' role files, whose readers refuse a
// marker themselves.
func recordedFiles(rec initRecord) []string {
	var files []string
	for _, name := range slices.Sorted(maps.Keys(rec.Files)) {
		if path.Dir(name) != "agents" {
			files = append(files, path.Join(kilnDir, name))
		}
	}

	for _, name := range slices.Sorted(maps.Keys(rec.Monitors)) {
		for _, f := range slices.Sorted(maps.Keys(rec.Monitors[name].Files)) {
			if !slices.Contains(roleFiles, f) {
				files = append(files, monitor{Name: name}.path(f))
			}
		}
	}

	return files
}

// workingMonitors lists each monitor's directory under .kiln/monitors/ in the working tree, by name, with each file
// git would commit there. Those are the files git tracks, and those it does not ignore. It refuses each file directly
// under .kiln/monitors/, as monitorDirs does in a commit.
func (r *Repo) workingMonitors(ctx context.Context) ([]monitorDir, error) {
	out, err := plainGit(ctx, r.top, proc.Git.Env(r.env), "ls-files", "-z", "--cached", "--others",
		"--exclude-standard", "--", monitorsDir+"/")
	if err != nil {
		return nil, err
	}

	var dirs []monitorDir
	var refused refusals
	for p := range strings.SplitSeq(out, "\x00") {
		name, file, inside := strings.Cut(strings.TrimPrefix(p, monitorsDir+"/"), "/")
		at := filepath.Join(r.top, filepath.FromSlash(p))
		switch _, err := os.Lstat(at); {
		// git lists a file it tracks that the working tree deleted.
		case p == "", err != nil:
		case !inside:
			refused = append(refused, strayMonitor(name))
		default:
			dirs = withFile(dirs, Spec(name), file, slices.Contains(roleScripts, file) && !proc.Executable(at))
		}
	}

	return dirs, refused.err()
}

// withFile adds file to the directory of dirs named name, which it adds when dirs lacks it. plain says file is a
// script kiln runs that is not executable. The caller may pass the files of all directories in any order.
func withFile(dirs []monitorDir, name Spec, file string, plain bool) []monitorDir {
	i := slices.IndexFunc(dirs, func(d monitorDir) bool { return d.name == name })
	if i < 0 {
		i = len(dirs)
		dirs = append(dirs, monitorDir{name: name})
	}

	d := &dirs[i]
	d.files = append(d.files, file)
	if plain {
		d.plain = file
	}

	return dirs
}

// monitorNames are the names of monitors.
func monitorNames(monitors []monitorDir) []string {
	names := make([]string, len(monitors))
	for i, m := range monitors {
		names[i] = string(m.name)
	}

	return names
}

// diagnoseSpec answers what kiln queue refuses in the working tree's spec name, but its Status. c is the working
// tree's kiln.json, and monitors the names of the working tree's monitors. It answers none for the name "".
func (r *Repo) diagnoseSpec(ctx context.Context, c config, name Spec, monitors []string) (refusals, error) {
	if name == "" {
		return nil, nil
	}

	if refused := name.misnamed(); refused != nil {
		return refused, nil
	}

	spec, found, err := r.workingTree().read(ctx, name.file())
	switch {
	case err != nil:
		return nil, err
	case !found:
		return refusals{{"the working tree holds no " + name.file(), "write it with /shape"}}, nil
	}

	return c.specRefusals(name, spec, monitors), nil
}

// diagnoseMain adds to d what main lacks that kiln reads there. When readable, it notes each key of tree, the working
// tree's kiln.json, that differs from main's.
func (r *Repo) diagnoseMain(ctx context.Context, tree []byte, readable bool, d *diagnosis) error {
	_, held, err := r.git.ShowTip(ctx, mainBranch, configFile)
	switch {
	case errors.Is(err, git.ErrNoBranch):
		d.found = append(d.found, noMainRefusal)
		return nil
	case err != nil:
		return err
	}

	raw, found := held[configFile]
	switch {
	case !found:
		d.found = append(d.found, refusal{"main holds no " + configFile + ", which kiln reads there",
			"commit it to main"})
	case readable:
		if keys := drift(tree, raw); len(keys) > 0 {
			d.notes = append(d.notes, fmt.Sprintf("%s differs from main's in %s: kiln acts on main's, so commit it "+
				"to main to act on yours", configFile, strings.Join(keys, ", ")))
		}
	}

	return nil
}

// drift names, in order, each key whose value differs between kiln.json files a and b. It compares values as JSON
// reads them, so space, and the order of an object's keys, count for nothing. A file that is no JSON object reads as
// one with no keys.
func drift(a, b []byte) []string {
	var x, y map[string]any
	_ = json.Unmarshal(a, &x)
	_ = json.Unmarshal(b, &y)
	keys := slices.Concat(slices.Collect(maps.Keys(x)), slices.Collect(maps.Keys(y)))
	var differ []string
	for _, k := range slices.Compact(slices.Sorted(slices.Values(keys))) {
		if !reflect.DeepEqual(x[k], y[k]) {
			differ = append(differ, k)
		}
	}

	return differ
}

// diagnoseTools adds to d each program kiln runs that is missing: claude, and the pre-commit hook. monitored says that
// the working tree holds a monitor. It then notes when no kiln monitor daemon runs. That is a note, not a problem,
// since the developer may run the monitors by hand. With a monitor, it compares the daemon's environment with r's,
// as diagnoseDaemon does, for c's commands. It answers an error when kiln cannot find the hooks or read daemon.lock.
// It answers diagnoseDaemon's error too.
func (r *Repo) diagnoseTools(ctx context.Context, c config, monitored bool, d *diagnosis) error {
	if _, err := proc.Look(r.env, claudeProgram); err != nil {
		d.found = append(d.found, refusal{err.Error(),
			"install Claude Code, and put the directory that holds " + claudeProgram + " on the PATH"})
	}

	refused, err := r.hookRefusals(ctx)
	if err != nil {
		return err
	}

	d.found = append(d.found, refused...)
	if !monitored {
		return nil
	}

	runs, err := r.daemonRuns()
	if err != nil {
		return err
	}

	if !runs {
		d.notes = append(d.notes, monitorsDir+"/ holds monitors, but no kiln monitor daemon runs in this repository: "+
			"run kiln monitor install, or run kiln monitor daemon")
	}

	return r.diagnoseDaemon(ctx, c, d)
}

// launchdPath is the PATH launchd gives a job.
const launchdPath = "/usr/bin:/bin:/usr/sbin:/sbin"

// diagnoseDaemon reads the login shell's environment as a look of kiln monitor daemon would, from what launchd gives
// a job. A read that fails is a problem. Otherwise, it notes each program of c that the daemon finds at another path
// than r's environment does. It notes each command of writablePathCommands that prints other paths under the daemon.
// It answers an error only once ctx ends, since readLogin answers each other failure as a *loginFailed.
func (r *Repo) diagnoseDaemon(ctx context.Context, c config, d *diagnosis) error {
	given := []string{"PATH=" + launchdPath}
	for _, name := range []string{"HOME", "USER", "LOGNAME", "SHELL"} {
		if value := envValue(r.env, name); value != "" {
			given = append(given, name+"="+value)
		}
	}

	read, err := readLogin(ctx, r.top, given)
	if failed, ok := errors.AsType[*loginFailed](err); ok {
		d.found = append(d.found, refusal{"kiln monitor daemon cannot read your login shell's environment: " +
			failed.Error(), "fix the files " + failed.shell + " -l reads, so it prints its environment"})
		return nil
	}

	if err != nil {
		return err
	}

	fix := "export the variable in a file the login shell " + loginShell(given) + " reads"
	for _, program := range c.programs() {
		daemon, terminal := foundAt(read.env, program), foundAt(r.env, program)
		if daemon != terminal {
			d.notes = append(d.notes, fmt.Sprintf("kiln monitor daemon finds %s %s, and this terminal finds it %s: %s",
				program, daemon, terminal, fix))
		}
	}

	for _, command := range c.WritablePathCommands {
		daemon, terminal := c.prints(ctx, r.top, read.env, command), c.prints(ctx, r.top, r.env, command)
		if ctx.Err() != nil {
			return ctx.Err()
		}

		if daemon != terminal {
			d.notes = append(d.notes, fmt.Sprintf("kiln monitor daemon runs %q of %s's writablePathCommands, "+
				"which %s; in this terminal it %s: %s", command, configFile, daemon, terminal, fix))
		}
	}

	return nil
}

// programs are claude, and each program c's commands run by name, not by a path, in order. Each is named once.
func (c config) programs() []string {
	programs := []string{claudeProgram}
	for _, command := range c.commands() {
		if word := firstWord(command); !strings.Contains(word, "/") {
			programs = append(programs, word)
		}
	}

	slices.Sort(programs)
	return slices.DeleteFunc(slices.Compact(programs), func(word string) bool { return word == "" })
}

// foundAt says where env's PATH holds program: "at" its path, or "on no directory of its PATH".
func foundAt(env []string, program string) string {
	if at, err := proc.Look(env, program); err == nil {
		return "at " + at
	}

	return "on no directory of its PATH"
}

// prints says what command prints, run by sh -c alone, in top, with env. It answers "prints" with the words, or "fails"
// with why.
func (c config) prints(ctx context.Context, top string, env []string, command string) string {
	out, err := c.shell(env).run(ctx, git.Worktree(top), command)
	if err != nil {
		return "fails: " + cmpOr(out.why(), err.Error())
	}

	return "prints " + strings.Join(strings.Fields(out.stdout), " ")
}

// hookRefusals say why no pre-commit hook runs kiln precommit. The hook git runs is missing, runs no kiln, or is not
// executable.
func (r *Repo) hookRefusals(ctx context.Context) (refusals, error) {
	hooks, err := r.hooksDir(ctx)
	if err != nil {
		return nil, err
	}

	hook := filepath.Join(hooks, "pre-commit")
	raw, err := os.ReadFile(hook)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return refusals{{hook + " is missing, so no commit to main runs the gate",
			"run kiln init, which installs it, or names the line to add to your own hook"}}, nil
	case err != nil:
		return nil, err
	}

	runs := bytes.Contains(raw, []byte(hookMark)) || bytes.Contains(raw, []byte(precommitLine))
	return broken(
		rule{!runs, refusal{hook + " does not run the gate", "add this line to it: " + precommitLine}},
		rule{!proc.Executable(hook), refusal{hook + " is not executable, so git skips it", "run chmod +x " + hook}},
	), nil
}

// scriptRefusals say which of c's commands starts with a script the working tree at top lacks, or may not execute. A
// command whose first word holds no slash runs a program on the PATH, which Doctor leaves alone.
func (c config) scriptRefusals(top string) refusals {
	var refused refusals
	var seen []string
	for _, command := range c.commands() {
		script := firstWord(command)
		if !scriptPath(script) || slices.Contains(seen, script) {
			continue
		}

		seen = append(seen, script)
		at := script
		if !filepath.IsAbs(at) {
			at = filepath.Join(top, filepath.FromSlash(script))
		}

		_, err := os.Stat(at)
		refused = append(refused, broken(
			rule{err != nil, refusal{fmt.Sprintf("%s runs %s, which the working tree lacks", configFile, script),
				"write it, or change the command"}},
			rule{err == nil && !proc.Executable(at), refusal{fmt.Sprintf("%s runs %s, which is not executable",
				configFile, script), fmt.Sprintf("run chmod +x %s, and commit it", script)}},
		)...)
	}

	return refused
}

// commands are the commands of c that kiln runs with sh -c: those of gate, writablePathCommands and notify.
func (c config) commands() []string {
	return slices.Concat(c.Gate, c.WritablePathCommands, []string{c.Notify})
}

// scriptPath is whether word, the first of a command, names a script by its path. It holds a slash, and nothing the
// shell would expand, such as ~ or a glob, or unquote.
func scriptPath(word string) bool {
	return strings.Contains(word, "/") && !strings.ContainsAny(word, "$\"'`=\\~*?[{")
}

// firstWord is the first word of command, up to the first space or other character that ends a shell word.
func firstWord(command string) string {
	command = strings.TrimSpace(command)
	if end := strings.IndexAny(command, " \t\n;&|<>()"); end >= 0 {
		return command[:end]
	}

	return command
}

// daemonRuns is whether a kiln monitor daemon runs in any checkout of r's repository: one holds daemon.lock. It opens
// the lock file only to read, so it creates neither the file nor kiln's directory. It answers an error when kiln
// cannot open or lock the file, though the file exists.
func (r *Repo) daemonRuns() (bool, error) {
	f, err := os.Open(filepath.Join(r.store.dir, daemonLock))
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return false, nil
	case err != nil:
		return false, err
	}

	defer f.Close()
	err = syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB)
	if errors.Is(err, syscall.EWOULDBLOCK) {
		return true, nil
	}

	return false, err
}
