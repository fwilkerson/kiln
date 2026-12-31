package claude

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
)

// Status is what Claude Code tells the command of a status line, each time that what a session shows changes.
type Status struct {
	Session string
	// Model and Effort are what the session runs with. Effort is "" for a model that has none.
	Model, Effort string
	// USD is what the session cost so far, with its agents, in dollars at list prices.
	USD float64
	// Project is the folder where Claude Code started.
	Project string
}

// Allowed returns what auto mode was given to allow as a session started, read back from the JSON that [Settings] made.
// It leaves out the first entry, which Settings put there for Claude Code's own rules.
func Allowed(settings string) []string {
	var passed flagSettings
	if json.Unmarshal([]byte(settings), &passed) != nil || passed.AutoMode == nil ||
		len(passed.AutoMode.Allow) == 0 {
		return nil
	}

	return passed.AutoMode.Allow[1:]
}

// HearStatus reads a [Status], in the JSON that Claude Code gives the command. A status without a cost is an error, and
// comes with all else that it holds.
func HearStatus(in io.Reader) (Status, error) {
	var s struct {
		Session string `json:"session_id"`
		Model   struct {
			ID string `json:"id"`
		} `json:"model"`
		Effort struct {
			Level string `json:"level"`
		} `json:"effort"`
		Cost struct {
			Total *float64 `json:"total_cost_usd"`
		} `json:"cost"`
		Workspace struct {
			Project string `json:"project_dir"`
		} `json:"workspace"`
	}
	if err := json.NewDecoder(in).Decode(&s); err != nil {
		return Status{}, err
	}

	heard := Status{Session: s.Session, Model: s.Model.ID, Effort: s.Effort.Level, Project: s.Workspace.Project}
	if s.Cost.Total == nil {
		return heard, errors.New("Claude Code tells no cost")
	}

	heard.USD = *s.Cost.Total

	return heard, nil
}

// OwnStatusLine is the command of the status line that the developer set up for a project, or "". top is the main
// checkout, and project the folder where Claude Code started, such as a worktree.
func OwnStatusLine(top, project string) string {
	command := ""

	for _, line := range ownStatusLines(top, project) {
		if line.Command != "" {
			command = line.Command
		}
	}

	return command
}

// Settings is the JSON for Claude Code's flag --settings. It has Claude Code give each [Status] to a shell command, and
// auto mode allow what the entries of allow describe, for this session alone. The command takes the place of the
// developer's own, and has to print what that does. All else that they set for their line holds, since Claude Code
// merges the two. A command that prints nothing takes no room.
//
// Claude Code runs the command as the session itself says something, and so not while that waits for its agents. So a
// timer runs it too: https://code.claude.com/docs/en/statusline
//
// Auto mode reads no such entries from the settings of a project, so the flag is the only way for one project's to get
// there: https://code.claude.com/docs/en/auto-mode-config
//
// Where Claude Code would ask the developer whether a tool may run, the session hears refusal instead, and so do its
// agents, until someone at its tab leaves auto mode. With "", Claude Code asks. Its setting denyInsteadOfPrompting
// would take the tool AskUserQuestion away too. The hook is not in kiln's plugin, since that is in the developer's own
// sessions as well. There, the mere presence of such a hook would end the time limit that Claude Code sets
// some prompts.
func Settings(top, project, command string, allow []string, refusal string) string {
	line := statusLine{Type: "command", Command: command, Refresh: refresh}
	for _, own := range ownStatusLines(top, project) {
		if own.Refresh > 0 {
			line.Refresh = min(own.Refresh, refresh)
		}
	}

	passed := flagSettings{Line: line}
	if len(allow) > 0 {
		passed.AutoMode = &autoMode{Allow: append([]string{defaultRules}, allow...)}
	}

	if refusal != "" {
		passed.Hooks = map[string][]matchedHooks{permissionRequest: {{Matcher: notQuestions,
			Hooks: []commandHook{{Type: "command", Command: refuseWith(refusal)}}}}}
	}

	text, _ := json.Marshal(passed) // strings and a number always do

	return string(text)
}

// permissionRequest is the event by which Claude Code tells a hook that it is about to ask for a permission:
// https://code.claude.com/docs/en/hooks#permissionrequest
const permissionRequest = "PermissionRequest"

// notQuestions matches every tool but those whose use is itself a question to the developer.
const notQuestions = "^(?!(AskUserQuestion|ExitPlanMode)$)"

// defaultRules stands for the rules that Claude Code ships, in a list of rules for auto mode. Without it, the list
// would replace them.
const defaultRules = "$defaults"

// refresh is after how many seconds Claude Code runs the command again.
const refresh = 5

// autoMode is what kiln sets of the rules of auto mode.
type autoMode struct {
	Allow []string `json:"allow"`
}

// commandHook is a hook that runs a shell command.
type commandHook struct {
	Type    string `json:"type"`
	Command string `json:"command"`
}

// flagSettings is what [Settings] writes.
type flagSettings struct {
	Line     statusLine                `json:"statusLine"`
	AutoMode *autoMode                 `json:"autoMode,omitempty"`
	Hooks    map[string][]matchedHooks `json:"hooks,omitempty"`
}

// matchedHooks are the hooks that run for the tools whose names Matcher matches.
type matchedHooks struct {
	Matcher string        `json:"matcher"`
	Hooks   []commandHook `json:"hooks"`
}

// permissionReply is what a hook answers a PermissionRequest.
type permissionReply struct {
	Output struct {
		Name     string `json:"hookEventName"`
		Decision struct {
			Behavior string `json:"behavior"`
			Message  string `json:"message"` // what the session gets as the tool's result
		} `json:"decision"`
	} `json:"hookSpecificOutput"`
}

// statusLine is what kiln reads and writes of the setting:
// https://code.claude.com/docs/en/settings-reference#statusline
type statusLine struct {
	Type    string  `json:"type"`
	Command string  `json:"command"`
	Refresh float64 `json:"refreshInterval,omitempty"`
}

// ownStatusLines returns what each file of settings says of the status line, where a later one wins over those before
// it. One that cannot be read says nothing. The settings of an organization are missing, since they win over kiln's
// too. In a worktree, Claude Code takes the local settings of the main checkout.
func ownStatusLines(top, project string) []statusLine {
	user := os.Getenv("CLAUDE_CONFIG_DIR")
	if user == "" {
		home, _ := os.UserHomeDir()
		user = filepath.Join(home, Folder)
	}

	var lines []statusLine

	for _, file := range []string{filepath.Join(user, "settings.json"), filepath.Join(project, Folder, "settings.json"),
		filepath.Join(top, Folder, "settings.local.json")} {
		var says struct {
			Line statusLine `json:"statusLine"`
		}

		text, err := os.ReadFile(file)
		if err == nil && json.Unmarshal(text, &says) == nil {
			lines = append(lines, says.Line)
		}
	}

	return lines
}

// refuseWith is the shell command of a hook that refuses a permission, and tells the session why. It refuses none in a
// mode that asks about each step. Only a person at the tab switches to one, and then answers there.
func refuseWith(why string) string {
	var reply permissionReply

	reply.Output.Name = permissionRequest
	reply.Output.Decision.Behavior, reply.Output.Decision.Message = "deny", why

	text, _ := json.Marshal(reply) // strings always do

	return `grep -Eq '"permission_mode": *"(default|acceptEdits)"' || printf %s '` +
		strings.ReplaceAll(string(text), "'", `'\''`) + "'"
}
