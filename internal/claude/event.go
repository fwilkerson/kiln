package claude

import (
	"encoding/json"
	"errors"
	"fmt"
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
	// Knows is what a session has to know that Started, was Told something or Heard of its work in the background. It
	// has that before it answers. Claude Code gives it no more than 10,000 characters of it, and the name of a file
	// with the rest.
	Knows string
	// Shows is for the developer to read in the session's tab.
	Shows string
}

// Event is what a session tells kiln.
type Event struct {
	Kind Kind
	hook string // Claude Code's name for it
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

// Write gives Claude Code the answer to an event, as the output of its hook. No answer takes none.
func (a Answer) Write(out io.Writer, to Event) error {
	switch {
	case a.Refuses != "":
		var reply toolReply

		reply.Output.Name, reply.Output.Decision, reply.Output.Reason = "PreToolUse", "deny", a.Refuses

		return json.NewEncoder(out).Encode(reply)
	case a.Next != "":
		return json.NewEncoder(out).Encode(hookReply{Decision: "block", Reason: a.Next, Message: a.Shows})
	case a.Knows != "":
		return json.NewEncoder(out).Encode(hookReply{Message: a.Shows,
			Output: &knowsReply{Name: to.hook, Context: a.Knows}})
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

	e := Event{hook: h.Name, Session: h.Session, Agent: h.Agent != ""}

	var err error

	switch h.Name {
	case "SessionStart":
		var source string // startup, resume, clear, compact or fork

		err = read(h.Source, &source)
		e.Kind, e.Keeps = Started, source == "compact"
		e.Forgets = e.Keeps || source == "startup" || source == "clear"
	case "UserPromptSubmit":
		var prompt string

		err = read(h.Prompt, &prompt)
		if !strings.HasPrefix(prompt, notified) {
			e.Kind, e.Words, e.Relayed = Told, []string{prompt}, strings.HasPrefix(prompt, relayed)
			break
		}

		e.Kind = Heard
		if end := taskEnd.FindStringSubmatch(prompt); end != nil {
			e.Task, e.Completed = end[1], end[2] == "completed"
		}
	case "PreToolUse":
		e.Kind = Tries
		err = e.readTool(h)
	case "PostToolUse":
		e.Kind = Used
		if h.Tool == "AskUserQuestion" { // no UserPromptSubmit tells of an answer
			e.Kind = Told
		}

		err = e.readTool(h)
	case "Stop":
		var tasks []struct {
			ID     string `json:"id"`
			Type   string `json:"type"` // a command is of the type shell
			Status string `json:"status"`
			About  string `json:"description"`
		}

		err = errors.Join(read(h.Said, &e.Said), read(h.Tasks, &tasks))
		e.Kind = Stopped

		for _, t := range tasks {
			if t.Status == "running" {
				e.Running = append(e.Running, Task{ID: t.ID, About: t.About, Command: t.Type == "shell"})
			}
		}
	case "StopFailure":
		e.Kind = Failed
		err = read(h.Error, &e.Error)
	case "SessionEnd":
		var reason string

		err = read(h.Reason, &reason)

		switch reason {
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

	if err != nil {
		return Event{}, fmt.Errorf("%s: %w", h.Name, err)
	}

	return e, nil
}

// launched is the status of an agent or a workflow that goes on in the background.
const launched = "async_launched"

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
//
// What a part looks like is up to the event, and to the tool. So each stays as it came until [read] takes it, for an
// event that kiln needs it of.
type hookEvent struct {
	Name    string `json:"hook_event_name"`
	Session string `json:"session_id"`
	Agent   string `json:"agent_id"` // the agent that the event is of, and "" for the session itself
	Tool    string `json:"tool_name"`

	Source json.RawMessage `json:"source"`
	Prompt json.RawMessage `json:"prompt"`
	Reason json.RawMessage `json:"reason"`
	Error  json.RawMessage `json:"error"`
	Input  json.RawMessage `json:"tool_input"`
	Result json.RawMessage `json:"tool_response"`
	Said   json.RawMessage `json:"last_assistant_message"`
	Tasks  json.RawMessage `json:"background_tasks"`
}

// hookReply is what a hook answers any event but a PreToolUse. Block makes the session go on, with Reason as its
// next message. Message is for the developer.
type hookReply struct {
	Decision string `json:"decision,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Message  string `json:"systemMessage,omitempty"`

	Output *knowsReply `json:"hookSpecificOutput,omitempty"`
}

// knowsReply is what a hook answers an event to have the session know Context.
type knowsReply struct {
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

// readTool fills in what an event tells of its tool: the skill and its arguments, the work that the tool began in the
// background, or the answers to a question.
func (e *Event) readTool(h hookEvent) error {
	switch h.Tool {
	case "Agent":
		var result struct {
			Status string `json:"status"`
			Agent  string `json:"agentId"`
		}

		err := read(h.Result, &result)
		if result.Status == launched {
			e.Task = result.Agent
		}

		return err
	case "AskUserQuestion":
		var result struct {
			// Answers holds the answer to each part of the question, by that part.
			Answers map[string]string `json:"answers"`
		}

		err := read(h.Result, &result)

		e.Questions = slices.Sorted(maps.Keys(result.Answers))
		for _, question := range e.Questions {
			e.Words = append(e.Words, result.Answers[question])
		}

		return err
	case "SendMessage":
		var result struct {
			Resumed string `json:"resumedAgentId"` // the agent that had ended, and goes on by the message
		}

		err := read(h.Result, &result)
		e.Task = result.Resumed

		return err
	case "Skill":
		var input struct {
			Skill string `json:"skill"`
			Args  string `json:"args"`
		}

		var result struct {
			Status     string `json:"status"`
			Background bool   `json:"background"`
			Agent      string `json:"agentId"`
		}

		err := errors.Join(read(h.Input, &input), read(h.Result, &result))

		e.Skill, e.Args, e.Forked = strings.TrimPrefix(input.Skill, "/"), input.Args, result.Status == "forked"
		if result.Background {
			e.Task = result.Agent
		}

		return err
	case "Workflow":
		var result struct {
			Status string `json:"status"`
			Task   string `json:"taskId"`
		}

		err := read(h.Result, &result)
		if result.Status == launched {
			e.Task = result.Task
		}

		return err
	}

	return nil
}

// read decodes a part of an event into a variable, which keeps its value where the event lacks that part.
func read(part json.RawMessage, to any) error {
	if part == nil {
		return nil
	}

	return json.Unmarshal(part, to)
}
