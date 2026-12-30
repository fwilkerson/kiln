// Command kiln starts Claude Code sessions that build specs and fix what monitors find. It lands their work on main
// once the project's checks pass. Each session works in a tab of the terminal Rex, where you can watch it and talk to
// it.
//
//	kiln init              # writes .kiln/ and kiln's plugin for Claude Code, for you to commit
//	kiln                   # the board: what waits on you, what is at work, and how the project does
//	kiln build checkout    # a session builds .kiln/specs/checkout.md
//	kiln on                # monitors look for work on their schedule
//
// kiln exits with 2 for a command line it cannot read, and with 1 for a command that fails. kiln wait has one more,
// which the usage names.
package main

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/charmbracelet/x/ansi"
	"github.com/charmbracelet/x/term"

	"github.com/fwilkerson/kiln/internal/board"
	"github.com/fwilkerson/kiln/internal/book"
	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/deps"
	"github.com/fwilkerson/kiln/internal/job"
	"github.com/fwilkerson/kiln/internal/kiln"
	"github.com/fwilkerson/kiln/internal/settings"
	"github.com/fwilkerson/kiln/internal/uncached"
)

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM, syscall.SIGHUP)
	defer stop()

	err := run(ctx, ".", os.Args[1:], os.Stdout)

	var status exitStatus
	switch {
	case errors.As(err, &status):
		os.Exit(int(status))
	case errors.Is(err, errUsage):
		fmt.Fprintln(os.Stderr, "kiln:", err)
		os.Exit(2)
	case err != nil:
		fmt.Fprintln(os.Stderr, "kiln:", err)
		os.Exit(1)
	}
}

const usage = `kiln builds specs and maintains a codebase, with Claude Code sessions in tabs of Rex.

  kiln                    show the board
  kiln status             print the board once
  kiln coordinate         go to the session with which you decide what to build, or start it
  kiln build <spec>       commit .kiln/specs/<spec>.md, and have a session build it, or build what changed in it
                          --after <job> has it wait until the work of that job landed
  kiln run <monitor>      have a monitor look for work now, and start sessions on what it finds
  kiln accept <job>       land work that waits for you, and close its tab
  kiln drop <job>         close a job's tab, and delete its work
  kiln wait <job>         follow one job to its end, and tell each time it needs the developer, and how it ended
  kiln events             follow all jobs, and tell of each that ends or needs the developer, until it is stopped
  kiln say <job> <words>  tell a job's session something, or the session of a tab that kiln status lists
  kiln on [<monitor>]     have each monitor look by itself whenever it is due, or only the one you name
  kiln off [<monitor>]    stop that, for each monitor or for one
  kiln add [<monitor>]    copy a monitor that kiln ships into .kiln/monitors/; or list them
  kiln deps [<command>]   list what is out of date in go.mod, mise.toml and the workflows, and what the command lists
  kiln uncached [<cmd>]   list the Go packages whose tests run again in each new checkout, with go test or your command
  kiln init               write .kiln/, and kiln's plugin into .claude/skills/kiln/; again after an upgrade

To write a spec, type /kiln:spec in Claude Code.

kiln run bugs bugs/x.md <words> starts a session on that report alone, at once and beside any others, and gives it the
words, if any, with its first message. With any other monitor that has each: line, name a line that its check prints.

kiln build and kiln run with a report take --after <job>, once for each job to wait for. The session starts by itself
once the work of all of them landed, on what main holds then. The same command again, with another --after or with none,
changes what it waits for or starts it now. kiln drop calls it off.

Both also take --effort <level>, such as high, for the session of that one job, and leave alone what it waits for.

kiln wait ends with 0 once the work landed, and with 4 where the job was dropped or had nothing to land. So a script can
go on from there. An agent runs kiln wait or kiln events in the background. Claude Code's Monitor tool hears each line
as it comes. Start it again where it stops at its time limit: no job's end is lost if that is soon.

kiln events begins with each job there is, and with those that ended in the last 10 minutes. It takes these:

  --since 2h              begin with what ended in that time
  --all                   tell of each step, such as a gate that passed, and not only of what is over or needs someone
  --json                  write each event as a line of JSON, with the whole report or question

A session and launchd run these:

  kiln done <why>         end a job that has nothing to land
  kiln hook               take an event of a session from Claude Code, on standard input
  kiln statusline         note what a session cost so far, as Claude Code tells it on standard input, and print the
                          status line that you set up yourself
  kiln news               tell the coordinator of each job that needs someone, with how others ended since, and of
                          those alone once no job that someone asked for goes on by itself, until it is stopped
  kiln land <job>         go on with the landing of a job, unless another kiln is at it
  kiln start <job>        start the session of a job that waited for others, once those landed
  kiln tick [<monitor>]   do what is due, once; or what follows as a job of a monitor ends

zsh runs this:

  kiln zsh [<word>...]    print what has the tab key complete kiln's commands; or what may follow the words typed so far
`

var errUsage = errors.New("run kiln help for what each command takes")

// followFormat tells an agent how to hear all that becomes of a job, and takes the job's ID. An agent in another
// project has no other place to read it.
const followFormat = "An agent that has to know what becomes of it runs kiln wait %s in the background. That prints " +
	"a line each time the job needs the developer, goes on after they answered or accepted, and ends once the job is " +
	"over. Claude Code's Monitor tool hears each line as it comes. Start it again where it stops before that.\n"

var commands = map[string]command{
	"": {0, 0, nil, func(ctx context.Context, r *kiln.Repo, _ []string) error {
		return board.Show(ctx, r)
	}},
	"status": {0, 0, nil, func(ctx context.Context, r *kiln.Repo, _ []string) error {
		now, err := r.Now(ctx)
		if err == nil {
			board.Print(os.Stdout, now)
		}

		return err
	}},
	"coordinate": {0, 0, nil, func(ctx context.Context, r *kiln.Repo, _ []string) error {
		did, err := r.Coordinate(ctx)
		if did != "" {
			fmt.Println(did)
		}

		return err
	}},
	"build": {1, 1, (*kiln.Repo).CanBuild, func(ctx context.Context, r *kiln.Repo, args []string) error {
		args, o, err := takeJobFlags(args)
		if err != nil {
			return err
		}

		j, err := r.Build(ctx, args[0], o)
		if err == nil {
			announceJob(args[0], "builds", j)
		}

		return err
	}},
	"run": {1, -1, (*kiln.Repo).CanRun, func(ctx context.Context, r *kiln.Repo, args []string) error {
		args, o, err := takeJobFlags(args)
		if err != nil {
			return err
		}

		if len(args) > 1 {
			j, err := r.RunOne(ctx, args[0], args[1], strings.Join(args[2:], " "), o)
			if err == nil {
				announceJob(args[1], "works on", j)
			}

			return err
		}

		w, err := r.Run(ctx, args[0])
		if err == nil {
			fmt.Printf("%s: %s %s\n", args[0], w.What, w.Note)
		}

		if err == nil && w.What == book.Found {
			fmt.Printf("kiln status lists the job of each session. "+followFormat, "<job>")
		}

		return err
	}},
	"accept": {1, 1, (*kiln.Repo).CanAccept, onJob((*kiln.Repo).Accept)},
	"drop":   {1, 1, (*kiln.Repo).CanDrop, onJob((*kiln.Repo).Drop)},
	"say": {2, -1, (*kiln.Repo).CanSay, func(ctx context.Context, r *kiln.Repo, args []string) error {
		asks, err := r.Say(ctx, args[0], strings.Join(args[1:], " "))
		if asks != "" {
			fmt.Printf("%s got that, and still asks:\n\n%s\n", args[0], asks)
		}

		return err
	}},
	"wait":   {1, 1, (*kiln.Repo).CanWait, wait},
	"events": {0, 4, nil, events},
	"on":     {0, 1, (*kiln.Repo).CanTurnOn, turn((*kiln.Repo).On, "is on, and looks by itself whenever it is due")},
	"off":    {0, 1, (*kiln.Repo).CanTurnOff, turn((*kiln.Repo).Off, "is off, and looks only with kiln run")},
	"add":    {0, 1, (*kiln.Repo).CanAdd, add},
	"init":   {0, 0, nil, initRepo},
	"done": {1, -1, nil, func(ctx context.Context, r *kiln.Repo, args []string) error {
		return r.Done(ctx, os.Getenv("KILN_JOB"), strings.Join(args, " "))
	}},
	"hook": {0, 0, nil, func(ctx context.Context, r *kiln.Repo, _ []string) error {
		if id := os.Getenv("KILN_JOB"); id != "" {
			return r.Hook(ctx, id, os.Stdin, os.Stdout)
		}

		return r.HookCoordinator(ctx, os.Stdin, os.Stdout, func(ended []book.Event) string {
			return board.News(ended, 9000, r.KeepNews) // Claude Code puts more than 10,000 characters in a file
		})
	}},
	"news": {0, 0, nil, func(ctx context.Context, r *kiln.Repo, _ []string) error {
		return r.News(ctx, func(events []book.Event) error {
			// Claude Code passes on 3000 characters of what comes at once.
			_, err := fmt.Println(board.News(events, 2900, r.KeepNews))

			return err
		})
	}},
	"land": {1, 1, nil, func(ctx context.Context, r *kiln.Repo, args []string) error {
		return r.Land(ctx, args[0])
	}},
	"start": {1, 1, nil, func(ctx context.Context, r *kiln.Repo, args []string) error {
		return r.StartQueued(ctx, args[0])
	}},
	"tick": {0, 1, nil, func(ctx context.Context, r *kiln.Repo, args []string) error {
		if len(args) > 0 {
			return r.Follow(ctx, args[0])
		}

		return r.Tick(ctx)
	}},
	// run does these by itself. zsh works outside of a repository too, and your own status line needs no kiln. deps and
	// uncached are about the checkout that they run in, which may be a worktree, and need none that kiln can work in.
	"deps":       {0, 1, nil, nil},
	"statusline": {0, 0, nil, nil},
	"uncached":   {0, 1, nil, nil},
	"zsh":        {0, -1, nil, nil},
}

// exitStatus is an error that has kiln exit with this status and print nothing more, since the command has said all
// there is to say.
type exitStatus int

// landedNothing is what kiln wait ends with where the work did not land.
const landedNothing exitStatus = 4

// command runs with the words after its name. least and most bound how many it takes, and most < 0 is no bound. names
// lists what the first of them can be now, or is nil for a command that takes no name from a person.
type command struct {
	least, most int
	names       func(r *kiln.Repo, ctx context.Context) ([]kiln.Choice, error)
	run         func(ctx context.Context, r *kiln.Repo, args []string) error
}

func (e exitStatus) Error() string { return fmt.Sprintf("it ended with %d", int(e)) }

func add(_ context.Context, r *kiln.Repo, args []string) error {
	if len(args) == 0 {
		fmt.Println("kiln ships " + strings.Join(kiln.Shipped(), ", "))
		return nil
	}

	file, err := r.Add(args[0])
	if err == nil {
		fmt.Printf("wrote %s: read it, change what you like, and commit it. Then kiln on %s has it look\n", file,
			args[0])
	}

	return err
}

// announceJob says what became of the work that a person or an agent named, now that j is its job. does is what the
// session does with it.
func announceJob(work, does string, j *job.Facts) {
	at := ""
	if j.Effort != "" && !j.EffortWaits() {
		at = " at the effort " + j.Effort
	}

	if j.State == job.Queued && len(j.After) > 0 {
		var after []string
		for _, a := range j.After {
			after = append(after, a.ID)
		}

		fmt.Printf("%s: a session %s it by itself%s, in the tab %s, once this landed: %s. The board shows the "+
			"developer what waits. "+followFormat, work, does, at, j.ID, strings.Join(after, ", "), j.ID)

		return
	}

	if j.State == job.Working || j.State == job.Queued {
		fmt.Printf("%s: a session %s it%s, in the tab %s. ", work, does, at, j.ID)
	} else { // it may be stuck, and only got another effort
		fmt.Printf("%s has a job already%s, which is %s, in the tab %s. ", work, at, j.State, j.ID)
	}

	fmt.Printf("The board shows the developer how it goes. "+followFormat, j.ID)

	if j.EffortWaits() {
		fmt.Printf("It has the effort %s from the next time that its session opens. To have that now, close its tab, "+
			"and press return on %s on the board, or run kiln say %s <words>.\n", j.Effort, j.ID, j.ID)
	}
}

// asksForHelp is whether a command line asks for the usage, which also shows kiln's version. It looks for -h and --help
// among all the words. For a command that takes free text, such as kiln say, it looks only at those before the text,
// which may hold them.
func asksForHelp(args []string) bool {
	names := args
	if commands[first(args)].most < 0 {
		names = args[:min(2, len(args))]
	}

	if first(args) == "run" { // its text comes after a monitor and what that finds
		names = args[:min(3, len(args))]
	}

	return slices.Contains([]string{"help", "version", "--version"}, first(args)) ||
		slices.Contains(names, "-h") || slices.Contains(names, "--help")
}

// eventText is an event as its reader takes it: a layout for a person at a terminal, without color where the
// environment asks for none, and [board.Text] for all else. columns is the width of the terminal, if there is one.
func eventText(e book.Event, terminal bool, columns int, env func(string) string) string {
	switch {
	case !terminal || env("AI_AGENT") != "":
		return board.Text(e)
	case env("NO_COLOR") != "" || env("TERM") == "dumb":
		return ansi.Strip(board.Layout(e, columns))
	}

	return board.Layout(e, columns)
}

// events prints what happens until it is stopped.
func events(ctx context.Context, r *kiln.Repo, args []string) error {
	flags := flag.NewFlagSet("events", flag.ContinueOnError)
	flags.SetOutput(io.Discard) // the error says what is wrong
	since := flags.Duration("since", 10*time.Minute, "")
	all := flags.Bool("all", false, "")

	asJSON := flags.Bool("json", false, "")
	err := flags.Parse(args)
	if err == nil && flags.NArg() > 0 {
		err = fmt.Errorf("it takes no %q", flags.Arg(0))
	}

	if err != nil {
		return fmt.Errorf("kiln events: %w: %w", err, errUsage)
	}

	lines := json.NewEncoder(os.Stdout)
	lines.SetEscapeHTML(false)

	return r.Events(ctx, time.Now().Add(-*since), *all, func(e book.Event) error {
		if *asJSON {
			return lines.Encode(e)
		}

		return show(e)
	})
}

func first(args []string) string {
	if len(args) == 0 {
		return ""
	}

	return args[0]
}

// initRepo writes kiln's files into the repository, and prints what the developer does next.
func initRepo(ctx context.Context, r *kiln.Repo, _ []string) error {
	wrote, err := r.Init()
	if err != nil {
		return err
	}

	fmt.Printf("wrote %s\n\n", strings.Join(wrote, ", "))

	if slices.Contains(wrote, settings.File) {
		fmt.Println("Next, name your gate in .kiln/kiln.json: the commands that must pass before any work lands.")
		fmt.Println("Until you do, it fails, and nothing lands. A good gate has:")
		fmt.Println("  the installation of all that its checks need, since it starts from only what git holds")
		fmt.Print("  the checks that CI runs\n\n")
	}

	fmt.Printf("Read what kiln init wrote, and commit it on main:\n  %s\n\nThen:\n", r.ToCommit(wrote...))
	fmt.Println("  claude, once, to trust this folder. Claude Code uses no plugin of a folder before that")
	fmt.Println("  kiln coordinate starts a session with which you decide what to build, and which starts the jobs")
	fmt.Println("  /kiln:spec in Claude Code writes a spec with you, and /kiln:bug files a bug")
	fmt.Println("  /kiln:task starts work where what should change is settled, such as a rename")
	fmt.Println("  kiln on has the monitors look for work, and kiln add lists more of them")
	fmt.Println("  kiln shows the board")

	return nil
}

// list prints what a check finds in the checkout that holds dir, with a line for each. The check may take a command of
// the project's.
func list(ctx context.Context, dir string, args []string, out io.Writer,
	find func(ctx context.Context, dir, command string) ([]string, error)) error {
	lines, err := find(ctx, dir, first(args))
	for _, line := range lines {
		fmt.Fprintln(out, line)
	}

	return err
}

// onJob is a command that does something with the job it names, as that is now.
func onJob(do func(*kiln.Repo, context.Context, job.Facts) error) func(context.Context, *kiln.Repo, []string) error {
	return func(ctx context.Context, r *kiln.Repo, args []string) error {
		j, err := r.Job(args[0])
		if err != nil {
			return err
		}

		return do(r, ctx, j)
	}
}

// open opens the repository that holds a folder, for a command.
func open(ctx context.Context, dir, command string) (*kiln.Repo, error) {
	if command == "off" {
		return kiln.Find(ctx, dir) // launchd may still run kiln tick where kiln can no longer work
	}

	return kiln.Open(ctx, dir)
}

// parse finds the command that a command line names, and the words that it runs with.
func parse(args []string) (c command, rest []string, err error) {
	name := first(args)
	c, ok := commands[name]
	if !ok {
		return c, nil, fmt.Errorf("no command is named %s: %w", name, errUsage)
	}

	rest = args[min(1, len(args)):]
	words := rest

	if name == "build" || name == "run" {
		var o kiln.Order
		if words, o, err = takeJobFlags(rest); err != nil {
			return c, nil, err
		}

		if name == "run" && len(words) == 1 && (len(o.After) > 0 || o.Effort != "") {
			return c, nil, fmt.Errorf("--after and --effort are for one piece of work, so name its report too, as in "+
				"kiln run bugs bugs/x.md: %w", errUsage)
		}
	}

	if len(words) < c.least || c.most >= 0 && len(words) > c.most {
		return c, nil, fmt.Errorf("kiln %s takes other words than %q: %w", name, rest, errUsage)
	}

	return c, rest, nil
}

func run(ctx context.Context, dir string, args []string, out io.Writer) error {
	if asksForHelp(args) {
		fmt.Fprintf(out, "%s\nThis is kiln %s.\n", usage, kiln.Version())
		return nil
	}

	c, rest, err := parse(args)
	if err != nil {
		return err
	}

	// A session may be in another repository as it ends its turn.
	if name := first(args); slices.Contains([]string{"hook", "done", "news", "statusline"}, name) {
		dir = cmp.Or(os.Getenv("KILN_REPO"), dir)
	}

	switch first(args) {
	case "statusline":
		return statusLine(ctx, dir, out)
	case "zsh":
		return complete(ctx, dir, rest, out)
	case "deps":
		return list(ctx, dir, rest, out, deps.Find)
	case "uncached":
		return list(ctx, dir, rest, out, uncached.Find)
	}

	r, err := open(ctx, dir, first(args))
	if err != nil {
		return err
	}

	r.Waits = func(what string) { fmt.Fprintln(os.Stderr, "kiln:", what) }

	return c.run(ctx, r, rest)
}

// show prints an event: as a layout with color for a person at a terminal, and in fewer words for all else that reads
// it. Claude Code sets AI_AGENT for the commands of an agent, which may run in a terminal too.
func show(e book.Event) error {
	columns, _, err := term.GetSize(os.Stdout.Fd())
	_, err = fmt.Println(eventText(e, err == nil, columns, os.Getenv))

	return err
}

// statusLine is [kiln.StatusLine] for the session that this runs in. It ends as the developer's own command does.
func statusLine(ctx context.Context, dir string, out io.Writer) error {
	unnoted, err := kiln.StatusLine(ctx, dir, os.Getenv("KILN_JOB"), os.Stdin, out)
	if unnoted != nil {
		fmt.Fprintln(os.Stderr, "kiln: it cannot note what this session costs, or its status line:", unnoted)
	}

	if ended, ok := errors.AsType[*exec.ExitError](err); ok {
		return exitStatus(ended.ExitCode())
	}

	return err
}

// takeJobFlags takes each --after with its job, and --effort with its level, from the words of a command. They may
// stand anywhere among them.
func takeJobFlags(args []string) (words []string, o kiln.Order, err error) {
	for i := 0; i < len(args); i++ {
		flag, value, joined := strings.Cut(args[i], "=")
		if flag != "--after" && flag != "--effort" {
			words = append(words, args[i])
			continue
		}

		if !joined {
			if i++; i < len(args) {
				value = args[i]
			}
		}

		switch {
		case flag == "--effort":
			if err := claude.CheckEffort(value); err != nil {
				return nil, kiln.Order{}, fmt.Errorf("--effort: %w: %w", err, errUsage)
			}

			o.Effort = value
		case value == "" || strings.HasPrefix(value, "-"):
			return nil, kiln.Order{}, fmt.Errorf("--after takes the name of a job: %w", errUsage)
		default:
			o.After = append(o.After, value)
		}
	}

	return words, o, nil
}

// turn is a command that turns a monitor on or off, or each of them, and says what that one does then.
func turn(
	do func(*kiln.Repo, context.Context, string) error, does string,
) func(context.Context, *kiln.Repo, []string) error {
	return func(ctx context.Context, r *kiln.Repo, args []string) error {
		err := do(r, ctx, first(args))
		if err == nil {
			fmt.Printf("%s %s\n", cmp.Or(first(args), "each monitor"), does)
		}

		return err
	}
}

// wait prints each thing that a job needs the developer for, and then what it came to.
func wait(ctx context.Context, r *kiln.Repo, args []string) error {
	e, err := r.Wait(ctx, args[0], show)
	if err == nil {
		err = show(e)
	}

	if err == nil && e.What != string(job.Landed) {
		return landedNothing
	}

	return err
}
