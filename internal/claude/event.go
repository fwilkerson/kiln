package claude

import (
	"cmp"
	"encoding/json"
	"io"
	"maps"
	"regexp"
	"slices"
	"strings"
)

// Kind is what an [Event] is about.
type Kind int

// The kinds of [Event]. Other is one that kiln has no use for.
const (
	Other   Kind = iota
	Started      // the session started, or goes on in a new process or a shorter context
	Told         // it got words, from a person or from kiln, also as the answer to a question
	Heard        // it heard that work of its own in the background ended
	Tries        // it is about to use a skill
	Used         // it used a tool
	Stopped      // it ended its turn
	Failed       // its turn broke off
	Closed       // a person ended it
	Ended        // its process ends, since its tab closed, Rex stopped or something else ended it
	Left         // another takes its place in the same process, as with /clear, and Started tells of that next
	Died         // Claude Code failed in its tab, or never started there
)

// Answer is what kiln has to say to an event. Shows may come with Next or Knows, and else at most one field is set.
type Answer struct {
	// Refuses keeps a session from the skill that it Tries. The session gets it as the skill's result.
	Refuses string
	// Next has a session that Stopped go on, with this as its next message.
	Next string
	// Knows is what a session that Started has to know. Claude Code gives it no more than 10,000 characters of it, and
	// the name of a file with the rest.
	Knows string
	// Shows is for the developer to read in the session's tab.
	Shows string
}

// Event is what a session tells kiln.
type Event struct {
	Kind Kind
	// Session is the ID of the session, or "".
	Session string
	// Agent is whether an agent of the session tells it, and not the session itself.
	Agent bool

	// Keeps is whether a session that Started still has what it ran in the background, as after it was compacted.
	Keeps bool
	// Forgets is whether a session Started with none of what was said before, or with a summary of it.
	Forgets bool
	// Words are what a session was Told: a message, or the answer to each part of a question of its own.
	Words []string
	// Questions holds the part of the question that each of the Words answers. It is empty for a message.
	Questions []string
	// Relayed is whether the Words are a message of another session.
	Relayed bool
	// Skill is the skill that a session Tries or Used, or "" for another tool. Args is what it gives the skill.
	Skill string
	Args  string
	// Task is the work in the background that a session Heard of, or began with the tool it Used. It is "" for none.
	Task string
	// Forked is whether an agent runs the Skill that the session Used. Otherwise the session has only read it by then.
	Forked bool
	// Completed is whether the Task that it Heard of did all it had to.
	Completed bool
	// Said is the last that a session said before it Stopped, and Running what goes on in the background.
	Said    string
	Running []Task
	// Error is why a turn Failed.
	Error string
}

// Task is work that a session has in the background, such as a workflow.
type Task struct {
	ID    string
	About string
	// Command is whether it is a shell command, which may never end by itself.
	Command bool
}

// Write gives Claude Code the answer, as the output of its hook. No answer takes none.
func (a Answer) Write(out io.Writer) error {
	switch {
	case a.Refuses != "":
		var reply toolReply

		reply.Output.Name, reply.Output.Decision, reply.Output.Reason = "PreToolUse", "deny", a.Refuses

		return json.NewEncoder(out).Encode(reply)
	case a.Next != "":
		return json.NewEncoder(out).Encode(hookReply{Decision: "block", Reason: a.Next, Message: a.Shows})
	case a.Knows != "":
		return json.NewEncoder(out).Encode(hookReply{Message: a.Shows,
			Output: &startReply{Name: "SessionStart", Context: a.Knows}})
	case a.Shows != "":
		return json.NewEncoder(out).Encode(hookReply{Message: a.Shows})
	}

	return nil
}

// Hear reads an event, in the JSON that Claude Code gives a hook.
func Hear(in io.Reader) (Event, error) {
	var h hookEvent
	if err := json.NewDecoder(in).Decode(&h); err != nil {
		return Event{}, err
	}

	e := Event{Session: h.Session, Agent: h.Agent != ""}
	switch h.Name {
	case "SessionStart":
		e.Kind, e.Keeps = Started, h.Source == "compact"
		e.Forgets = e.Keeps || h.Source == "startup" || h.Source == "clear"
	case "UserPromptSubmit":
		if !strings.HasPrefix(h.Prompt, notified) {
			e.Kind, e.Words, e.Relayed = Told, []string{h.Prompt}, strings.HasPrefix(h.Prompt, relayed)
			break
		}

		e.Kind = Heard
		if end := taskEnd.FindStringSubmatch(h.Prompt); end != nil {
			e.Task, e.Completed = end[1], end[2] == "completed"
		}
	case "PreToolUse":
		e.Kind, e.Skill, e.Args = Tries, h.skill(), h.Input.Args
	case "PostToolUse":
		if h.Tool == "AskUserQuestion" { // no UserPromptSubmit tells of an answer
			e.Kind, e.Questions = Told, slices.Sorted(maps.Keys(h.Result.Answers))
			for _, question := range e.Questions {
				e.Words = append(e.Words, h.Result.Answers[question])
			}

			break
		}

		e.Kind, e.Skill, e.Task, e.Forked = Used, h.skill(), h.Result.Resumed, h.Result.Status == "forked"
		if h.Result.Background || h.Result.Status == "async_launched" {
			e.Task = cmp.Or(h.Result.Workflow, h.Result.Agent)
		}
	case "Stop":
		e.Kind, e.Said = Stopped, h.Said
		for _, t := range h.Tasks {
			if t.Status == "running" {
				e.Running = append(e.Running, Task{ID: t.ID, About: t.About, Command: t.Type == "shell"})
			}
		}
	case "StopFailure":
		e.Kind, e.Error = Failed, h.Error
	case "SessionEnd":
		switch h.Reason {
		case "prompt_input_exit":
			e.Kind = Closed
		case "clear", "resume":
			e.Kind = Left
		default:
			e.Kind = Ended
		}
	case "Died":
		e.Kind = Died
	}

	return e, nil
}

// died is the event that a job's tab gives kiln itself, once Claude Code failed there.
const died = `{"hook_event_name": "Died"}`

// notified starts the prompt by which Claude Code tells a session that its background work ended.
const notified = "<task-notification>"

// relayed starts the prompt by which Claude Code gives a session the message of another.
const relayed = "<cross-session-message"

// taskEnd matches the start of that prompt, which says what ended, and how.
var taskEnd = regexp.MustCompile(`^` + notified +
	`\s*<task-id>([^<]+)</task-id>(?s:.*?)<status>([^<]+)</status>`)

// hookEvent holds what kiln reads of an event that Claude Code gives a hook:
// https://code.claude.com/docs/en/hooks
type hookEvent struct {
	Name    string `json:"hook_event_name"`
	Session string `json:"session_id"`
	Source  string `json:"source"` // what a session started from: startup, resume, clear, compact or fork
	Prompt  string `json:"prompt"`
	Reason  string `json:"reason"`
	Error   string `json:"error"`
	Agent   string `json:"agent_id"` // the agent that the event is of, and "" for the session itself
	Tool    string `json:"tool_name"`
	Input   struct {
		Skill string `json:"skill"`
		Args  string `json:"args"`
	} `json:"tool_input"`
	Result struct {
		Status     string `json:"status"`
		Background bool   `json:"background"`
		Agent      string `json:"agentId"`
		Resumed    string `json:"resumedAgentId"` // the agent that had ended, and goes on by a message
		Workflow   string `json:"taskId"`
		// Answers holds the answer to each part of a question, by that part.
		Answers map[string]string `json:"answers"`
	} `json:"tool_response"`
	Said  string `json:"last_assistant_message"`
	Tasks []struct {
		ID     string `json:"id"`
		Type   string `json:"type"` // a command is of the type shell
		Status string `json:"status"`
		About  string `json:"description"`
	} `json:"background_tasks"`
}

// hookReply is what a hook answers a Stop or a SessionStart event. Block makes the session go on, with Reason as its
// next message. Message is for the developer.
type hookReply struct {
	Decision string `json:"decision,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Message  string `json:"systemMessage,omitempty"`

	Output *startReply `json:"hookSpecificOutput,omitempty"`
}

// startReply is what a hook answers a SessionStart event to have the session know Context.
type startReply struct {
	Name    string `json:"hookEventName"`
	Context string `json:"additionalContext"`
}

// toolReply is what a hook answers a PreToolUse event to refuse the tool. The session gets Reason as the tool's result.
type toolReply struct {
	Output struct {
		Name     string `json:"hookEventName"`
		Decision string `json:"permissionDecision"`
		Reason   string `json:"permissionDecisionReason"`
	} `json:"hookSpecificOutput"`
}

// skill is the skill that the event's tool runs, or "" for another tool.
func (h hookEvent) skill() string {
	if h.Tool != "Skill" {
		return ""
	}

	return strings.TrimPrefix(h.Input.Skill, "/")
}
