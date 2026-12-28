package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
)

// allowed is what the model answers to auto mode, which asks it whether a command may run.
const allowed = "<block>no</block>"

// block is a part of a message that the model sends.
type block map[string]any

// message is one of a conversation. Content is a string, or a list of blocks.
type message struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

// model answers Claude Code by a script, in place of a model.
type model struct{ sessions []script }

// part is what the model does once it heard some words: a turn for each time that it is asked from then on. After those
// it takes the last one again, such as when its review ends.
type part struct {
	hears string
	turns []turn
}

// request is what the model reads of what Claude Code asks: https://platform.claude.com/docs/en/api/messages
type request struct {
	Stream   bool      `json:"stream"`
	Messages []message `json:"messages"`
	Tools    []struct {
		Name string `json:"name"`
	} `json:"tools"`
}

// script is what the model does in one session. A part counts only after the words of all parts before it.
type script []part

// turn is one answer of the model: words, and a tool to call unless that is "". One that stays never ends.
type turn struct {
	says  string
	tool  string
	input map[string]string
	stays bool
}

// ServeHTTP implements [http.Handler]. All that Claude Code would send elsewhere comes here too, as to a proxy, and is
// refused.
func (m model) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var asked request

	if r.Method != http.MethodPost || r.URL.Path != "/v1/messages" {
		http.Error(w, "{}", http.StatusNotFound)
		return
	}

	if err := json.NewDecoder(r.Body).Decode(&asked); err != nil {
		http.Error(w, "{}", http.StatusBadRequest)
		return
	}

	does := turn{says: allowed}
	if slices.ContainsFunc(asked.Tools, func(t struct {
		Name string `json:"name"`
	}) bool {
		return t.Name == "Bash"
	}) {
		does = m.next(asked.Messages)
	}

	answer(w, does, fmt.Sprint(len(asked.Messages)), asked.Stream, r.Context().Done())
}

// next is the turn that a conversation has come to.
func (m model) next(said []message) turn {
	for _, s := range m.sessions {
		if at, ok := s.next(said); ok {
			return at
		}
	}

	return turn{says: "No journey has a session like this."}
}

// next returns the turn that a conversation has come to in this script. ok is false where the conversation has not
// heard the words of the first part.
func (s script) next(said []message) (does turn, ok bool) {
	from := 0
	for _, p := range s {
		heard := slices.IndexFunc(said[from:], func(m message) bool {
			return m.Role == "user" && strings.Contains(string(m.Content), p.hears)
		})
		if heard < 0 {
			break
		}

		from += heard
		asked := 0

		for _, m := range said[from:] {
			if m.Role == "assistant" {
				asked++
			}
		}

		ok, does = true, p.turns[min(asked, len(p.turns)-1)]
	}

	return does, ok
}

// answer writes a turn as the model's API does, in a stream or whole. A turn that stays lasts until gone.
func answer(w http.ResponseWriter, does turn, id string, stream bool, gone <-chan struct{}) {
	blocks, reason := []block{{"type": "text", "text": does.says}}, "end_turn"
	if does.tool != "" {
		reason = "tool_use"
		blocks = append(blocks, block{"type": "tool_use", "id": "toolu_" + id, "name": does.tool, "input": does.input})
	}

	used := block{"input_tokens": 1, "output_tokens": 1}
	whole := block{"id": "msg_" + id, "type": "message", "role": "assistant", "model": "claude", "content": blocks,
		"stop_reason": reason, "usage": used}

	if !stream {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(whole) // Claude Code may be gone

		return
	}

	w.Header().Set("Content-Type", "text/event-stream")

	whole["content"], whole["stop_reason"] = []block{}, nil
	send(w, "message_start", block{"message": whole})

	for i, b := range blocks {
		start, delta := block{"type": "text", "text": ""}, block{"type": "text_delta", "text": b["text"]}
		if b["type"] == "tool_use" {
			input, _ := json.Marshal(b["input"]) // strings always do
			start = block{"type": "tool_use", "id": b["id"], "name": b["name"], "input": block{}}
			delta = block{"type": "input_json_delta", "partial_json": string(input)}
		}

		send(w, "content_block_start", block{"index": i, "content_block": start})
		send(w, "content_block_delta", block{"index": i, "delta": delta})
		send(w, "content_block_stop", block{"index": i})
	}

	if does.stays {
		_ = http.NewResponseController(w).Flush()

		<-gone

		return
	}

	send(w, "message_delta", block{"delta": block{"stop_reason": reason}, "usage": used})
	send(w, "message_stop", block{})
}

func send(w io.Writer, event string, data block) {
	data["type"] = event
	text, _ := json.Marshal(data)
	fmt.Fprintf(w, "event: %s\ndata: %s\n\n", event, text)
}
