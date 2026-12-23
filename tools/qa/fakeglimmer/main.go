// Command fakeglimmer is a stand-in for the model, for testing the chat page
// without one: it speaks the same protocol and does what the last message
// says. Point GLIMMER_URL at it (any key works).
//
// A message is a list of steps, one on each line:
//
//	say TEXT           write TEXT (\n is a line end)
//	think TEXT
//	words N            write N words
//	pause SECONDS
//	call NAME JSON     call a tool; the reply goes on after it
//	cut                end at the length limit
//	fail TEXT          end with an error
//	echo               write back everything it was sent, for the tests to read
//
// Anything else is answered with "You said: ...".
package main

import (
	"encoding/json"
	"flag"
	"fmt"
	"github.com/monstercameron/earlcameroncom2027/tools/qa/parrot"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

type message struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
	Calls   []any           `json:"tool_calls"`
}

func (m message) text() string {
	var s string
	if json.Unmarshal(m.Content, &s) == nil {
		return s
	}
	var parts []struct{ Type, Text string }
	_ = json.Unmarshal(m.Content, &parts)
	for _, p := range parts {
		if p.Type == "text" {
			s += p.Text
		} else {
			s += "[picture]"
		}
	}
	return s
}

func main() {
	addr := flag.String("addr", "127.0.0.1:8799", "address")
	pace := flag.Duration("pace", 8*time.Millisecond, "between words")
	flag.Parse()
	http.HandleFunc("GET /v1/models", func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"data":[{"id":"fake"}]}`)
	})
	http.HandleFunc("GET /health", func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"status":"ok"}`) })
	http.HandleFunc("POST /v1/chat/completions", func(w http.ResponseWriter, r *http.Request) { answer(w, r, *pace) })
	bird := &parrot.Bird{Pace: 8}
	http.Handle("/v1/audio/", bird.Handler())
	http.Handle("/parrot/", bird.Handler())
	log.Println("listening on", *addr)
	log.Fatal(http.ListenAndServe(*addr, nil))
}

func answer(w http.ResponseWriter, r *http.Request, pace time.Duration) {
	raw, _ := io.ReadAll(r.Body)
	var in struct {
		Messages []message `json:"messages"`
		Stream   bool      `json:"stream"`
		Effort   string    `json:"reasoning_effort"`
	}
	if err := json.Unmarshal(raw, &in); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	system := ""
	if len(in.Messages) > 0 && in.Messages[0].Role == "system" {
		system = in.Messages[0].text()
	}
	ask, done := "", 0 // the last question, and how many of its calls have been answered
	for _, m := range in.Messages {
		switch t := m.text(); {
		case m.Role == "user" && strings.HasPrefix(t, "(Earl adds this"): // it steers a reply
			_, ask, _ = strings.Cut(t, "\n")
			done = 0
		case m.Role == "user" && strings.HasPrefix(t, "(Earl wants the answer now"):
			ask, done = "say Here is what I have.", 0
		case m.Role == "user" && !strings.HasPrefix(t, "("):
			ask, done = t, 0
		case m.Role == "tool":
			done++
		}
	}
	send := func(v any) {
		b, _ := json.Marshal(v)
		fmt.Fprintf(w, "data: %s\n\n", b)
		w.(http.Flusher).Flush()
	}
	delta := func(d map[string]any) {
		send(map[string]any{"choices": []any{map[string]any{"delta": d}}})
	}
	end := func(why string) {
		send(map[string]any{"choices": []any{map[string]any{"delta": map[string]any{}, "finish_reason": why}}})
		send(map[string]any{"choices": []any{}, "usage": map[string]any{"prompt_tokens": len(raw) / 4, "completion_tokens": 42}})
		_, _ = io.WriteString(w, "data: [DONE]\n\n")
	}
	if !in.Stream || !strings.HasPrefix(system, "You are Glimmer") { // a title, a summary and so on
		text := task(system, ask)
		if in.Stream {
			delta(map[string]any{"content": text})
			end("stop")
			return
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": text}, "finish_reason": "stop"}}})
		return
	}
	wait := func(d time.Duration) bool {
		select {
		case <-time.After(d):
			return true
		case <-r.Context().Done():
			return false
		}
	}
	write := func(kind, s string) {
		for _, p := range strings.SplitAfter(strings.ReplaceAll(s, `\n`, "\n"), " ") {
			delta(map[string]any{kind: p})
			if !wait(pace) {
				return
			}
		}
	}
	// What the page adds around a question isn't part of the script.
	if i := strings.LastIndex(ask, "</file>"); i >= 0 {
		ask = ask[i+7:]
	}
	if i := strings.Index(ask, "\n\n(Sent "); i >= 0 {
		ask = ask[:i]
	}
	known, call := false, 0
	for _, line := range strings.Split(strings.TrimSpace(ask), "\n") {
		do, rest, _ := strings.Cut(line, " ")
		if call < done && do != "call" { // before a call that has been answered
			continue
		}
		known = true
		switch do {
		case "say":
			write("content", rest)
		case "think":
			write("reasoning_content", rest)
		case "words":
			n, _ := strconv.Atoi(rest)
			for i := range n {
				delta(map[string]any{"content": fmt.Sprintf("word%d ", i+1)})
				if !wait(pace) {
					return
				}
			}
		case "pause":
			s, _ := strconv.ParseFloat(rest, 64)
			if !wait(time.Duration(s * float64(time.Second))) {
				return
			}
		case "call":
			if call++; call <= done {
				continue
			}
			name, args, _ := strings.Cut(rest, " ")
			if args == "" {
				args = "{}"
			}
			delta(map[string]any{"tool_calls": []any{map[string]any{"index": 0, "id": fmt.Sprintf("c%d-%d", call, time.Now().UnixNano()), "function": map[string]any{"name": name, "arguments": ""}}}})
			for len(args) > 0 {
				n := min(12, len(args))
				for n < len(args) && args[n]&0xC0 == 0x80 {
					n++
				}
				delta(map[string]any{"tool_calls": []any{map[string]any{"index": 0, "function": map[string]any{"arguments": args[:n]}}}})
				args = args[n:]
				if !wait(pace) {
					return
				}
			}
			end("tool_calls")
			return
		case "cut":
			end("length")
			return
		case "fail":
			send(map[string]any{"error": map[string]any{"message": rest}})
			return
		case "echo":
			b, _ := json.MarshalIndent(in.Messages, "", " ")
			delta(map[string]any{"content": "```json\n" + strings.ReplaceAll(string(b), "```", "` ` `") + "\n```\neffort: " + in.Effort})
		default:
			known = false
		}
		if !known {
			break
		}
	}
	if !known {
		write("content", "You said: "+strings.Join(strings.Fields(ask), " "))
	}
	end("stop")
}

// task answers the page's own small requests, which ask in their system
// message.
func task(system, ask string) string {
	switch {
	case strings.Contains(system, "Given the end of a conversation"):
		return "say more about it\nsay an example\nsay the opposite"
	case strings.Contains(system, "start a new conversation"):
		return "say plan my week\nsay a joke\nsay a fact\nsay a recipe"
	case strings.Contains(system, "describe") || strings.Contains(system, "Describe"):
		return "Short sentences. Dry humour."
	case strings.Contains(system, "You finish what a person is typing"):
		if _, typed, ok := strings.Cut(ask, "They have typed:\n"); ok {
			return typed + " about the harbour"
		}
		return "say what comes next"
	case strings.Contains(system, "You keep notes"):
		return "### Work\nEarl builds a website in Go.\n\n### Now\nEarl is testing the chat page."
	case strings.Contains(system, "You sum up the beginning"):
		return "### So far\nThe reader tried many things out."
	case strings.Contains(system, "look back at a month"):
		return "### Testing\nYou tried everything out.\n\n**Still open:** the landing."
	case strings.Contains(system, "name conversations"):
		f := strings.Fields(strings.TrimPrefix(ask, "First message:"))
		return "About " + strings.Join(f[:min(3, len(f))], " ")
	}
	return "Fine."
}
