<h1 align="center">
  <img src="docs/icon-tile.svg" alt="" width="128"><br>
  kiln
</h1>

kiln maintains a codebase from your laptop. It builds the specs you approve, fixes the bugs you file, and runs checks on
a schedule. Each piece of work is a Claude Code session, and lands on main once your project's checks pass.

**kiln runs on macOS, in the terminal [Rex](https://www.superlogical.com/rex).** Each session runs in a tab of Rex,
where you can watch it, answer it and take it over. You also need [Claude Code](https://code.claude.com/docs), logged
in, git 2.45 or newer, and an ordinary clone of a git repository, neither bare nor a submodule, whose main branch is
named `main`. Sessions count against your Claude plan, like any others.

Turn on Remote Control in Rex's Settings, under General. Without it, the board cannot take you to a session's tab.

![The board of a project named shop. A job asks how much a refund may return, and shows its question and answers. The work on a spec waits to be accepted, since it changes a sensitive file. Another job is at work, and three monitors show their last looks.](docs/board.svg)

This is the board, which `kiln` shows. The top lists what waits on you, what is at work, how your monitors do and what
landed. The rest shows what you select. Of a job at work, that is its task: the spec, the bug's report, or what its
monitor found. Below stands the status line of its session, as you set that up in Claude Code. Once the session asks you
something, its tab takes that place until you answer. The foot names the keys that act on what you select. A Claude
Code session that you started in the repository yourself is listed too, while it works or asks you something, and the
[coordinator](#decide-what-to-build-with-a-coordinator) for as long as it is open. Beside how long a job has run
stands what it has [cost](#what-the-work-costs) so far.

LATELY holds the last 25 jobs that are over. To find any other, press `/` and type a part of its name, or its kind:
`spec`, `bug` or the name of a monitor. The whole list then shows only what has that, and what waits on you. Return has
the keys act on what you found, and `esc` brings everything back.

`s` shows the task of a job at work over the whole board. `e` shows the diff of work that waits for you, or that landed,
however long ago. It opens with the list of its files over it: `↑` and `↓` go to one, `⏎` reads on there, and `e` opens
the list again. Where git's settings name [delta](https://dandavison.github.io/delta/) as the pager, the diff looks as
`git diff` has it look. In each text on the board, `d` and `u` scroll by half a page, and `space` and `b` by a page. In
a diff or a spec, `/` searches, `n` and `N` go from match to match, and `q` goes back to the list. `?` lists all keys.

## Install

With Go, install kiln and put Go's programs on your PATH:

```sh
go install github.com/fwilkerson/kiln/cmd/kiln@latest
export PATH="$PATH:$(go env GOPATH)/bin"        # add this line to ~/.zprofile too
```

Or take a built binary, for an Apple M-series Mac. On an Intel Mac, write `amd64` for `arm64`:

```sh
curl -fsSL https://github.com/fwilkerson/kiln/releases/latest/download/kiln_darwin_arm64.tar.gz | tar -xz
sudo mkdir -p /usr/local/bin
sudo mv kiln_darwin_arm64/kiln /usr/local/bin/
```

Sessions and checks get the PATH of a login shell, which `~/.zprofile` sets and `~/.zshrc` does not. Have this print a
path for each program, and add those that your gate needs, such as `go`:

```sh
zsh -lc 'command -v claude rex git'
```

If one is missing, add its directory to the PATH in `~/.zprofile`, as above for Go.

In zsh, the tab key can complete kiln's commands, and the names of specs, jobs and monitors that each can take now. Add
this line at the end of `~/.zshrc`, and open a new tab:

```sh
source <(kiln zsh)
```

To upgrade, install kiln again. A project holds the plugin of the kiln that set it up. Where that is older than yours,
the board says to run `kiln init` there, and to commit what it writes. Where it is newer, as after a teammate upgraded,
the board says to upgrade yours. `kiln help` ends with your version.

## Set up your project

In your repository, with `main` checked out:

```sh
kiln init
```

Next, name your gate in `.kiln/kiln.json`: the commands that must pass before any work lands. Until you do, it fails,
and nothing lands. A good gate has the checks that your CI runs. Before them, it installs all that they need, since it
starts from only what git holds. For a Node project, it may be:

```json
{
  "gate": ["npm ci", "npm run lint", "npm test"],
  "review": ["/code-review medium"]
}
```

Then commit what `kiln init` wrote. `--force` adds it also where git ignores `.claude/`:

```sh
git add --force .kiln/kiln.json .kiln/monitors .claude/skills/kiln
git commit -m "chore: set up kiln"
```

## Your first fix

Run `kiln` in a tab of Rex to open the board, and leave it open. In a second tab, tell Claude about a bug you know of:

```sh
claude "/kiln:bug the last page of a list is lost when it is not full"
```

If it asks whether you trust the folder, say yes: kiln's skills load only then. Claude reproduces the bug, and
commits a report to `bugs/`. Once it has, start the fix right there in Claude:

```text
! kiln run bugs
```

Now watch the board. A session opens in a tab beside your own on this repository, writes a failing test, fixes the bug
and has its work reviewed. When your gate passes, the fix lands on `main`, and the report goes with it. The board lists
it under LATELY. If the session needs you first, it shows up under WAITS ON YOU: select it and press return to go to
its tab.

To skip that last command from now on, run `kiln on bugs`. The bugs monitor then looks every hour by itself, even with
the board closed, so filing a bug is all it takes. `kiln off bugs` stops it.

## What lands, and what waits for you

Builds of specs land by themselves, and so does the work of every monitor, such as the fix of a bug. Before that, kiln
checks that the work is committed and that its session has heard what each review found. In a checkout of its own, it
then puts the commits on `main`, runs the gate, and, for a fix, runs the monitor's check again. What fails goes back to
the session, whose own worktree kiln never changes. No session's word stands in for any of these.

What a session adds once you told it more, or once its spec or report changed, needs your reviews too, and one run of
each is enough for all of it. An answer to a question of the session is such a word too. Fixes of what a review found
need no other, and neither do repairs of what kiln sent back. kiln cannot tell these from what you asked for. So what a
session commits after your words, or after its branch got the changed spec, counts as new, until a turn ends with
nothing added or a review has seen something new. What follows that review counts as its fixes.

Landing moves your local `main`, and updates its files if you have it checked out. kiln never pushes. The spec or the
bug's report goes from `main` with the work, and the job is over. Its tab closes a minute later, unless you give the
session more to do there. If the spec or the report changed meanwhile, the session first has to read it again. If you
deleted or renamed it, or undid its commit, the work waits for you.

Name the folders and files that you want to see before they change, in `.kiln/kiln.json`:

```json
{
  "gate": ["go vet ./...", "go test ./..."],
  "ask": ["billing/", "internal/auth/token.go"]
}
```

Work that touches one of them waits, also where it changes what a symlink there leads to. The board shows why, and what
the session reports. There, `e` shows the diff, with the sensitive files first, `s` the spec or the bug, and `a`
accepts. If something is wrong, `m` tells the session. One accept lands the work, also where its session first has to
repair it because `main` moved. You are asked again only if the change to those files became another by that, or is
gone, if `main` refused the work, if the spec or the bug's report went from `main` since, if the job had to wait for you
before the repair was done, or if you told the session something since. You can close the board right after an accept:
the work lands all the same.

These wait under WAITS ON YOU. The board and `kiln status` show each job's name, which stands for `<job>` here:

| What waits                                                                                               | What you do                                                                           |
|----------------------------------------------------------------------------------------------------------|---------------------------------------------------------------------------------------|
| Work that changes a file that `"ask"` names                                                              | `kiln accept <job>` lands it                                                          |
| Work that changes `.kiln/` or `.claude/`, such as the gate or a monitor. A build may change its own spec | `kiln accept <job>` lands it                                                          |
| Work of a monitor that you gave `ask: true`                                                              | `kiln accept <job>` lands it                                                          |
| Work whose spec or bug report you deleted from `main`, or renamed                                        | `kiln accept <job>` lands it all the same, and `kiln drop <job>` calls it off         |
| Work that changes a file in which you have uncommitted changes on `main`                                 | commit or undo those changes, then `kiln accept <job>`                                |
| A session that asks you something, or that ended its turn with nothing to land                           | answer it on the board, or in its tab                                                 |
| A session that was closed, or that never started                                                         | press return on it on the board, or `kiln say <job> <words>`: both open its tab again |
| A job that [waits for another](#build-a-spec) which did not land, or that could not start                | the board says how to start it, or to have it wait for another job                    |
| Work that kiln sent back as often as `"rounds": 5` allows, or that failed again with no new commit       | tell the session in its tab how to go on                                              |

`kiln drop <job>` closes a job's tab, and deletes its work.

## Decide what to build with a coordinator

A coordinator is a session of Claude Code for the whole project. You talk through with it what to build. It writes the
specs, starts the jobs that you settled, and answers for what lands. Start it, or go back to it, with:

```sh
kiln coordinate
```

Typed at a shell in Rex, that runs the coordinator right there, and you are back at the prompt once it ends. Anywhere
else, it opens a tab. On the board, `C` goes to its tab. It goes on until you type `/exit` or close the tab. After a
restart of Rex or your Mac, the same command takes up the same conversation.

It hears by itself when a job needs someone, or a monitor breaks. Each such message costs a turn with all that it has in
mind. So what landed, was dropped or had nothing to land comes along with the next message that it gets, such as yours.
By itself, that comes only once no job goes on for a spec, or for one piece of work that someone named to
`kiln run <monitor>`. A job that waits for you does not count as one that goes on. What a monitor started by its own
look never wakes the coordinator as it lands.

`.kiln/coordinating.md` holds what the next coordinator has to know, such as what you decided. The first one writes
and commits it. kiln keeps what you type to a coordinator in `.git/kiln/`, and has it bring that file up to date from
your words as a new one starts, and after a compaction. Above 700 words, kiln tells you and the coordinator that it is
too long.

A coordinator asks before it pushes, releases, installs or accepts work. Say in `.kiln/kiln.json` what it need not ask
for, in prose, and commit that on `main`:

```json
{
  "gate": ["go vet ./...", "go test ./..."],
  "coordinator": {
    "allow": [
      "Accept a job's work with `kiln accept <job>`, where I approved its spec, and the coordinator has read its report and what changed in the files that it waits for",
      "Push main to origin, without force"
    ]
  }
}
```

kiln gives the list to the coordinator, and to Claude Code's
[auto mode](https://code.claude.com/docs/en/auto-mode-config), which would else block some of it. Auto mode goes by a
change from the next session on: end the coordinator, and run `kiln coordinate` again. Until then, kiln tells the
coordinator where the two differ. The list holds for no session but the coordinator's. It lifts neither your
`permissions.deny` nor what auto mode never allows.

A coordinator thinks hard, on Opus 5.6 at the effort `xhigh`, and its own agents at `medium`. Change that for the
project with `"coordinator"` in `.kiln/kiln.json`, or for your Mac alone with these variables, which win over the
project. Each takes effect as the next session starts:

```sh
export KILN_COORDINATOR_MODEL=sonnet
export KILN_COORDINATOR_EFFORT=high
export KILN_COORDINATOR_AGENT_EFFORT=low
```

## Have an agent or a script follow along

The board tells you what goes on. These tell an agent or a script, also while no board is open:

- `kiln wait <job>` follows one job until it is over. It tells each time the job needs you, and how it ended. Its status
  is 0 only where the work landed, and 4 where it was dropped or had nothing to land. For a job that was over before, it
  ends at once.
- `kiln events` follows all jobs until it is stopped, and tells of each job that ends or needs you, and of each
  monitor that broke. It begins with the jobs there are, and with those that ended in the last 10 minutes. With
  `--since 2h`, it goes back further. `--all` adds each other step, such as work that the gate sent back. `--json`
  writes each event as a line of JSON, with the whole report.

Where work lands, waits for your accept or had nothing to land, both print its parts. What stands under KILN SAW is what
kiln and git know by themselves: the gate, the reviews that ran, how many commits came after them, and the size of the
change. The rest is the session's word: what it left open and why, what it built other than asked, and what became of
each find of a review. The board shows the same above the whole report. At a terminal you get a layout with color, or
without where `NO_COLOR` is set. An agent, for which Claude Code sets `AI_AGENT`, and a pipe get it in fewer words.

A line on a question holds the question and its answers, so an agent can answer what you settled already, with
`kiln say <job> <words>`. Where the job asks more than one thing, that prints what is still open, and the last answer
sends all of them off. Where only you can go on, as with a permission, with a question that you skipped or with work to
accept, the line says so. In Claude Code, have the Monitor tool run either, and the session hears each line as it comes.
The tool stops at a time limit, so have it started again then. A coordinator needs none of this.

## What the work costs

The board, `kiln status`, `kiln events` and `kiln wait <job>` tell what each job cost, with the agents that its session
ran. It is what Claude Code says, at list prices, so on a Claude plan you pay something else. A job that has told no
cost yet shows none.

The log in `.git/kiln/log.jsonl` keeps it, one line of JSON for each thing that happened. Ask your coordinator, or any
agent, what the past week cost, and it finds the answer there:

- A line whose `what` is `spent` has in `spentUSD` what a session spent since the line before. So the sum of these is
  the cost of any time. The log gets one at least every ten minutes while a session spends. Each names the `session`,
  its `model` and `effort`, and the `review` that it went to, such as `code-review #2`. Where your session runs a review
  itself, and no agent does, all goes to it until the end of the turn or the next review. A coordinator's has the `kind`
  `coordinator`, and any other names its `job`, and in `from` its monitor or spec.
- A line on how a job stands, such as `landed`, has in `jobTotalUSD` what the job cost up to there.

Claude Code tells the cost only to the command of a status line. So kiln sets one in the sessions that it starts, which
runs yours and prints what that prints. Yours then runs every five seconds, or more often if you set that. If you have
none, you see none, but Claude Code leaves out a hint or two below the input. Where your organization sets the status
line, kiln knows no cost.

## What to know before you leave it running

- Sessions run in Claude Code's [auto mode](https://code.claude.com/docs/en/permission-modes). Each has its own branch
  and worktree, and is told never to push. Where Claude Code would stop to ask you for a permission, a job hears no
  instead, and goes on by another way. That holds also where a `PermissionRequest` hook of yours would allow it. The
  job still asks you what it needs to know. To answer each permission yourself, switch its tab to manual mode with
  shift+tab.
- Your gate and your monitors' checks are shell commands that kiln runs directly, with no permission check. Once such a
  command ends, kiln ends all that it left running, such as a dev server. So start a server in the command that needs
  it.
- A session cannot change which commands its work has to pass, since kiln reads them from `main`. It can change what
  they run, such as a test. Your reviews are there to catch a weakened one.

## Build a spec

A spec says what you want, and how anyone can tell that it works. In Claude Code, `/kiln:spec` writes one with you in
`.kiln/specs/`. Once you approve, it runs `kiln build <spec>`, which commits the spec and starts a session on it. The
build shows that each acceptance test of the spec holds in the real program, and keeps a test only where nothing else
would catch a later break. If it cannot do all that the spec says, it asks you.

While it is at work, you can change the spec, and `kiln build <spec>` tells the session. Once the work passes, it lands
by itself, and the spec goes. The commit that deletes it says how to print it. Work that does not do
what its spec said is a bug, for `/kiln:bug`. Another wish is a new spec, for `/kiln:spec`.

Where a spec needs other work first, say so as you approve it:

```sh
kiln build own-tip --after split-web
```

The job `own-tip` then stands on the board under WAITS FOR OTHERS. Its session starts by itself once `split-web` landed,
from a `main` that holds its work, and builds the spec as it stands there by then. Give `--after` once for each job to
wait for. The same command again changes the order, or starts the job at once where you give none, and
`kiln drop own-tip` calls it off. If `split-web` is dropped, or has nothing to land, `own-tip` waits for you.

To run one job at another effort than its agent's, and leave alone what it waits for, add only that to the command, as
in `kiln build own-tip --effort high` or `kiln run bugs bugs/last-page.md --effort high`.

Some work needs no questions, since what should change is settled and nothing is broken, such as a removal, a rename or
an upgrade. Ask for it with `/kiln:task` and what should change. Claude Code then writes a spec of one page by itself,
starts the session, and tells you what the page says.

## Monitors

A monitor looks for work on a schedule, and starts a session on what it finds. kiln ships six. Each command below
copies one into `.kiln/monitors/`, for you to change and commit. `kiln init` ran the first:

| Command                 | What it does                                                                                                  |
|-------------------------|---------------------------------------------------------------------------------------------------------------|
| `kiln add bugs`         | fixes each report in `bugs/`                                                                                  |
| `kiln add deps`         | raises Go modules, Go itself, tools of mise and GitHub Actions, [all in one job](#dependencies)               |
| `kiln add flaky-go`     | fixes Go tests that fail with the race detector on, each night                                                |
| `kiln add hunt`         | hunts for bugs in what landed lately, each night, and files reports for `bugs` to fix                         |
| `kiln add architecture` | looks each week for where the code is hardest to change, and asks you before a task changes it                |
| `kiln add uncached-go`  | fixes Go tests that run again in each checkout though nothing changed, [each night](#go-tests-that-run-again) |

### Go tests that run again

Each session works in a checkout of its own, and so does the gate. Go can take a test's result over from one to the
next, unless the test opens a file of the module by its path or changes its folder. Such a test passes, so nobody sees
that all of them wait for it. The monitor `uncached-go` finds the packages with such tests, and one session fixes them.

It is worth adding to a Go project whose tests take more than a few seconds, and whose gate and sessions run them with
`-trimpath`. Without that flag, Go shares no result between checkouts, and the monitor finds nothing that would help.

`kiln uncached` prints those packages now. It tests new clones of what you committed with `go test -trimpath ./...`, and
leaves out a package whose tests take under a second. If your tests need more, name a command in your copy of the
monitor, such as `check: kiln uncached 'make generate && go test -trimpath ./...'`. It has to print what `go test` does
for each package that passes. The check fails where a test does.

### Dependencies

The monitor `deps` looks once a day at `go.mod`, `mise.toml` and `.github/workflows/` at the top of your repository, and
passes over those you do not have. One job raises all that is due:

- A version is due once it has been out for 7 days, so that others meet a bad or hijacked release first. Go goes to a
  new minor version too, such as from 1.27 to 1.28.
- A version that fixes a known vulnerability is due at once. For Go code, that is one in a function that your code
  calls, as govulncheck finds it. For a tool, it is any that `mise audit` lists.

Where a raise breaks the project and the session cannot adapt the code, it asks you. What you have it leave out, it
notes with the reason in `.kiln/left-out.json`, and that waits for your accept. The monitor finds it again once a newer
version is due, or a vulnerability affects the project.

To have the same job raise more, write a command that prints a line for each thing that is out of date, such as
`postgres 18.2 (versions.txt has 18.1)`, and name it in your copy of the monitor: `check: kiln deps ./tools/outdated`.
The rest of the check stays kiln's, and gets better as you upgrade kiln.

`kiln deps` prints what is due now. It does not look at these:

- modules that only other modules require, unless your code reaches a vulnerability in one, and modules that `go.mod`
  replaces
- actions that have no releases on GitHub, that a branch names, or that a commit names which has neither a tag nor its
  version in a comment beside it
- tools for which mise does not know when a version came out, unless it fixes a vulnerability
- vulnerabilities of actions

A Go module is as old as its commit says, since Go's module proxy tells no other date. GitHub answers 60 questions an
hour without a login. If you have many actions, or private ones, set `GH_TOKEN` in `~/.zprofile`.

### Write your own

A monitor is one Markdown file, named for the monitor. It holds settings, comments that start with `#`, and below them
what a session is told. This one does what your TODO comments ask. Save it as `.kiln/monitors/todos.md`:

```markdown
---
# Does what each TODO comment in the Go code asks, two at a time.
check: git grep -I 'TODO' -- '*.go' || true
every: 24h
each: line
sessions: 2
agent: kiln:fixer
---
Do what this TODO comment asks, and delete the comment:

{{found}}
```

Commit it on `main`, since kiln reads monitors only there. Until you do, the board lists the file as not on main.
`kiln run todos` has it look now, and `kiln on todos` has it look once a day. In the prompt, `{{found}}` stands for what
the check found. kiln adds that the session has to commit its work, and how that lands.

The check decides what is work:

- It prints what needs work, and nothing when all is well. If it exits with another status than 0, kiln takes it for
  broken. `git grep` does so when it finds nothing, hence the `|| true`.
- A pipe fails if any command in it does, in your gate too. That includes one that the next command cut off, since it
  had read enough. So have the last command read all: write `sed -n 1p` for `head -1`, and `grep` for `grep -q`. After
  `!` or `if`, kiln cannot tell you of it: a gate of `! git log | grep -q WIP` may pass though `grep` found one.
- It is a command for `sh`, and runs in a clean checkout of `main`, so it sees only what you committed.
- After a session's work, it runs again. The work lands only once the check no longer finds what the session was given:
  its own line if you set `each: line`, and otherwise anything at all.
- kiln knows a piece of work by the text that the check printed. So print nothing that changes by itself, such as a line
  number or a date, or kiln takes old work for new.
- `KILN_SINCE` holds a commit of `main`, for a check that looks only at what came after it. It moves on once sessions
  were told all that a look found. Name it in the check itself, not only in a script that the check runs. It is empty
  the first time and on a session's work.
- When the monitor looks by itself, the check finds only programs on the PATH of a login shell, as [Install](#install)
  says.

Each setting is one line, and kiln reads its value as it stands, without quotes around it. All are optional:

| Setting                           | What it does                                                                                                                                                                                                                                                                                                             |
|-----------------------------------|--------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `check: git ls-files 'bugs/*.md'` | finds the work. Without a check, each look starts a session on the prompt                                                                                                                                                                                                                                                |
| `every: 24h`                      | the time between two looks, such as `30m`. It is a day unless you set it                                                                                                                                                                                                                                                 |
| `between: 1-6`                    | the hours of the day when it may look: here, from 1:00 until 6:00. Set `every: 20h` with it, since a look that comes late in one night would make the next come too late. A look that has waited a day for these hours starts at any hour, since a laptop may sleep through them. `kiln run <monitor>` looks at any hour |
| `each: line`                      | starts a session for each line that the check prints. Without it, one session gets everything the check printed                                                                                                                                                                                                          |
| `sessions: 2`                     | how many of those sessions may work at once. It is 1 unless you set it, and more than 1 needs `each: line`                                                                                                                                                                                                               |
| `agent: kiln:fixer`               | the agent that does the work: `kiln:fixer`, which fixes a problem at its source, or one of your own from `.claude/agents/`. The `effort` in the agent's file sets how hard it thinks. Without an agent, plain Claude Code                                                                                                |
| `ask: true`                       | has the work wait for you before it lands                                                                                                                                                                                                                                                                                |
| `recheck: false`                  | lands work without running the check on it again                                                                                                                                                                                                                                                                         |
| `review: false`                   | lands work without a review                                                                                                                                                                                                                                                                                              |

If you drop a job, its monitor leaves that work alone until you have it look with `kiln run <monitor>`.

To pick one piece of work yourself, name the line that the check prints, as in `kiln run bugs bugs/last-page.md`: a
session starts on that alone, however many are at work, and gets any words that you add with its first message. With
`--after <job>`, it starts once the work of that job [landed](#build-a-spec).

A monitor looks by itself once you turn it on, with `kiln on <monitor>` or with `o` on the board, until you turn it off
the same way. `kiln on` and `kiln off` do so for every monitor there is. One that is off looks only with
`kiln run <monitor>`, and then starts only as many sessions as may work at once.

## Settings

kiln reads `.kiln/kiln.json` as `main` holds it, so commit a change to have it count. Only the gate is required:

| Setting                                     | What it does                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                      |
|---------------------------------------------|-----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `"gate": ["go vet ./...", "go test ./..."]` | the commands that must pass before work lands. They run in a checkout of kiln's own, which holds what git does and what earlier gates left in ignored files. So have them install what they need                                                                                                                                                                                                                                                                                                                                                                                  |
| `"review": ["/code-review medium"]`         | the skills that must each have reviewed the work, with their arguments. The session runs them in this order, and fixes what one finds before the next looks. `kiln init` sets this one. Without any, nothing is reviewed                                                                                                                                                                                                                                                                                                                                                          |
| `"ask": ["billing/"]`                       | the folders and files, from the top of the repository, that you want to see before they change. Work that touches one waits for you. The board says so if a name matches nothing on `main`                                                                                                                                                                                                                                                                                                                                                                                        |
| `"rounds": 5`                               | how often kiln sends work back before the job waits for you                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                       |
| `"session": "exec ./my-claude.sh"`          | the shell command that starts a session, in place of Claude Code in auto mode. It gets `KILN_PROMPT`, `KILN_TITLE`, `KILN_AGENT`, `KILN_EFFORT`, its tab in Rex as `KILN_BLOCK` and, to go on with a session, its ID in `KILN_SESSION`. `KILN_SETTINGS` is for the flag `--settings`, or kiln knows neither cost nor status line, a job stops at each permission, and auto mode does not know what a coordinator may do. A coordinator also has `KILN_MODEL`, and the folder of kiln's plugin as `KILN_PLUGIN`, which `--plugin-dir` has to name, or it hears nothing of the jobs |
| `"coordinator": {"effort": "high"}`         | what a coordinator runs on: `"model"`, `"effort"`, and `"agentEffort"` for its own agents. [`"allow"`](#decide-what-to-build-with-a-coordinator) lists what it may do without asking you                                                                                                                                                                                                                                                                                                                                                                                          |

`kiln help` lists every command.

## Work on kiln

With [mise](https://mise.jdx.dev) installed, run these in your clone:

```sh
mise run --locked hooks      # once, and when lefthook.yml names a new hook: git then checks each commit and release tag
mise run --locked check      # every check on every file, as the gate and CI run them
mise run --locked journeys   # kiln in the real Rex and Claude Code, with a script for a model, so it costs no tokens
```

The journeys take seconds, and leave your own tabs and settings alone. Name a commit to try the kiln of that one. The
monitor `journeys` runs them each night once it is on, and a push of a release tag stops where one fails.

To release kiln, choose the version, write the notes in a file outside of the clone, and run this on `main`:

```sh
mise exec --locked -- go tool jig release v1.2.3 /tmp/kiln-v1.2.3.md
```

It pushes `main`, waits for CI, builds the files, pushes the tag, publishes the release, and tries the kiln that is out.
Where it stops, it says what to do. The same command then goes on from there.

`go doc ./internal/landing` tells how work gets from a session to main. The tests hold this page to the code, and
`mise exec -- go test ./internal/board -update` draws the picture of the board anew.

## License

[Apache 2.0](LICENSE).
