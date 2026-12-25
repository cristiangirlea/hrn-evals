package main

import (
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
)

const (
	statusPass       = "pass"
	statusFail       = "fail"
	statusUnapproved = "unapproved"
	statusError      = "error"
)

// report is what run prints. Its JSON form is for scripts; docs/mcp-replay.md lists the fields.
type report struct {
	Schema     string           `json:"schema"`
	Suite      string           `json:"suite"`
	Repository string           `json:"repository"`
	SetupMS    float64          `json:"setup_ms"`
	Passed     int              `json:"passed"`
	Scenarios  []scenarioReport `json:"scenarios"`
}

type scenarioReport struct {
	Name        string     `json:"name"`
	Objective   string     `json:"objective"`
	Status      string     `json:"status"`
	Fingerprint string     `json:"fingerprint,omitempty"`
	Baseline    int        `json:"baseline"` // 0: none approved yet
	Approved    string     `json:"approved_fingerprint,omitempty"`
	Server      server     `json:"server"`
	Replays     int        `json:"replays"`
	ToolCalls   int        `json:"tool_calls"` // over all replays
	ModelCalls  int        `json:"model_calls"`
	ReplayMS    []float64  `json:"replay_ms"` // each replay, starting and stopping the server included
	CallsMS     []float64  `json:"calls_ms"`  // the tool calls of each replay alone
	Mismatches  []mismatch `json:"mismatches"`
	Error       string     `json:"error,omitempty"`

	expected, actual []call
	// wanted is the scenario author's expectation per step, shown while no baseline exists.
	wanted []string
	// blocking are the mismatches no approval can settle: a broken expectation or an unstable answer.
	blocking []mismatch
}

func median(ms []float64) string {
	if len(ms) == 0 {
		return "-"
	}
	return fmt.Sprintf("%.1f ms", slices.Sorted(slices.Values(ms))[len(ms)/2])
}

func milliseconds(d time.Duration) float64 {
	return float64(d.Round(100*time.Microsecond)) / float64(time.Millisecond)
}

// write prints the report as Markdown. Full answers follow a scenario that has no baseline yet, since
// approving means having read them, and every scenario when answers is set.
func (r report) write(out io.Writer, answers bool) {
	p := func(format string, a ...any) { fmt.Fprintf(out, format+"\n", a...) }
	p("# MCP scenario replay: %s\n", code(r.Suite))
	p("| Scenario | Result | Fingerprint | Baseline | Replays | Median replay | of that, calls |")
	p("|---|---|---|---|---:|---:|---:|")
	toolCalls, modelCalls := 0, 0
	for _, s := range r.Scenarios {
		toolCalls, modelCalls = toolCalls+s.ToolCalls, modelCalls+s.ModelCalls
		approved := "none"
		if s.Baseline > 0 {
			approved = baselineFile(s.Baseline)
		}
		p("| %s | %s | %s | %s | %d | %s | %s |", s.Name, strings.ToUpper(s.Status), shortDigest(s.Fingerprint), approved, s.Replays, median(s.ReplayMS), median(s.CallsMS))
	}
	p("\n%d of %d passed. %d tool calls, %d model calls. Setup took %.0f ms. Repository %s.",
		r.Passed, len(r.Scenarios), toolCalls, modelCalls, r.SetupMS, shortDigest(r.Repository))
	for _, s := range r.Scenarios {
		s.write(p)
		if answers || s.Status == statusUnapproved {
			s.writeAnswers(p)
		}
	}
}

func (s scenarioReport) writeAnswers(p func(string, ...any)) {
	p("\n### Answers\n")
	for i, c := range s.actual {
		p("%d. %s\n\n```json", i+1, code(c.key()))
		for l := range strings.SplitSeq(string(encodeJSON(c.Result, "  ")), "\n") {
			p("%s", printable(l))
		}
		p("```\n")
	}
}

func (s scenarioReport) write(p func(string, ...any)) {
	p("\n## %s: %s\n", s.Name, strings.ToUpper(s.Status))
	p("%s\n", plain(s.Objective))
	if s.Server.Name != "" {
		p("Server: %s\n", code(strings.TrimSpace(s.Server.Name+" "+s.Server.Version)))
	}
	if s.Error != "" {
		p("The replay did not finish:\n")
		for l := range strings.SplitSeq(s.Error, "\n") {
			p("    %s", printable(l))
		}
		return
	}
	p("| Step | Call | Expected | Actual | |")
	p("|---|---|---|---|---|")
	broken := map[int]bool{}
	for _, m := range s.Mismatches {
		broken[m.Step] = true
	}
	for i := range max(len(s.expected), len(s.actual)) {
		var name, called, expected, actual string
		if i < len(s.expected) {
			expected = s.expected[i].summary()
			called = s.expected[i].key()
		}
		if i < len(s.actual) {
			name, called, actual = s.actual[i].Step, s.actual[i].key(), s.actual[i].summary()
		}
		if len(s.expected) == 0 {
			expected = s.wanted[i]
		}
		mark := "same"
		switch {
		case len(s.expected) == 0:
			mark = "new"
		case expected == "" || actual == "" || s.expected[i].key() != s.actual[i].key():
			mark = "**other call**"
		case broken[i+1]:
			mark = "**differs**"
		}
		p("| %d %s | %s | %s | %s | %s |", i+1, name, cell(called), cell(expected), cell(actual), mark)
	}
	p("\nFingerprint: %s", code(s.Fingerprint))
	if s.Approved != "" && s.Approved != s.Fingerprint {
		p("\nApproved: %s (%s)", code(s.Approved), baselineFile(s.Baseline))
	}
	if len(s.Mismatches) > 0 {
		p("\n### First mismatch\n")
		writeMismatches(p, s.Mismatches)
	}
}

// writeMismatches gives the first in full and up to nine more on a line each.
func writeMismatches(p func(string, ...any), all []mismatch) {
	first := all[0]
	p("- %s: %s", first.place(), first.Kind)
	if first.Where != "" {
		p("- At: %s", code(first.Where))
	}
	p("- Expected: %s", code(first.Expected))
	p("- Actual: %s", code(first.Actual))
	if first.Hint != "" {
		p("- Meaning: %s", plain(first.Hint))
	}
	if len(all) == 1 {
		return
	}
	p("\n%d more:\n", len(all)-1)
	for i, m := range all[1:] {
		if i == 9 {
			p("- and %d others (--json lists all)", len(all)-10)
			return
		}
		p("- %s: expected %s, actual %s", strings.TrimSpace(m.place()+", "+m.Kind+" "+code(m.Where)), code(m.Expected), code(m.Actual))
	}
}

func (m mismatch) place() string {
	if m.Step == 0 {
		return "Whole scenario"
	}
	return strings.TrimSpace(fmt.Sprintf("Step %d %s", m.Step, m.Name))
}

// summary is an answer on one line: its outcome and the first line of its text.
func (c call) summary() string {
	items, _ := c.Result["content"].([]any)
	for _, item := range items {
		m, _ := item.(map[string]any)
		lines, _ := m["text"].([]any)
		for len(lines) > 0 && lines[len(lines)-1] == "" {
			lines = lines[:len(lines)-1]
		}
		if len(lines) == 0 {
			continue
		}
		more := ""
		if len(lines) > 1 {
			more = fmt.Sprintf(" (+%d lines)", len(lines)-1)
		}
		return fmt.Sprintf("%s: %v%s", c.Outcome, lines[0], more)
	}
	return c.Outcome + ": " + compact(c.Result)
}

func shortDigest(d string) string {
	if len(d) > len("sha256:")+12 {
		return d[:len("sha256:")+12]
	}
	if d == "" {
		return "-"
	}
	return d
}

const shown = 200

// printable shows control, format and other invisible characters as escapes: answers come from the
// server, and a terminal would obey them.
func printable(s string) string {
	var b strings.Builder
	for _, r := range s {
		if unicode.IsPrint(r) {
			b.WriteRune(r)
			continue
		}
		q := strconv.QuoteRune(r)
		b.WriteString(q[1 : len(q)-1])
	}
	return b.String()
}

func short(s string) string { return window(printable(s), 0) }

func window(s string, from int) string {
	r := []rune(s)
	before, after := "", ""
	if from > 0 {
		r, before = r[from:], "…"
	}
	if len(r) > shown {
		r, after = r[:shown], "…"
	}
	return before + string(r) + after
}

// shortPair shortens two differing texts to the same stretch, so the difference stays in sight.
func shortPair(a, b string) (string, string) {
	a, b = printable(a), printable(b)
	ra, rb := []rune(a), []rune(b)
	at := 0
	for at < len(ra) && at < len(rb) && ra[at] == rb[at] {
		at++
	}
	from := 0
	if at > shown*3/4 {
		from = at - shown/4
	}
	return window(a, from), window(b, from)
}

// code makes a Markdown code span that s cannot close early.
func code(s string) string {
	s = printable(s)
	if s == "" {
		return ""
	}
	fence := "`"
	for strings.Contains(s, fence) {
		fence += "`"
	}
	if fence != "`" || strings.HasPrefix(s, " ") {
		s = " " + s + " "
	}
	return fence + s + fence
}

func cell(s string) string { return strings.ReplaceAll(code(window(s, 0)), "|", `\|`) }

// plain is text of ours or the scenario author's, kept to one line and free of HTML.
func plain(s string) string {
	return strings.ReplaceAll(printable(strings.Join(strings.Fields(s), " ")), "<", "&lt;")
}
