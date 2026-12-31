// Package claude starts Claude Code in a tab of Rex, speaks to its sessions, and puts what they tell and show into
// words of kiln's. It is the one place where kiln knows Claude Code, so a new release of it changes only this package.
//
//	event, err := claude.Hear(os.Stdin) // what a session tells the hook of kiln's plugin
//	err = claude.Say(ctx, server, block, "Round half up.")
//	asks := claude.Part(screen)
//
// By what one looks for:
//
//	how a session starts      Session is the command, InTab puts it in a tab, and ExportTab tells the session which
//	                          one. LacksAgent and LacksSession are why one did not start. Effort reads the file of an
//	                          agent
//	what it tells             Hear reads an Event, and an Answer goes back
//	what one says to it       Say, Reply and Press, and TakesWords is whether it would hear
//	what it costs             HearStatus reads a Status, which Settings has Claude Code tell. OwnStatusLine is what
//	                          the developer set up in that place
//	what it may do            Settings tells auto mode, and refuses what that would ask the developer. Allowed reads
//	                          the first back from the JSON of Settings
//	what its tab shows        Part is the question there, and Topic, SameQuestion and Submits tell one from another.
//	                          Asked reads its status. Mark and Rule are signs that Claude Code draws
//
// Its folder claudetest plays Claude Code, so the tests of other packages know nothing of it either. The plugin names
// the events and the tools that Claude Code tells kiln of, in plugin/hooks/hooks.json.
package claude

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
)

const (
	// App is the name by which Claude Code reports its status, as [rex.Program] has it.
	App = "claude-code"
	// Untitled is what Claude Code calls its tab before it knows what the session is about.
	Untitled = "Claude Code"
	// MaxName is how long the name of a session may be. Claude Code draws it into a line below a question, and
	// [Submits] has to know that line.
	MaxName = 48
)

// The folders of a project from which Claude Code loads what the project gives it. A plugin in Skills needs no install.
const (
	Folder = ".claude"
	Agents = Folder + "/agents"
	Skills = Folder + "/skills"
)

// Session is the shell command that starts a session, or goes on with one. The variables are those of the setting
// "session" in kiln.json.
//
// Claude Code loads a plugin from the folder of a project by itself, but not the monitors in it. It does load them from
// the folder that KILN_PLUGIN names: https://code.claude.com/docs/en/plugins/loading
const Session = `exec claude --permission-mode auto --name "$KILN_TITLE" ` +
	`${KILN_AGENT:+--agent "$KILN_AGENT"} ${KILN_MODEL:+--model "$KILN_MODEL"} ` +
	`${KILN_EFFORT:+--effort "$KILN_EFFORT"} ${KILN_PLUGIN:+--plugin-dir "$KILN_PLUGIN"} ` +
	`${KILN_SETTINGS:+--settings "$KILN_SETTINGS"} ` +
	`${KILN_SESSION:+--resume "$KILN_SESSION"} ` +
	`${KILN_PROMPT:+"$KILN_PROMPT"}`

// EnvFile is the variable that names a file to the hooks of a session. Claude Code runs each command of the session
// after what is in there.
const EnvFile = "CLAUDE_ENV_FILE"

// AgentEffort is the variable that sets how hard the agents of a session think, unless a call names another effort. By
// default they take that of the session.
const AgentEffort = "CLAUDE_CODE_SUBAGENT_EFFORT"

// InSession is the variable that Claude Code sets for each command of a session. A person's own shell lacks it.
const InSession = "AI_AGENT"

// SessionID is the variable that holds, for each command of a session, the ID that its hooks have as [Event.Session].
// It follows a /clear, and a session that a command starts sets its own: https://code.claude.com/docs/en/env-vars
const SessionID = "CLAUDE_CODE_SESSION_ID"

// Asked is the question in the line of a session's status, without the "answer: " before it.
func Asked(says string) string { return strings.TrimPrefix(says, "answer: ") }

// CheckEffort returns nil for a word that Claude Code takes as an effort, and else an error that names those it takes.
// They are the ones that claude --help lists.
func CheckEffort(word string) error {
	if efforts := []string{"low", "medium", "high", "xhigh", "max"}; !slices.Contains(efforts, word) {
		return fmt.Errorf("Claude Code takes no effort %q, but one of these: %s", word, strings.Join(efforts, ", "))
	}

	return nil
}

// Effort is what an agent's file sets for how hard it thinks, or "". Claude Code reads that setting for a subagent, and
// not for a whole session: https://code.claude.com/docs/en/sub-agents
func Effort(agent string) string {
	head, _, _ := strings.Cut(strings.TrimPrefix(agent, "---\n"), "\n---")
	for line := range strings.Lines(head) {
		if value, ok := strings.CutPrefix(line, "effort:"); ok {
			return strings.TrimSpace(value)
		}
	}

	return ""
}

// ExportTab sets REX_BLOCK to the session's tab for the commands that the session runs, as in any other tab. It adds
// that to env, the file that [EnvFile] names.
func ExportTab(env, block string) error {
	if env == "" || block == "" {
		return nil
	}

	f, err := os.OpenFile(env, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}

	_, err = fmt.Fprintf(f, "export REX_BLOCK='%s'\n", block)

	return errors.Join(err, f.Close())
}

// InTab is the shell command of a tab in which a session runs. session is the command that starts it, such as
// [Session]. KILN names kiln, which hears [Died] once that command fails.
//
// By REX_BLOCK, a hook of Rex tells each Claude Code session to rename the Rex session, and rex finds the one to
// rename. That one is the developer's, or is shared with other jobs. So Claude Code does not get to know its tab, which
// is in KILN_BLOCK. [ExportTab] tells the session's own shell, where rex would otherwise act on a tab of the
// developer's.
//
// By OSC7577_TOKEN, a hook of Rex tells it how to resume the session after a restart. Rex would do so without this
// command, and so without all that it sets up, and the session would wait for words. So the token is not passed on, and
// kiln alone goes on with a session: https://www.superlogical.com/rex/docs/build/program-resume
//
// Hardly anyone types in the tab of a job. So Claude Code suggests no prompt there, which would cost a request over the
// whole conversation after each turn: https://code.claude.com/docs/en/env-vars. In that of a coordinator, the
// developer's own settings count.
//
// By what a session tells as it gives its place to another, kiln knows the next one for its own. Claude Code ends
// such a hook after 1.5 seconds, whatever timeout a plugin sets, and kiln may wait longer for its book. So the tab
// gives it 10: https://code.claude.com/docs/en/hooks#sessionend-input
func InTab(session string) string {
	return `PATH="${KILN%/*}:$PATH"; KILN_BLOCK="$REX_BLOCK"; CLAUDE_CODE_SESSIONEND_HOOKS_TIMEOUT_MS=10000; ` +
		`export PATH KILN_BLOCK CLAUDE_CODE_SESSIONEND_HOOKS_TIMEOUT_MS; ` +
		`[ -z "$KILN_JOB" ] || export CLAUDE_CODE_ENABLE_PROMPT_SUGGESTION=false; unset REX_BLOCK OSC7577_TOKEN; (` +
		session + "\n) || echo '" + died + `' | "$KILN" hook`
}

// LacksAgent is whether Claude Code did not start because it knows no agent by the name it got, from what its tab
// shows. That is so too in a folder that it does not trust yet.
func LacksAgent(said string) bool {
	return strings.Contains(said, "--agent") && strings.Contains(said, "not found")
}

// LacksSession is whether Claude Code did not go on with a session because it no longer has it, from what its tab
// shows.
func LacksSession(said string) bool {
	return strings.Contains(said, "No conversation found with session ID")
}
