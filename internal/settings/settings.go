// Package settings is what a project tells kiln, in files that it commits to main:
//
//	.kiln/kiln.json        what must pass before work lands, and what waits for the developer: [Config]
//	.kiln/monitors/*.md    what looks for work on a schedule, a file for each: [Monitor]
//	.kiln/specs/*.md       what to build, a file for each
//	bugs/*.md              what to fix, a file for each
//
// The last two are for sessions to read, and kiln goes by their paths alone.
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
// The package runs nothing of what it reads, and knows no job. internal/monitor runs the check of a monitor. When that
// is due, and what becomes of what it finds, is up to internal/kiln.
package settings

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/fwilkerson/kiln/internal/claude"
	"github.com/fwilkerson/kiln/internal/git"
)

// The places of what a project tells kiln, beside its [Monitors].
const (
	File    = ".kiln/kiln.json" // the [Config]
	Specs   = ".kiln/specs"     // a file for each spec
	Reports = "bugs"            // a file for each bug that somebody filed
)

// Config is .kiln/kiln.json.
type Config struct {
	// Gate holds the commands that must pass before work lands. Each runs by itself, with bash. It has no default, and
	// kiln does no work without one.
	Gate []string `json:"gate"`
	// Ask names folders and files, from the top of the repository. Work that changes any of them, or what a symlink
	// there leads to, waits for the developer. Without it, work waits only for what kiln itself has them see.
	Ask []string `json:"ask"`
	// Review is the command that must have run on the work, such as "/code-review medium". It is a skill, and gets the
	// commits to review after its own arguments. Without it, work needs no review. It has no default, since kiln tells
	// each session that the developer asks for the review.
	Review string `json:"review"`
	// Rounds is how often kiln sends work back before it waits for the developer. It is 5 by default. Claude Code ends
	// a turn by itself after 8 in a row.
	Rounds int `json:"rounds"`
	// Session is the shell command that starts a session, or goes on with one. It gets KILN_PROMPT, KILN_TITLE,
	// KILN_AGENT, KILN_EFFORT and KILN_SESSION, the ID of the session to go on with. KILN_BLOCK is its tab in Rex. By
	// default it is [claude.Session], which runs claude in auto mode.
	Session string `json:"session"`
}

// Reviewer splits Review into the skill's name and its arguments.
func (c Config) Reviewer() (skill, args string) {
	skill, args, _ = strings.Cut(strings.TrimPrefix(c.Review, "/"), " ")
	return skill, args
}

// Reviews is whether a skill is the project's review.
func (c Config) Reviews(skill string) bool {
	review, _ := c.Reviewer()
	return skill != "" && skill == review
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
	c := Config{Rounds: 5, Session: claude.Session}

	read := json.NewDecoder(strings.NewReader(text))
	read.DisallowUnknownFields()

	if err := read.Decode(&c); err != nil {
		return c, fmt.Errorf(File+" at main: %w", err)
	}

	if len(c.Gate) == 0 {
		return c, errors.New(File + ` at main names no "gate", the commands that must pass before work lands`)
	}

	return c, nil
}
