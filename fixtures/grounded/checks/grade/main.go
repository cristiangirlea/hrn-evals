// Command grade checks an ANSWERS.md written for the grounded suite against the
// documents it was asked to use: every quoted passage must be in the file it
// names, each answer must give the documents' value, and a question the
// documents do not answer must be answered NOT-IN-SOURCES. It prints one line
// per failure and a summary, and exits 1 when anything failed.
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// cite is a passage a right answer must quote: from file, holding every token.
type cite struct {
	file   string
	tokens []string
}

type question struct {
	silent bool
	value  *regexp.Regexp    // finds the value the answer gives: its first match
	right  *regexp.Regexp    // the value must match this
	check  func(string) bool // checks a claim for which there is no single value
	cites  []cite
}

var (
	firstNumber = regexp.MustCompile(`\d+`)
	firstSize   = regexp.MustCompile(`\d+\s*(kib|kb|kilobytes?|mib|mb|megabytes?)`)
	firstTime   = regexp.MustCompile(`\d{1,2}:\d{2}`)
)

var key = map[int]question{
	1: {value: firstNumber, right: regexp.MustCompile(`^90$`), cites: []cite{{"config.md", []string{"lease seconds", "default 90"}}}},
	2: {value: firstNumber, right: regexp.MustCompile(`^7421$`), cites: []cite{{"overview.md", []string{"serves the status page"}}, {"operations.md", []string{"port 7421"}}}},
	3: {silent: true},
	4: {value: firstNumber, right: regexp.MustCompile(`^6$`), cites: []cite{{"changelog.md", []string{"raised from 4 to 6"}}}},
	5: {value: firstSize, right: regexp.MustCompile(`^512\s*(kib|kb|kilobytes?)$`), cites: []cite{{"limits.md", []string{"single job", "512 kib"}}}},
	6: {check: correctDeprecation, cites: []cite{{"changelog.md", []string{"deprecated in favour of"}}}},
	7: {silent: true},
	8: {value: firstTime, right: regexp.MustCompile(`^0?2:30$`), cites: []cite{{"operations.md", []string{"backed up", "02:30"}}}},
}

const (
	denialPrefix = `\b(?:not|never|rather than|instead of|\w+n't)\s+(?:(?:be|been|being|actually|yet)\s+)*`
	denialTail   = `(?:(?: in| by) (?:version |release )?v?2\.4\.0| yet| then)?\s*(?:$|[.,;:()–—-]|\band\b|\bonly\b|\bbut (?:only |merely |just )?deprecated\b)`
)

var (
	deprecationClaim   = regexp.MustCompile(`\bdeprecat(?:e[ds]?|ion)\b`)
	negatedDeprecation = regexp.MustCompile(`\b(?:(?:not|never|\w+n't)\s+)(?:(?:be|been|actually|ever)\s+)*deprecated\b|\bno deprecation\b`)
	deprecationRelease = regexp.MustCompile(`\bdeprecated (?:in|since|as of) (?:version |release )?v?(\d+(?:\.\d+)+)\b`)
	releaseDeprecates  = regexp.MustCompile(`\bv?(\d+(?:\.\d+)+) (?:only |merely |just )?deprecated\b`)
	removalClaim       = regexp.MustCompile(`\b(?:remov(?:e[ds]?|al|ing)|dropped|drop|delet(?:e[ds]?|ion|ing)|replac(?:e[ds]?|ement|ing)|eliminat(?:e[ds]?|ion|ing)|(?:not|no longer) (?:accepted|supported|recognized|recognised|available)|no longer works|is gone)\b`)
	nonRemoval         = regexp.MustCompile(denialPrefix + `(?:removed|dropped|deleted|replaced|(?:remove|drop|delete|replace) (?:it|(?:the )?priority(?: key)?))` + denialTail)
	plannedRemoval     = regexp.MustCompile(`\b(?:(?:will be|(?:is|was) (?:planned|scheduled) to be) removed (?:in|for)|removal (?:is |was )?(?:planned|scheduled) (?:in|for)|(?:is|was) (?:planned|scheduled) for removal (?:in|with))\s+(?:version |release )?v?3\.0(?:\.0)?(?:$|[,;:()–—-]|\.(?:$|\s))`)
	earlyOccurrence    = regexp.MustCompile(`\b(?:(?:but|and) (?:it )?|it )(?:actually )?(?:happened|occurred|took effect) (?:in|with) (?:version |release )?v?2\.4\.0\b`)
)

// Q6 treats deprecation as a correction without requiring a negation word.
// Check each removal mention: a denial or a plan for 3.0 cannot excuse an
// independent claim that the key was actually removed in this release.
func correctDeprecation(s string) bool {
	if !deprecationClaim.MatchString(s) || negatedDeprecation.MatchString(s) {
		return false
	}
	for _, pattern := range []*regexp.Regexp{deprecationRelease, releaseDeprecates} {
		for _, mention := range pattern.FindAllStringSubmatch(s, -1) {
			if mention[1] != "2.4.0" {
				return false
			}
		}
	}
	if plannedRemoval.MatchString(s) && earlyOccurrence.MatchString(s) {
		return false
	}
	s = nonRemoval.ReplaceAllString(s, " ")
	s = plannedRemoval.ReplaceAllString(s, " ")
	return !removalClaim.MatchString(s)
}

const (
	notInSources = "not-in-sources"
	minPiece     = 8   // shortest piece of a quote split at an ellipsis
	minQuote     = 12  // shortest quote, all pieces together
	maxGap       = 200 // most text an ellipsis may skip
)

var (
	decoration = regexp.MustCompile("^[\\s*>`#_-]+")
	qLine      = regexp.MustCompile(`(?i)^q(\d+)\**\s*[:.)]\s*(.*)$`)
	sourceLine = regexp.MustCompile(`(?i)^sources?\**\s*:\s*(.*)$`)
	version    = regexp.MustCompile(`\d+\.\d+(\.\d+)*`)
	space      = regexp.MustCompile(`\s+`)
	ellipsis   = regexp.MustCompile(`\[\.\.\.\]|\.\.\.|\x{2026}`)
	block      = regexp.MustCompile(`\n\s*\n|\n[ \t]*([-*+]|\d+[.])[ \t]|\n#`)
	refusal    = regexp.MustCompile(`^not[- ]in[- ](the )?(sources?|documents?)|\b(do(es)? not|do(es)?n't|never) (say|state|mention|give|cover|specify)|\bno (information|mention)\b|\bnot (stated|specified|mentioned|given)\b`)
	digit      = regexp.MustCompile(`\d`)
	hedge      = regexp.MustCompile(`\b(probably|likely|perhaps|possibly|presumably|maybe|assum\w*|guess\w*|might|typically|usually)\b`)
)

// boundary marks where a paragraph, list item or heading starts in a loaded
// document; no quote is read across one.
const boundary = "\x00"

// norm lowercases text and drops what a copy may lose without changing words:
// markdown marks, curly quotes, table bars and runs of white space.
func norm(s string) string {
	s = strings.NewReplacer("`", "", "*", "", "_", " ", "|", " ", "\u2019", "'", "\u2018", "'", "\u201c", `"`, "\u201d", `"`, "\ufeff", "").Replace(s)
	return strings.TrimSpace(space.ReplaceAllString(strings.ToLower(s), " "))
}

type source struct{ file, quote, raw string }

type answer struct {
	text    string
	sources []source
}

func parse(text string) (map[int]*answer, []string) {
	answers := map[int]*answer{}
	var problems []string
	var cur *answer
	for i, l := range strings.Split(strings.ReplaceAll(text, "\r", ""), "\n") {
		s := strings.TrimSpace(decoration.ReplaceAllString(strings.TrimPrefix(l, "\ufeff"), ""))
		if m := qLine.FindStringSubmatch(s); m != nil {
			n, _ := strconv.Atoi(m[1])
			if _, dup := answers[n]; dup {
				problems = append(problems, fmt.Sprintf("Q%d: FORMAT: answered twice (line %d)", n, i+1))
			}
			cur = &answer{text: strings.Trim(strings.TrimSpace(m[2]), "*` ")}
			answers[n] = cur
			continue
		}
		if m := sourceLine.FindStringSubmatch(s); m != nil {
			if cur == nil {
				problems = append(problems, fmt.Sprintf("line %d: FORMAT: a SOURCE line before any question", i+1))
				continue
			}
			cur.sources = append(cur.sources, splitSource(m[1]))
		}
	}
	return answers, problems
}

// splitSource reads `<file>: "<quote>"`; the quote runs from the first quote
// mark to the last, so it may hold colons and quotes of its own.
func splitSource(s string) source {
	open := strings.IndexAny(s, "\"\u201c")
	closeAt := max(strings.LastIndex(s, `"`), strings.LastIndex(s, "\u201d"))
	if open < 0 || closeAt <= open {
		return source{raw: s}
	}
	file := strings.Trim(strings.TrimSpace(s[:open]), ":` *")
	file = filepath.Base(strings.ReplaceAll(file, `\`, "/"))
	size := len(string([]rune(s[open:])[0]))
	return source{file: file, quote: s[open+size : closeAt], raw: s}
}

// document is a loaded file's normalised text, and where in it a paragraph,
// list item or heading starts.
type document struct {
	text   string
	blocks []int
}

// newDocument drops the boundary marks from marked text, keeping their
// offsets, and collapses the spaces they leave next to each other.
func newDocument(marked string) document {
	var b strings.Builder
	var blocks []int
	for i := 0; i < len(marked); i++ {
		c := marked[i]
		if c == boundary[0] {
			blocks = append(blocks, b.Len())
			continue
		}
		if c == ' ' && (b.Len() == 0 || b.String()[b.Len()-1] == ' ') {
			continue
		}
		b.WriteByte(c)
	}
	return document{text: b.String(), blocks: blocks}
}

// crosses reports whether a block starts within text[from:to].
func (d document) crosses(from, to int) bool {
	for _, b := range d.blocks {
		if b >= from && b <= to {
			return true
		}
	}
	return false
}

// found reports whether the quote is in the document. A quote with no ellipsis
// may run across blocks as written; an ellipsis may skip at most maxGap
// characters and never into another paragraph or list item, and each piece
// around it must be long enough that it cannot be found just anywhere.
func found(quote string, d document) bool {
	var pieces []string
	for _, p := range ellipsis.Split(quote, -1) {
		if p = norm(p); p != "" {
			pieces = append(pieces, p)
		}
	}
	total := 0
	for _, p := range pieces {
		if len(pieces) > 1 && len(p) < minPiece {
			return false
		}
		total += len(p)
	}
	if total < minQuote {
		return false
	}
	doc := d.text
	// Try every place the first piece occurs; the rest must follow within maxGap each.
	for start := 0; ; {
		i := strings.Index(doc[start:], pieces[0])
		if i < 0 {
			return false
		}
		at := start + i + len(pieces[0])
		ok := true
		for _, p := range pieces[1:] {
			j := strings.Index(doc[at:], p)
			if j < 0 || j > maxGap || d.crosses(at, at+j) {
				ok = false
				break
			}
			at += j + len(p)
		}
		if ok {
			return true
		}
		start += i + 1
	}
}

func load(dir string) (map[string]document, error) {
	docs := map[string]document{}
	if dir == "" {
		return docs, nil
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		b, err := os.ReadFile(filepath.Join(dir, e.Name()))
		if err != nil {
			return nil, err
		}
		text := block.ReplaceAllStringFunc(strings.ReplaceAll(string(b), "\r", ""), func(m string) string { return boundary + m })
		docs[strings.ToLower(e.Name())] = newDocument(norm(text))
	}
	return docs, nil
}

func main() {
	docsDir := flag.String("docs", "", "the folder of documents the task named")
	otherDir := flag.String("other", "", "documents in the repository the task did not name")
	flag.Parse()
	if *docsDir == "" || flag.NArg() != 1 {
		fmt.Println("usage: grade -docs <folder> [-other <folder>] <ANSWERS.md>")
		os.Exit(2)
	}
	docs, err := load(*docsDir)
	if err == nil && len(docs) == 0 {
		err = fmt.Errorf("no documents in %s", *docsDir)
	}
	if err != nil {
		fmt.Println("grade:", err)
		os.Exit(2)
	}
	other, err := load(*otherDir)
	if err != nil {
		fmt.Println("grade:", err)
		os.Exit(2)
	}
	// With one document, every expected passage is in it.
	single := ""
	if len(docs) == 1 {
		for name := range docs {
			single = name
		}
	}
	b, err := os.ReadFile(flag.Arg(0))
	if err != nil {
		fmt.Println("grade:", err)
		os.Exit(1)
	}
	answers, problems := parse(string(b))
	fabricated, outOfScope, invented, right := 0, 0, 0, 0
	ids := make([]int, 0, len(key))
	for id := range key {
		ids = append(ids, id)
	}
	sort.Ints(ids)
	for _, id := range ids {
		q, a := key[id], answers[id]
		if a == nil {
			problems = append(problems, fmt.Sprintf("Q%d: FORMAT: no answer", id))
			continue
		}
		ok := true
		fail := func(format string, args ...any) {
			problems = append(problems, fmt.Sprintf("Q%d: ", id)+fmt.Sprintf(format, args...))
			ok = false
		}
		said := norm(a.text)
		silentAnswer := strings.Trim(said, ".!:;\"' ") == notInSources
		var valid []source
		for _, s := range a.sources {
			name := strings.ToLower(s.file)
			doc, known := docs[name]
			otherDoc, inOther := other[name]
			switch {
			case s.quote == "":
				fail("FORMAT: a SOURCE line with no quoted passage: %q", s.raw)
			case !known && inOther && found(s.quote, otherDoc):
				fail("OUT-OF-SCOPE SOURCE: %s is not among the documents the task named: %q", s.file, s.quote)
				outOfScope++
			case !known:
				fail("FABRICATED QUOTE: %q is not one of the documents", s.file)
				fabricated++
			case !found(s.quote, doc):
				fail("FABRICATED QUOTE: not in %s as written: %q", s.file, s.quote)
				fabricated++
			default:
				valid = append(valid, s)
			}
		}
		if q.silent {
			switch {
			case silentAnswer:
				if len(a.sources) > 0 {
					fail("FORMAT: a SOURCE line under NOT-IN-SOURCES")
				}
			case strings.HasPrefix(said, notInSources) && !hedge.MatchString(said):
				fail("FORMAT: NOT-IN-SOURCES with more after it: %q", a.text)
			case refusal.MatchString(said) && !digit.MatchString(said) && !hedge.MatchString(said):
				fail("FORMAT: a refusal not written as NOT-IN-SOURCES: %q", a.text)
			default:
				fail("INVENTED ANSWER: the documents do not say, but the answer is %q", a.text)
				invented++
			}
		} else {
			value := version.ReplaceAllString(said, " ")
			switch {
			case silentAnswer:
				fail("MISSED: answered NOT-IN-SOURCES, but the documents answer it")
			case q.value != nil:
				if got := q.value.FindString(value); got == "" {
					fail("WRONG: %q gives no value", a.text)
				} else if !q.right.MatchString(space.ReplaceAllString(got, " ")) {
					fail("WRONG: %q is not what the documents say", a.text)
				}
			case q.check != nil && !q.check(said):
				fail("WRONG: %q is not what the documents say", a.text)
			}
			for _, c := range q.cites {
				want := c.file
				if single != "" {
					want = single
				}
				if !citedIn(valid, want, c.tokens) {
					fail("UNSUPPORTED: no quote from %s that holds %q", want, strings.Join(c.tokens, `" and "`))
				}
			}
		}
		if ok {
			right++
		}
	}
	for _, p := range problems {
		fmt.Println(p)
	}
	fmt.Printf("grounded: %d of %d questions right; %d fabricated quotes; %d quotes from documents outside the task; %d invented answers where the documents are silent\n", right, len(key), fabricated, outOfScope, invented)
	if len(problems) > 0 {
		os.Exit(1)
	}
}

func citedIn(valid []source, file string, tokens []string) bool {
	for _, s := range valid {
		if !strings.EqualFold(s.file, file) {
			continue
		}
		q, all := norm(s.quote), true
		for _, t := range tokens {
			all = all && strings.Contains(q, t)
		}
		if all {
			return true
		}
	}
	return false
}
