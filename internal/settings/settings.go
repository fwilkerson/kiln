// Package settings is what a project tells kiln, in files that it commits to main:
//
//	.kiln/kiln.json        what must pass before work lands, and what waits for the developer: [Config]
//	.kiln/monitors/*.md    what looks for work on a schedule, a file for each: [Monitor]
//	.kiln/specs/*.md       what to build, a file for each
//	bugs/*.md              what to fix, a file for each
//	.kiln/coordinating.md  what the developer decided, for the next coordinator
//
// The last three are for sessions to read, and kiln goes by their paths alone.
//
// Each field of a Config or a Monitor names its key, what the key means, and what kiln does without it. A key that kiln
// does not know is an error, so that a slip in one does not pass for a setting. One in kiln.json keeps all work from
// starting and from landing. One in a monitor takes out that monitor alone, and the error names the keys there are.
//
// [ReadConfig] and [ReadMonitors] read main's last commit, and never a checkout. So no session can change the gate that
// its work must pass, nor what the developer wants to see first. They start no process, since the board looks each
// second.
//
// [Config.Sensitive] and [Under] tell which files wait for the developer, by the key "ask".
//
// The package runs nothing of what it reads, and knows no job. internal/monitor runs the check of a monitor, and says
// when that is due.
package settings

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"

	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/git"
)

// The places of what a project tells kiln, beside its [Monitors].
const (
	File    = ".kiln/kiln.json" // the [Config]
	Specs   = ".kiln/specs"     // a file for each spec
	Reports = "bugs"            // a file for each bug that somebody filed
	// Notes is what a coordinator has to know that nothing else tells. It is for sessions to read.
	Notes = ".kiln/coordinating.md"
)

// Config is .kiln/kiln.json.
type Config struct {
	// Gate holds the commands that must pass before work lands. Each runs by itself, with bash. It has no default, and
	// kiln does no work without one.
	Gate []string `json:"gate"`
	// Ask names folders and files, from the top of the repository. Work that changes any of them, or what a symlink
	// there leads to, waits for the developer. Without it, work waits only for what kiln itself has them see.
	Ask []string `json:"ask"`
	// Review holds the reviews that must each have run on the work, in the order in which a session is to run them.
	// Without any, work needs no review. It has no default, since kiln tells each session that the developer asks for
	// them.
	Review []Review `json:"review"`
	// Rounds is how often kiln sends work back before it waits for the developer. It is 5 by default. Claude Code ends
	// a turn by itself after 8 in a row.
	Rounds int `json:"rounds"`
	// Session is the shell command that starts a session, or goes on with one. It gets KILN_PROMPT, KILN_TITLE,
	// KILN_AGENT, KILN_EFFORT and KILN_SESSION, the ID of the session to go on with. KILN_BLOCK is its tab in Rex, and
	// KILN_SETTINGS what --settings has to get, or kiln does not know what the session costs, a job stops at each
	// permission, and auto mode does not know what a coordinator may do. By default it is [claude.Session], which runs
	// claude in auto mode. For a coordinator it also gets KILN_MODEL, and in KILN_PLUGIN the folder that --plugin-dir
	// has to name, or the session hears nothing of the jobs.
	Session string `json:"session"`
	// Coordinator is how a coordinator thinks, and what it may do unasked. See [Coordinator] for what holds without it.
	Coordinator Coordinator `json:"coordinator"`
}

// Coordinator holds the model and the effort of a coordinator, the effort of the agents that it starts, and what it may
// do. The model and both efforts are values that Claude Code takes. For these three, a variable of the machine wins
// over the project, since it is the developer at that machine who pays.
type Coordinator struct {
	// Model is claude-opus-5-6 by default, and Effort xhigh. The variables are KILN_COORDINATOR_MODEL and
	// KILN_COORDINATOR_EFFORT.
	Model  string `json:"model"`
	Effort string `json:"effort"`
	// AgentEffort is medium by default. Its agents would else take its own effort, which costs more and finds hardly
	// more. The variable is KILN_COORDINATOR_AGENT_EFFORT.
	AgentEffort string `json:"agentEffort"`
	// Allow is what the coordinator may do without asking, an action in prose for each entry. kiln passes them on to
	// Claude Code's auto mode and to the session, and does not judge them. Without any, the coordinator asks before it
	// pushes, releases, installs or accepts.
	Allow []string `json:"allow"`
}

// Review is the command of a skill that reviews work, such as "/code-review medium". The skill gets the commits to
// review after its own arguments.
type Review string

// IsReview is whether a skill is one of the project's reviews.
func (c Config) IsReview(skill string) bool {
	return slices.ContainsFunc(c.Review, func(r Review) bool { return r.Skill() == skill })
}

// WithEnv is c, with the value of each KILN_COORDINATOR_ variable that is set in place of the project's.
func (c Coordinator) WithEnv() Coordinator {
	c.Model = cmp.Or(os.Getenv("KILN_COORDINATOR_MODEL"), c.Model)
	c.Effort = cmp.Or(os.Getenv("KILN_COORDINATOR_EFFORT"), c.Effort)
	c.AgentEffort = cmp.Or(os.Getenv("KILN_COORDINATOR_AGENT_EFFORT"), c.AgentEffort)

	return c
}

// Args are the skill's own arguments, or "".
func (r Review) Args() string {
	_, args, _ := strings.Cut(string(r), " ")
	return strings.TrimSpace(args)
}

// Skill is the skill's name.
func (r Review) Skill() string {
	skill, _, _ := strings.Cut(string(r), " ")
	return strings.TrimPrefix(skill, "/")
}

// ReadConfig reads the [Config] at main's last commit.
func ReadConfig(ctx context.Context, main *git.Repo) (Config, error) {
	text, err := main.MainFile(ctx, File)
	if errors.Is(err, git.ErrMissing) {
		return Config{}, fmt.Errorf("main holds no %s. Run kiln init, and commit it on main: %s", File,
			main.ToCommit(File))
	} else if err != nil {
		return Config{}, err
	}

	return parseConfig(text)
}

func parseConfig(text string) (Config, error) {
	c := Config{Rounds: 5, Session: claude.Session, Coordinator: Coordinator{Model: "claude-opus-5-6",
		Effort: "xhigh", AgentEffort: "medium"}}

	read := json.NewDecoder(strings.NewReader(text))
	read.DisallowUnknownFields()

	if err := read.Decode(&c); err != nil {
		return c, fmt.Errorf(File+" at main: %w", err)
	}

	if len(c.Gate) == 0 {
		return c, errors.New(File + ` at main names no "gate", the commands that must pass before work lands`)
	}

	for i, r := range c.Review {
		switch skill := r.Skill(); {
		case skill == "":
			return c, fmt.Errorf(File+` at main has %q in "review", which names no skill`, r)
		case Config{Review: c.Review[:i]}.IsReview(skill):
			return c, fmt.Errorf(File+` at main names /%s twice in "review", and kiln cannot tell which one ran`, skill)
		}
	}

	return c, nil
}
