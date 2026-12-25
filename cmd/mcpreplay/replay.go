package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"
)

const (
	ignored       = "<ignored>"
	kindModelCall = "model call"
)

// recording is what one replay of a scenario saw.
type recording struct {
	Server      server
	Calls       []call
	Fingerprint string
	ModelCalls  int
	Duration    time.Duration // from starting the server until it has stopped
	CallTime    time.Duration // of the tool calls alone
}

// mismatch is one reason a scenario does not pass. Step 0 is the scenario as a whole.
type mismatch struct {
	Step     int    `json:"step"`
	Name     string `json:"name,omitempty"`
	Kind     string `json:"kind"`
	Where    string `json:"where,omitempty"`
	Expected string `json:"expected"`
	Actual   string `json:"actual"`
	Hint     string `json:"hint,omitempty"`

	// call marks a change in the calls themselves, which explains the other mismatches of its step.
	call bool
}

func (w *workspace) replay(ctx context.Context, sc scenario, command []string, timeout time.Duration) (recording, []mismatch, error) {
	var rec recording
	if err := w.reset(); err != nil {
		return rec, nil, err
	}
	start := time.Now()
	c, err := startClient(ctx, w, command, timeout)
	if err != nil {
		return rec, nil, err
	}
	var broken []mismatch
	texts := map[string]string{}
	for i, st := range sc.Steps {
		args := mapStrings(st.Arguments, func(s string) string { return strings.ReplaceAll(s, repoMark, filepath.ToSlash(w.repo)) })
		asked := time.Now()
		outcome, raw, err := c.callTool(st.Tool, args)
		rec.CallTime += time.Since(asked)
		if err != nil {
			return rec, nil, c.fail(fmt.Sprintf("step %d (%s)", i+1, st.Name), err)
		}
		result, notes := w.normalResult(outcome, raw, st.Ignore)
		rec.Calls = append(rec.Calls, call{st.Name, st.Tool, st.Arguments, outcome, result})
		texts[st.Name] = allText(result)
		for _, m := range append(notes, checkExpected(st, rec.Calls[i], texts)...) {
			m.Step, m.Name = i+1, st.Name
			broken = append(broken, m)
		}
	}
	c.close()
	rec.Duration = time.Since(start)
	rec.Server, rec.ModelCalls = c.server, c.modelCalls
	rec.Fingerprint = fingerprint(w.repository, rec.Calls)
	if c.modelCalls > 0 {
		broken = append(broken, mismatch{Kind: kindModelCall, Expected: "0 model calls",
			Actual: fmt.Sprintf("%d sampling requests from the server, all refused", c.modelCalls),
			Hint:   "a replay runs no model; replay a tool that needs none"})
	}
	return rec, broken, nil
}

// normalResult keeps what an agent sees of an answer: content and structured content, or the code,
// message and data of a JSON-RPC error. Text becomes a list of lines, so a baseline reads and diffs line
// by line.
func (w *workspace) normalResult(outcome string, raw map[string]any, ignore []string) (map[string]any, []mismatch) {
	kept := map[string]string{"content": "content", "structuredContent": "structured"}
	if outcome == outcomeRPCError {
		kept = map[string]string{"code": "code", "message": "message", "data": "data"}
	}
	out := map[string]any{}
	for from, to := range kept {
		if v, ok := raw[from]; ok {
			out[to] = mapStrings(v, w.normalText)
		}
	}
	items, _ := out["content"].([]any)
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			continue
		}
		splitText(m)
		if resource, ok := m["resource"].(map[string]any); ok {
			splitText(resource)
		}
	}
	var notes []mismatch
	for _, p := range ignore {
		if !replaceAt(out, p, ignored) {
			notes = append(notes, mismatch{Kind: "ignore", Where: p, Expected: "a value to ignore", Actual: "nothing there",
				Hint: "correct or remove this ignore entry in the scenario"})
		}
	}
	base := strings.ToLower(filepath.Base(w.base))
	eachString("", out, func(where, s string) {
		if strings.Contains(strings.ToLower(s), base) {
			notes = append(notes, mismatch{Kind: "temporary path", Where: where, Expected: repoMark, Actual: short(s),
				Hint: "this form of the temporary directory is not normalized and changes every time: add " + where + " to the step's ignore list"})
		}
	})
	return out, notes
}

func splitText(m map[string]any) {
	delete(m, "_meta")
	if text, ok := m["text"].(string); ok {
		lines := []any{}
		for l := range strings.SplitSeq(text, "\n") {
			lines = append(lines, l)
		}
		m["text"] = lines
	}
}

// allText is what an answer says: its text, and the text values (not the field names) of its
// structured content or error.
func allText(result map[string]any) string {
	var b strings.Builder
	var add func(v any)
	add = func(v any) {
		switch t := v.(type) {
		case string:
			b.WriteString(t + "\n")
		case []any:
			for _, e := range t {
				add(e)
			}
		case map[string]any:
			for _, k := range sortedKeys(t) {
				add(t[k])
			}
		}
	}
	items, _ := result["content"].([]any)
	for _, item := range items {
		if m, ok := item.(map[string]any); ok {
			add(m["text"])
			if resource, ok := m["resource"].(map[string]any); ok {
				add(resource["text"])
			}
		}
	}
	add(result["structured"])
	add(result["message"])
	add(result["data"])
	return b.String()
}

// checkExpected checks what the scenario's author wrote, which holds with or without a baseline.
// texts holds the answers so far, this step's included.
func checkExpected(st step, answer call, texts map[string]string) []mismatch {
	var out []mismatch
	if answer.Outcome != st.Outcome {
		out = append(out, mismatch{Kind: "outcome", Expected: st.Outcome, Actual: short(answer.summary()),
			Hint: "the scenario's expect.outcome does not hold"})
	}
	for _, m := range st.Mentions {
		if !strings.Contains(texts[st.Name], m) {
			out = append(out, mismatch{Kind: "mention", Expected: "an answer containing " + short(m), Actual: short(answer.summary()),
				Hint: "the scenario's expect.mentions does not hold"})
		}
	}
	for _, arg := range sortedKeys(st.Arguments) {
		from, ok := st.From[arg]
		if !ok {
			continue
		}
		if value := st.Arguments[arg].(string); !strings.Contains(texts[from], value) {
			out = append(out, mismatch{Kind: "origin", Where: "/arguments/" + pointerKey(arg),
				Expected: "a value step " + from + " answered with", Actual: short(value),
				Hint: "an agent could not have learned this value from that answer"})
		}
	}
	return out
}

// secretForms are the shapes of common credentials. This is a last look before a baseline is
// written, not a scanner.
var secretForms = regexp.MustCompile(`sk-[A-Za-z0-9_-]{20,}|gh[pousr]_[A-Za-z0-9]{20,}|github_pat_[A-Za-z0-9_]{20,}|AKIA[0-9A-Z]{16}|xox[abprs]-[A-Za-z0-9-]{10,}|-----BEGIN [A-Z ]*PRIVATE KEY`)

// checkPrivate refuses to record a credential or this account's home directory. It names the place
// and never the value.
func checkPrivate(calls []call) error {
	home, err := os.UserHomeDir()
	if err != nil || len(home) < 4 {
		home = ""
	}
	for i, c := range calls {
		found := ""
		eachString("", map[string]any{"arguments": c.Arguments, "result": c.Result}, func(where, s string) {
			switch {
			case found != "":
			case secretForms.MatchString(s):
				found = where + " looks like it holds a credential"
			case home != "" && pathForms(home).MatchString(s):
				found = where + " holds your home directory"
			}
		})
		if found != "" {
			return fmt.Errorf("step %d (%s): %s; a baseline is committed, so nothing was written", i+1, c.Step, found)
		}
	}
	return nil
}
