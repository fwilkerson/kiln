// Package claudetest plays Claude Code for the tests of kiln's other packages: it says what a hook gets, and draws what
// a tab shows. So where a release of Claude Code changes either, no other test does.
package claudetest

import (
	"encoding/json"
	"fmt"
	"maps"
	"strings"
)

// What a session starts from, for [Starts].
const (
	New       = "startup"
	Resumed   = "resume"
	Compacted = "compact"
	Cleared   = "clear"
)

// How work in the background ends, for [BackgroundEnded].
const (
	Completed = "completed"
	Killed    = "killed"
)

// SubmitStep is the last step of a question.
const SubmitStep = "  \x1b[1m❯ 1. Submit answers\x1b[0m\n    2. Cancel\n\n  enter to select · esc to cancel\n"

// Event is what Claude Code gives a hook.
type Event map[string]any

// By is the event as an agent of the session gives it.
func (e Event) By(agent string) Event { return e.with("agent_id", agent) }

// In is the event in the session with an ID.
func (e Event) In(session string) Event { return e.with("session_id", session) }

// Running is the event while a command goes on in the background.
func (e Event) Running(id, about string) Event {
	return e.with("background_tasks",
		[]map[string]string{{"id": id, "type": "shell", "status": "running", "description": about}})
}

// String is the event in JSON. It holds no single quote unless the event does.
func (e Event) String() string {
	text, err := json.Marshal(e)
	if err != nil {
		panic(err) // an event holds only strings, booleans, and maps and lists of them
	}

	return string(text)
}

// Answered is the event of a session that got answers to what it asked with the AskUserQuestion tool.
func Answered(answers ...string) Event {
	all := map[string]string{}
	for i, answer := range answers {
		all[fmt.Sprintf("Question %d?", i+1)] = answer
	}

	return used("AskUserQuestion", map[string]any{"answers": all})
}

// Answers draws the answers to a question, with the first one marked.
func Answers(texts ...string) string {
	var all strings.Builder

	for i, text := range texts {
		mark := " "
		if i == 0 {
			mark = "❯"
		}

		fmt.Fprintf(&all, "%s %d. %s\n", mark, i+1, text)
	}

	return all.String()
}

// AskingStatus is the text of a session's status while it asks a question, which claude.Asked takes apart.
func AskingStatus(question string) string { return "answer: " + question }

// BackgroundEnded is the event that tells a session how its work in the background ended.
func BackgroundEnded(id, how string) Event {
	// The result holds a <status> of its own, which must not be taken for how the work ended.
	return Prompted("<task-notification>\n<task-id>" + id + "</task-id>\n<status>" + how +
		"</status>\n<result>Two <status>completed</status> tasks.</result>\n</task-notification>")
}

// Choose moves the mark of a question from its first answer to another.
func Choose(question string, n int) string {
	return strings.NewReplacer("❯ 1.", "  1.", fmt.Sprintf("  %d.", n), fmt.Sprintf("❯ %d.", n)).Replace(question)
}

// Clears is the event of a session that gives its place to a new one, which starts from [Cleared].
func Clears() Event { return Event{"hook_event_name": "SessionEnd", "reason": "clear"} }

// Closes is the event of a session that a person ends.
func Closes() Event { return Event{"hook_event_name": "SessionEnd", "reason": "prompt_input_exit"} }

// ClosesTab is the event of a session that ends since its tab closed, or since Rex stopped.
func ClosesTab() Event { return Event{"hook_event_name": "SessionEnd", "reason": "other"} }

// Dies is the event of a tab in which Claude Code failed, or never started.
func Dies() Event { return Event{"hook_event_name": "Died"} }

// GoesOn is whether the answer to an event has the session go on.
func GoesOn(answer string) bool { return strings.Contains(answer, `"decision":"block"`) }

// Input draws the input of a session, with some text in it.
func Input(text string) string { return Rule(80) + "\n❯ " + text + "\n" + Rule(80) + "\n" }

// Launches is the event of a session that started an agent in the background.
func Launches(agent string) Event {
	return used("Agent", map[string]any{"status": "async_launched", "agentId": agent})
}

// LaunchesFlow is the event of a session that started a workflow, with arguments of the workflow's own shape.
func LaunchesFlow(id string) Event {
	return used("Workflow", map[string]any{"status": "async_launched", "taskId": id}).
		with("tool_input", map[string]any{"name": "kiln:probe", "args": map[string]string{"spec": "a.md"}})
}

// LaunchesSkill is the event of a session that has an agent run a skill in the background.
func LaunchesSkill(skill, agent string) Event {
	return Uses(skill).with("tool_response", map[string]any{"status": "forked", "background": true, "agentId": agent})
}

// Name draws the line below a question that holds the session's name.
func Name(session string) string { return Rule(10) + " " + session + " ─\n" }

// Prompted is the event of a session that is sent a prompt.
func Prompted(words string) Event {
	return Event{"hook_event_name": "UserPromptSubmit", "prompt": words}
}

// Question draws a question with its answers, and what stands below them.
func Question(asks string, answers ...string) string {
	return Rule(80) + "\n  " + asks + "\n" + Answers(answers...) + "\n  enter to select · esc to cancel\n"
}

// Refused is whether the answer to an event keeps the session from its tool.
func Refused(answer string) bool { return strings.Contains(answer, `"permissionDecision":"deny"`) }

// Relayed is the event of a session that got the message of another.
func Relayed(words string) Event {
	return Prompted("<cross-session-message from=\"other\">\n" + words + "\n</cross-session-message>")
}

// Resumes is the event of a session that has an agent go on which had ended.
func Resumes(agent string) Event {
	return used("SendMessage", map[string]any{"success": true, "resumedAgentId": agent})
}

// Rule draws a horizontal line that is width columns long.
func Rule(width int) string { return strings.Repeat("─", width) }

// RunsSkill is the event of a session that had an agent run a skill, and waited for it.
func RunsSkill(skill string) Event {
	return Uses(skill).with("tool_response", map[string]any{"status": "forked", "agentId": "a0"})
}

// Starts is the event of a session that starts.
func Starts(from string) Event { return Event{"hook_event_name": "SessionStart", "source": from} }

// Status is what the command of a session's status line gets, once the session cost that much. project is the folder in
// which the session started.
func Status(project, session string, usd float64) string {
	return fmt.Sprintf(`{"workspace": {"project_dir": %q}, "session_id": %q, "model": {"id": "claude-opus-5-6"}, `+
		`"effort": {"level": "high"}, "cost": {"total_cost_usd": %v}}`, project, session, usd)
}

// Stops is the event of a session that ends its turn with some words.
func Stops(said string) Event {
	return Event{"hook_event_name": "Stop", "last_assistant_message": said}
}

// Tries is the event of a session that is about to use a skill, with arguments or none.
func Tries(skill string, args ...string) Event {
	return Uses(skill).with("hook_event_name", "PreToolUse").
		with("tool_input", map[string]string{"skill": skill, "args": strings.Join(args, " ")})
}

// Uses is the event of a session that has read a skill, and does itself what that says.
func Uses(skill string) Event {
	return used("Skill", nil).with("tool_input", map[string]string{"skill": skill})
}

func (e Event) with(key string, value any) Event {
	e = maps.Clone(e)
	e[key] = value

	return e
}

// used is the event of a session that used a tool.
func used(tool string, result map[string]any) Event {
	e := Event{"hook_event_name": "PostToolUse", "tool_name": tool}
	if result != nil {
		e["tool_response"] = result
	}

	return e
}
