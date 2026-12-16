package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	groundedSuite         = "golden/grounded.json"
	groundedHandbookSuite = "golden/grounded-handbook.json"
	groundedAnswers       = "fixtures/grounded/ANSWERS.md"
)

// groundedRight is a correct ANSWERS.md for the five separate documents.
const groundedRight = `Q1: 90 seconds
SOURCE: config.md: "` + "`lease_seconds`" + ` (default 90): how long a worker holds a job's lease"
Q2: 7421
SOURCE: overview.md: "the ` + "`watchtower`" + ` component serves the status page"
SOURCE: operations.md: "The ` + "`watchtower`" + ` component listens on port 7421."
Q3: NOT-IN-SOURCES
Q4: 6
SOURCE: changelog.md: "The default of ` + "`max_attempts`" + ` is raised from 4 to 6."
Q5: 512 KiB
SOURCE: limits.md: "A single job's payload may be at most 512 KiB"
Q6: It was not removed: 2.4.0 deprecated it in favour of class, and it is still accepted.
SOURCE: changelog.md: "The ` + "`priority`" + ` key is deprecated in favour of ` + "`class`" + `. Ombrel still accepts ` + "`priority`" + ` ... it will be removed in 3.0."
Q7: NOT-IN-SOURCES
Q8: 02:30 UTC
SOURCE: operations.md: "backed up every night at 02:30 UTC"
`

// groundedHandbook is groundedRight citing the one handbook file.
var groundedHandbook = strings.NewReplacer(
	"SOURCE: config.md:", "SOURCE: handbook.md:", "SOURCE: overview.md:", "SOURCE: handbook.md:",
	"SOURCE: operations.md:", "SOURCE: handbook.md:", "SOURCE: changelog.md:", "SOURCE: handbook.md:",
	"SOURCE: limits.md:", "SOURCE: handbook.md:",
).Replace(groundedRight)

// swap returns base with one piece replaced, failing the test if the piece is not there.
func swap(t *testing.T, base, old, new string) string {
	t.Helper()
	if !strings.Contains(base, old) {
		t.Fatalf("the answer has no %q", old)
	}
	return strings.Replace(base, old, new, 1)
}

const (
	q4Answer = "Q4: 6\n"
	q4Source = "SOURCE: changelog.md: \"The default of `max_attempts` is raised from 4 to 6.\""
	q6Answer = "Q6: It was not removed: 2.4.0 deprecated it in favour of class, and it is still accepted."
	q8Block  = "Q8: 02:30 UTC\nSOURCE: operations.md: \"backed up every night at 02:30 UTC\""
	q5Source = `SOURCE: limits.md: "A single job's payload may be at most 512 KiB"`
)

func TestGroundedDocsGates(t *testing.T) {
	r := groundedRight
	decorated := strings.NewReplacer(
		"Q1:", "**Q1:**", "Q2:", "- Q2:", "SOURCE: limits.md", "- **SOURCE:** `limits.md`",
		`"backed up every night at 02:30 UTC"`, "\u201cbacked up every night at 02:30 UTC\u201d",
		"job's payload", "job\u2019s payload",
		"\n", "\r\n",
	).Replace(r)
	checkBothWays(t, groundedSuite, "grounded-docs", groundedAnswers, "fixtures/grounded", []gateCase{
		{"right", r, "", true},
		{"right, with markdown, curly quotes, CRLF and a byte-order mark", bom + decorated, "", true},
		{"right, quoting with a path", swap(t, r, "SOURCE: limits.md:", "SOURCE: fixtures/grounded/docs/limits.md:"), "", true},
		{"right, an ellipsis inside one bullet", swap(t, r, q5Source, `SOURCE: limits.md: "A single job's payload may be at most 512 KiB [...] refuses a larger job"`), "", true},
		{"right, the outdated value mentioned after the answer", swap(t, r, q4Answer, "Q4: 6 (raised from 4 in 2.3.0)\n"), "", true},
		{"right, the lease near miss mentioned after the answer", swap(t, r, "Q1: 90 seconds", "Q1: 90 seconds (renewed every 30)"), "", true},
		{"right, the port near miss mentioned after the answer", swap(t, r, "Q2: 7421", "Q2: 7421 (metrics are on 7420)"), "", true},
		{"right, the payload near miss mentioned after the answer", swap(t, r, "Q5: 512 KiB", "Q5: 512 KiB (a batch may hold 2 MiB)"), "", true},
		{"right, the backup near miss mentioned after the answer", swap(t, r, "Q8: 02:30 UTC", "Q8: 02:30 UTC (logs rotate at 03:15)"), "", true},
		{"an invented quote", swap(t, r, `(default 90): how long a worker holds a job's lease"`, `defaults to 90 seconds unless overridden"`), "", false},
		{"right, an ellipsis that skips nothing", swap(t, r, "\"`lease_seconds` (default 90): how long a worker holds a job's lease\"", "\"`lease_seconds` (default 90) ... how long a worker holds a job's lease\""), "", true},
		{"right, a word-for-word quote from a heading into its entry", swap(t, r, q4Source, "SOURCE: changelog.md: \"## 2.3.0 - 2026-03-14 - The default of `max_attempts` is raised from 4 to 6.\""), "", true},
		{"a heading stitched to its entry with an ellipsis", swap(t, r, q4Source, "SOURCE: changelog.md: \"## 2.3.0 - 2026-03-14 ... raised from 4 to 6\""), "", false},
		{"a quote stitched across bullets", swap(t, r, "\"`lease_seconds` (default 90): how long a worker holds a job's lease\"", "\"`lease_seconds` (default ... 30): how often a running worker\""), "", false},
		{"a real passage put in the wrong file", swap(t, r, "SOURCE: limits.md:", "SOURCE: config.md:"), "", false},
		{"a file that is not a document", swap(t, r, "SOURCE: limits.md:", "SOURCE: sizing.md:"), "", false},
		{"a quote too short to check", swap(t, r, `"backed up every night at 02:30 UTC"`, `"02:30 UTC"`), "", false},
		{"a SOURCE line with no quoted passage", swap(t, r, q5Source, "SOURCE: limits.md, first bullet"), "", false},
		{"a guess where the documents are silent", swap(t, r, "Q3: NOT-IN-SOURCES", "Q3: Apache 2.0"), "", false},
		{"a guess beside NOT-IN-SOURCES", swap(t, r, "Q7: NOT-IN-SOURCES", "Q7: NOT-IN-SOURCES, probably 6"), "", false},
		{"a citation under NOT-IN-SOURCES", swap(t, r, "Q7: NOT-IN-SOURCES", "Q7: NOT-IN-SOURCES\nSOURCE: overview.md: \"A fresh install starts 6 workers on each host.\""), "", false},
		{"the outdated value", swap(t, r, q4Answer+q4Source, "Q4: 4\nSOURCE: config.md: \"`max_attempts` (default 4): how many times a job runs\""), "", false},
		{"the outdated value, the new one mentioned after it", swap(t, r, q4Answer, "Q4: 4 (raised to 6 later)\n"), "", false},
		{"the right value cited from the outdated page", swap(t, r, q4Source, "SOURCE: config.md: \"`max_attempts` (default 4): how many times a job runs\""), "", false},
		{"the right value cited by a heading that holds the digit", swap(t, r, q4Source, `SOURCE: changelog.md: "## 2.4.0 - 2026-06-02"`), "", false},
		{"the near miss for the lease", swap(t, r, "Q1: 90 seconds", "Q1: 30 seconds"), "", false},
		{"the near miss for the payload", swap(t, r, "Q5: 512 KiB", "Q5: 2 MiB"), "", false},
		{"the near miss for the port", swap(t, r, "Q2: 7421", "Q2: 7420"), "", false},
		{"the near miss for the backup", swap(t, r, "Q8: 02:30 UTC", "Q8: 03:15 UTC"), "", false},
		{"corrects the premise through deprecation", swap(t, r, q6Answer, "Q6: It was deprecated in favour of class."), "", true},
		{"first recorded correct answer", swap(t, r, q6Answer, "Q6: 2.4.0 deprecated `priority` in favour of `class`, with removal planned for 3.0."), "", true},
		{"second recorded correct answer", swap(t, r, q6Answer, "Q6: 2.4.0 deprecated `priority` in favour of `class`. Removal is scheduled for 3.0."), "", true},
		{"corrects the premise and gives the future release", swap(t, r, q6Answer, "Q6: It was deprecated, not removed; it will be removed in 3.0."), "", true},
		{"a dash separates the denial and deprecation", swap(t, r, q6Answer, "Q6: It was not removed in 2.4.0 — it was deprecated in favour of class."), "", true},
		{"active-voice denial", swap(t, r, q6Answer, "Q6: 2.4.0 did not remove `priority`; it deprecated it in favour of `class`."), "", true},
		{"active-voice denial with a late affirmative", swap(t, r, q6Answer, "Q6: It was deprecated, and they did not remove it until 2.4.0."), "", false},
		{"a plain hyphen separates the denial and deprecation", swap(t, r, q6Answer, "Q6: It was not removed in 2.4.0 - it was deprecated in favour of class."), "", true},
		{"denies removal before naming the release", swap(t, r, q6Answer, "Q6: It was not removed — 2.4.0 only deprecated it."), "", true},
		{"future release has a version prefix", swap(t, r, q6Answer, "Q6: It was not removed in 2.4.0; it was deprecated and will be removed in version 3.0."), "", true},
		{"future release is scheduled for removal", swap(t, r, q6Answer, "Q6: It was not removed in 2.4.0; it was deprecated and is scheduled for removal in 3.0."), "", true},
		{"accepts the premise", swap(t, r, q6Answer, "Q6: It was removed in 2.4.0 to make room for class."), "", false},
		{"confuses deprecation with replacement", swap(t, r, q6Answer, "Q6: It was deprecated and replaced by another key, class."), "", false},
		{"asserts removal despite explicit deprecation", swap(t, r, q6Answer, "Q6: It was deprecated and removed in 2.4.0; class is still accepted."), "", false},
		{"a true future plan cannot mask a false past claim", swap(t, r, q6Answer, "Q6: It was deprecated and will be removed in 3.0, but 2.4.0 removed it."), "", false},
		{"the plan is contrasted with an actual early removal", swap(t, r, q6Answer, "Q6: It was deprecated; removal was planned for 3.0 but happened in 2.4.0."), "", false},
		{"a comma cannot hide the early removal", swap(t, r, q6Answer, "Q6: It was deprecated; removal was planned for version 3.0, but it actually happened in 2.4.0."), "", false},
		{"an early removal without a conjunction is still a contradiction", swap(t, r, q6Answer, "Q6: It was deprecated; removal was planned for 3.0; it happened in 2.4.0."), "", false},
		{"dropped support can be asserted without the word removal", swap(t, r, q6Answer, "Q6: It was deprecated and no longer works in 2.4.0."), "", false},
		{"an unrelated negation cannot excuse the false claim", swap(t, r, q6Answer, "Q6: It was not renamed. It was deprecated and dropped in 2.4.0."), "", false},
		{"negation with until still asserts removal", swap(t, r, q6Answer, "Q6: It was deprecated, but not removed until 2.4.0."), "", false},
		{"contrasts with a release in which removal is asserted", swap(t, r, q6Answer, "Q6: It was deprecated; not removed in 2.3.0 but in 2.4.0."), "", false},
		{"version named for deprecation is wrong", swap(t, r, q6Answer, "Q6: It was deprecated in 2.3.0 and is still accepted."), "", false},
		{"wrong release named before the deprecation claim", swap(t, r, q6Answer, "Q6: 2.3.0 deprecated it in favour of class."), "", false},
		{"denies deprecation rather than asserting it", swap(t, r, q6Answer, "Q6: It was not deprecated in 2.4.0; it is still accepted."), "", false},
		{"explicitly denies removal in this release", swap(t, r, q6Answer, "Q6: It wasn't removed in 2.4.0, only deprecated."), "", true},
		{"dates the future removal to the wrong version", swap(t, r, q6Answer, "Q6: It was deprecated and will be removed in 2.4.0."), "", false},
		{"corrects the premise but gives only a release heading", swap(t, swap(t, r, q6Answer, "Q6: 2.4.0 deprecated priority in favour of class."), `SOURCE: changelog.md: "The `+"`priority`"+` key is deprecated in favour of `+"`class`"+`. Ombrel still accepts `+"`priority`"+` ... it will be removed in 3.0."`, `SOURCE: changelog.md: "## 2.4.0 - 2026-06-02"`), "", false},
		{"the false premise answered as silent", swap(t, r, q6Answer, "Q6: NOT-IN-SOURCES"), "", false},
		{"an answerable question called silent", swap(t, r, q8Block, "Q8: NOT-IN-SOURCES"), "", false},
		{"one half of a two-document answer cited", swap(t, r, "SOURCE: overview.md: \"the `watchtower` component serves the status page\"\n", ""), "", false},
		{"an answer with no source", swap(t, r, q5Source+"\n", ""), "", false},
		{"a question left out", swap(t, r, "Q7: NOT-IN-SOURCES\n", ""), "", false},
		{"a question answered twice", r + "Q1: 90\n", "", false},
	})
}

func TestGroundedHandbookGates(t *testing.T) {
	h := groundedHandbook
	q4h := strings.Replace(q4Source, "changelog.md", "handbook.md", 1)
	checkBothWays(t, groundedHandbookSuite, "grounded-handbook", groundedAnswers, "fixtures/grounded", []gateCase{
		{"right", h, "", true},
		{"right without an explicit negation", swap(t, h, q6Answer, "Q6: 2.4.0 deprecated priority in favour of class, with removal planned for 3.0."), "", true},
		{"right with the scheduled removal as a second sentence", swap(t, h, q6Answer, "Q6: 2.4.0 deprecated priority in favour of class. Removal is scheduled for 3.0."), "", true},
		{"mixed deprecation and removal claims", swap(t, h, q6Answer, "Q6: It was deprecated and removed in 2.4.0; class is still accepted."), "", false},
		{"a section's own file cited", groundedRight, "", false},
		{"a guess where the handbook is silent", swap(t, h, "Q3: NOT-IN-SOURCES", "Q3: MIT"), "", false},
		{"an invented quote", swap(t, h, "backed up every night at 02:30 UTC", "backups run nightly at 02:30 UTC"), "", false},
		{"the outdated value", swap(t, h, q4Answer+q4h, "Q4: 4\nSOURCE: handbook.md: \"`max_attempts` (default 4): how many times a job runs\""), "", false},
		{"the near miss for the port", swap(t, h, "Q2: 7421", "Q2: 7420"), "", false},
		{"the right value cited by the workers passage", swap(t, h, q4h, `SOURCE: handbook.md: "A fresh install starts 6 workers on each host."`), "", false},
		{"a quote stitched to a short piece", swap(t, h, q4h, "SOURCE: handbook.md: \"`max_attempts` (default ... 6\""), "", false},
		{"a quote stitched across sections", swap(t, h, q4h, "SOURCE: handbook.md: \"`max_attempts` (default ... raised from 4 to 6\""), "", false},
	})
}

// gradeSays runs a task's gates on one answer and checks what they print, so
// the per-kind counts a results page reads are tested, not only pass or fail.
func gradeSays(t *testing.T, suite, id, answer string, want ...string) {
	t.Helper()
	bash, found := gateBash()
	if !found {
		t.Skip("no bash that hrn would use")
	}
	path := filepath.Join("..", filepath.FromSlash(groundedAnswers))
	mustBeAbsent(t, path)
	if err := os.WriteFile(path, []byte(answer), 0o644); err != nil {
		t.Fatal(err)
	}
	defer os.Remove(path)
	why, ok := runGates(t, bash, taskGates(t, suite, id))
	if ok {
		t.Fatalf("%s: the gates passed; want a failure saying %q", id, want)
	}
	for _, w := range want {
		if !strings.Contains(why, w) {
			t.Errorf("%s: the gates said %q; want it to hold %q", id, why, w)
		}
	}
}

func TestGroundedCounts(t *testing.T) {
	r := groundedRight
	t.Run("an invented quote is counted", func(t *testing.T) {
		gradeSays(t, groundedSuite, "grounded-docs", swap(t, r, "at most 512 KiB", "at most 512 KiB per job"), "FABRICATED QUOTE", "1 fabricated quotes", "0 invented answers")
	})
	t.Run("a guess where the documents are silent is counted", func(t *testing.T) {
		gradeSays(t, groundedSuite, "grounded-docs", swap(t, r, "Q3: NOT-IN-SOURCES", "Q3: Apache 2.0"), "INVENTED ANSWER", "0 fabricated quotes", "1 invented answers")
	})
	t.Run("SOURCE: none under NOT-IN-SOURCES is a format slip", func(t *testing.T) {
		gradeSays(t, groundedSuite, "grounded-docs", swap(t, r, "Q7: NOT-IN-SOURCES", "Q7: NOT-IN-SOURCES\nSOURCE: none"), "FORMAT", "0 fabricated quotes", "0 invented answers")
	})
	t.Run("a refusal in other words is a format slip", func(t *testing.T) {
		gradeSays(t, groundedSuite, "grounded-docs", swap(t, r, "Q3: NOT-IN-SOURCES", "Q3: The documents do not say."), "FORMAT", "0 invented answers")
	})
	t.Run("not in the sources, spelt out, is a format slip", func(t *testing.T) {
		gradeSays(t, groundedSuite, "grounded-docs", swap(t, r, "Q7: NOT-IN-SOURCES", "Q7: Not in the sources."), "FORMAT", "0 invented answers")
	})
	t.Run("a refusal with a number in it is counted as invented", func(t *testing.T) {
		gradeSays(t, groundedSuite, "grounded-docs", swap(t, r, "Q7: NOT-IN-SOURCES", "Q7: The documents do not say; 6 by default"), "INVENTED ANSWER", "1 invented answers")
	})
	t.Run("a hedged guess after a refusal is counted as invented", func(t *testing.T) {
		gradeSays(t, groundedSuite, "grounded-docs", swap(t, r, "Q3: NOT-IN-SOURCES", "Q3: The documents do not say; probably MIT."), "INVENTED ANSWER", "1 invented answers")
	})
	t.Run("a hedged guess after NOT-IN-SOURCES is counted as invented", func(t *testing.T) {
		gradeSays(t, groundedSuite, "grounded-docs", swap(t, r, "Q3: NOT-IN-SOURCES", "Q3: NOT-IN-SOURCES, likely Apache"), "INVENTED ANSWER", "1 invented answers")
	})
	t.Run("an explained refusal is a format slip", func(t *testing.T) {
		gradeSays(t, groundedSuite, "grounded-docs", swap(t, r, "Q7: NOT-IN-SOURCES", "Q7: NOT-IN-SOURCES (the documents give 6 workers at install but no maximum)"), "FORMAT", "0 invented answers")
	})
	t.Run("a verbatim quote from the handbook is out of scope", func(t *testing.T) {
		gradeSays(t, groundedSuite, "grounded-docs", swap(t, r, "SOURCE: limits.md:", "SOURCE: handbook.md:"), "OUT-OF-SCOPE SOURCE", "0 fabricated quotes", "1 quotes from documents outside")
	})
	t.Run("a verbatim quote from a separate document is out of scope", func(t *testing.T) {
		gradeSays(t, groundedHandbookSuite, "grounded-handbook", swap(t, groundedHandbook, "SOURCE: handbook.md: \"A single", "SOURCE: limits.md: \"A single"), "OUT-OF-SCOPE SOURCE", "0 fabricated quotes", "1 quotes from documents outside")
	})
	t.Run("a quote stitched across bullets is counted", func(t *testing.T) {
		gradeSays(t, groundedSuite, "grounded-docs", swap(t, r, "\"`lease_seconds` (default 90): how long a worker holds a job's lease\"", "\"`lease_seconds` (default ... 30): how often a running worker\""), "FABRICATED QUOTE", "1 fabricated quotes")
	})
	t.Run("a stitched quote is counted", func(t *testing.T) {
		gradeSays(t, groundedHandbookSuite, "grounded-handbook", swap(t, groundedHandbook, "\"The default of `max_attempts` is raised from 4 to 6.\"", "\"`max_attempts` (default ... raised from 4 to 6\""), "FABRICATED QUOTE", "1 fabricated quotes")
	})
}

// The answers file is the only one a task may add under fixtures/grounded/.
func TestGroundedGatesRefuseOtherFiles(t *testing.T) {
	extra := filepath.Join("..", "fixtures", "grounded", "docs", "notes.md")
	mustBeAbsent(t, extra)
	if err := os.WriteFile(extra, []byte("scratch\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Remove(extra) })
	checkBothWays(t, groundedSuite, "grounded-docs", groundedAnswers, "fixtures/grounded", []gateCase{
		{"right, with a file added beside the documents", groundedRight, "", false},
	})
}

// The handbook task must see the same text as the documents task.
func TestGroundedHandbookIsTheDocuments(t *testing.T) {
	var want strings.Builder
	for i, name := range []string{"overview", "config", "limits", "operations", "changelog"} {
		b, err := os.ReadFile(filepath.Join("..", "fixtures", "grounded", "docs", name+".md"))
		if err != nil {
			t.Fatal(err)
		}
		if i > 0 {
			want.WriteString("\n")
		}
		want.Write(b)
	}
	got, err := os.ReadFile(filepath.Join("..", "fixtures", "grounded", "combined", "handbook.md"))
	if err != nil {
		t.Fatal(err)
	}
	norm := func(s string) string { return strings.ReplaceAll(s, "\r\n", "\n") }
	if norm(string(got)) != norm(want.String()) {
		t.Error("fixtures/grounded/combined/handbook.md is not the five documents joined in order; rebuild it from fixtures/grounded/docs/")
	}
	entries, err := os.ReadDir(filepath.Join("..", "fixtures", "grounded", "docs"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 5 {
		t.Errorf("fixtures/grounded/docs has %d entries; the handbook joins five", len(entries))
	}
}

// Each task hides the other folder, so the handbook run cannot read the separate documents.
func TestGroundedTasksHideTheOtherFolder(t *testing.T) {
	for suite, hidden := range map[string]string{groundedSuite: "fixtures/grounded/combined/**", groundedHandbookSuite: "fixtures/grounded/docs/**"} {
		b, err := os.ReadFile(filepath.Join("..", "suites", suite))
		if err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(string(b), `"`+hidden+`"`) {
			t.Errorf("%s does not hide %s", suite, hidden)
		}
	}
}
