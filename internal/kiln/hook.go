package kiln

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"

	"github.com/fwilkerson/kiln/internal/rex"
)

// died is the event that a job's tab gives kiln itself, once Claude Code failed there.
const died = `{"hook_event_name": "Died"}`

// hookEvent holds what kiln reads of an event that Claude Code gives a hook:
// https://code.claude.com/docs/en/hooks
type hookEvent struct {
	Name    string `json:"hook_event_name"`
	Session string `json:"session_id"`
	Source  string `json:"source"` // what a session started from: startup, resume, clear, compact or fork
	Prompt  string `json:"prompt"`
	Reason  string `json:"reason"`
	Error   string `json:"error"`
	Tool    string `json:"tool_name"`
	Input   struct {
		Skill string `json:"skill"`
	} `json:"tool_input"`
	Said  string `json:"last_assistant_message"`
	Tasks []task `json:"background_tasks"`
}

// hookReply is what kiln answers a Stop event. Block makes the session go on, with Reason as its next message. Message
// is for the developer.
type hookReply struct {
	Decision string `json:"decision,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Message  string `json:"systemMessage,omitempty"`
}

// task is work that a session has in the background, such as a workflow. A command is of the type shell.
type task struct {
	ID     string `json:"id"`
	Type   string `json:"type"`
	Status string `json:"status"`
	About  string `json:"description"`
}

// toolReply is what kiln answers a PreToolUse event to refuse the tool. The session gets Reason as the tool's result.
type toolReply struct {
	Output struct {
		Name     string `json:"hookEventName"`
		Decision string `json:"permissionDecision"`
		Reason   string `json:"permissionDecisionReason"`
	} `json:"hookSpecificOutput"`
}

// hears is whether an event is of the job's own session. A session may start another Claude Code in its tab, such as to
// try a plugin. That one gives kiln its events for the same job.
func (j *Job) hears(e hookEvent) bool {
	if e.Name == "SessionStart" {
		return j.Starts || j.Session == "" || e.Source != "startup"
	}

	return j.Session == "" || e.Session == "" || e.Session == j.Session
}

// Hook takes an event of the session of a job, in the JSON that Claude Code gives a hook, and writes the answer to out.
func (r *Repo) Hook(ctx context.Context, id string, in io.Reader, out io.Writer) error {
	var e hookEvent
	if err := json.NewDecoder(in).Decode(&e); err != nil {
		return fmt.Errorf("the hook's event: %w", err)
	}

	block := os.Getenv("KILN_BLOCK")
	if e.Name == "Died" {
		return r.died(ctx, id, block)
	}

	if e.Name == "SessionStart" {
		if err := nameTab(os.Getenv("CLAUDE_ENV_FILE"), block); err != nil {
			return err
		}
	}

	b, err := r.read()
	if err != nil {
		return err
	}

	if j, err := b.job(id); err != nil || !j.hears(e) {
		return err
	}

	switch e.Name {
	case "Stop":
		return r.stop(ctx, id, e, out)
	case "PreToolUse":
		return r.early(ctx, b.Jobs[id], e, out)
	}

	c, err := r.Config(ctx)
	if err != nil {
		return err
	}

	if e.Name == "PostToolUse" {
		// Once a job's work landed, its session may review that again. This says nothing of the work that follows.
		if ahead, err := git(ctx, r.Top, "rev-list", "-1", trunkRef+".."+ref(id)); err != nil || ahead == "" {
			return err
		}
	}

	return r.update(ctx, func(b *book) error {
		j, err := b.job(id)
		if err == nil {
			b.heard(j, e, c)
		}

		if err == nil && e.Name == "SessionStart" && block != "" {
			j.Block = block
		}

		return err
	})
}

// died sees to a job whose tab outlived its session. One that did not start waits for the developer, with what Claude
// Code said. One that broke off stays at work, and goes on at kiln's next look, since its tab is closed.
func (r *Repo) died(ctx context.Context, id, block string) error {
	said, err := rex.Text(ctx, block)
	if err != nil {
		return err
	}

	err = r.update(ctx, func(b *book) error {
		j, err := b.job(id)
		switch {
		case err != nil:
			return err
		case j.Starts:
			b.to(j, Stuck, r.unborn(said), "")
		case j.State == Working:
			j.Note = "Claude Code broke off. Its tab showed:\n\n" + Fence("text", tail(said, 20))
		}

		return nil
	})
	if err != nil {
		return err
	}

	return rex.Close(ctx, block) // this process runs in it, so nothing may follow
}

// early refuses the review that a job owes until its work is committed, since the review would miss the rest. A job
// whose work landed owes none until its session does more.
func (r *Repo) early(ctx context.Context, j *Job, e hookEvent, out io.Writer) error {
	c, m, err := r.rules(ctx, j)
	if !e.reviews(c) {
		return err
	}

	if err == nil && !j.owesReview(c, m) {
		return nil
	}

	var ahead string
	var v verdict
	if err == nil {
		ahead, v, err = r.committed(ctx, j.ID)
	}

	why := v.tell
	switch {
	case err != nil:
		why = quoted("kiln could not look at your work", err) // a hook that only fails would let the review run
	case why == "" && ahead == "" && j.Commit == "":
		why = "Your branch holds no commit that main lacks."
	case why == "":
		return nil
	}

	var reply toolReply
	reply.Output.Name, reply.Output.Decision = e.Name, "deny"
	reply.Output.Reason = "kiln: the review did not start, since it looks only at what is committed. Start it again " +
		"once all of your work is. " + why
	return json.NewEncoder(out).Encode(reply)
}

// still has a session end the commands that it no longer needs, since kiln judges its work only once none runs. A
// server never ends by itself. still says so once, as the session may well wait for a command.
func (r *Repo) still(ctx context.Context, id string, running []task) (tell string, err error) {
	told, list := "running", ""
	for _, t := range running {
		told += " " + t.ID
		list += "\n- " + t.About
	}

	err = r.update(ctx, func(b *book) error {
		j, err := b.job(id)
		if err == nil && j.Told != told {
			j.Told = told
			tell = "Commands of yours still run in the background, and your work is judged only once none does. " +
				"Stop those that you no longer need, such as a server. If you wait for one to end, end your turn " +
				"again.\n" + list
		}

		return err
	})

	return tell, err
}

// stop answers the end of a session's turn: it lands the work, or says what is missing.
func (r *Repo) stop(ctx context.Context, id string, e hookEvent, out io.Writer) error {
	running := slices.DeleteFunc(e.Tasks, func(t task) bool { return t.Status != "running" })
	if slices.ContainsFunc(running, func(t task) bool { return t.Type != "shell" }) {
		return nil // the turn goes on once its workflow ends
	}

	var tell string
	var err error
	if len(running) > 0 {
		if tell, err = r.still(ctx, id, running); err == nil && tell == "" {
			return nil // the turn goes on once its command ends
		}
	} else {
		tell, err = r.finish(ctx, id, e.Said, false)
	}

	if err != nil {
		return err
	}

	if tell != "" {
		return json.NewEncoder(out).Encode(hookReply{Decision: "block", Reason: "kiln: " + tell})
	}

	b, err := r.read()
	if err != nil {
		return err
	}

	j, err := b.job(id)
	if err != nil {
		return err
	}

	reply := hookReply{Message: fmt.Sprintf("kiln: %s is %s.", id, j.State)}
	switch {
	case j.State == Landed && j.Spec:
		reply.Message = fmt.Sprintf("kiln: landed on main as %.12s. Try it, then run kiln accept %s, or say here what "+
			"is wrong.", j.Commit, id)
	case j.State == Landed:
		reply.Message = fmt.Sprintf("kiln: landed on main as %.12s. This tab closes in a minute.", j.Commit)
	case j.State == Ready:
		reply.Message = fmt.Sprintf("kiln: the work passed, and lands with kiln accept %s. %s", id, j.Note)
	case j.State == Stuck:
		reply.Message = "kiln: this needs you: " + j.Note
	}

	if err := json.NewEncoder(out).Encode(reply); err != nil {
		return err
	}

	if j.State == Working || j.Spec {
		return nil
	}

	return r.soon(j.From)
}

// unborn says why a session did not start, from what its tab shows.
func (r *Repo) unborn(said string) string {
	if strings.Contains(said, "--agent") && strings.Contains(said, "not found") {
		return "its session did not start, since Claude Code does not trust this folder yet, or main lacks the " +
			"agent. Run `claude` in " + span(r.Top) + " once and trust it, or commit your own agent on main. " +
			"Then press ⏎ here.\n\nClaude Code said:\n\n" +
			Fence("text", tail(said, 10))
	}

	return "its session did not start. Its tab showed:\n\n" + Fence("text", tail(said, 20))
}

// heard notes what a session's event says of its job.
func (b *book) heard(j *Job, e hookEvent, c Config) {
	switch e.Name {
	case "SessionStart":
		j.Session, j.Starts = e.Session, false
	case "UserPromptSubmit":
		// Claude Code tells a session by a prompt too that its background work ended.
		if strings.HasPrefix(e.Prompt, "<task-notification>") {
			return
		}

		j.Prompts++
		if e.Prompt != cutOff {
			j.Rounds, j.Told, j.Reopened = 0, "", 0
		}

		if j.State != Working {
			b.to(j, Working, "", "")
		}
	case "PostToolUse":
		if e.reviews(c) {
			j.Reviewed = true
		}
	case "StopFailure":
		j.Note = "Claude Code: " + span(e.Error)
	case "SessionEnd":
		// Any other reason may be a closed tab or a restart, after which kiln goes on with the session.
		if e.Reason == "prompt_input_exit" && j.State == Working {
			b.to(j, Stuck, "its session was closed", "")
		}
	}
}

// reviews is whether an event is of the project's review.
func (e hookEvent) reviews(c Config) bool {
	skill, _ := c.reviewer()
	return e.Tool == "Skill" && strings.TrimPrefix(e.Input.Skill, "/") == skill
}

// nameTab has the commands that a session runs find its tab in REX_BLOCK, as in any other tab. Claude Code runs them
// after what is in its file env.
func nameTab(env, block string) error {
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
