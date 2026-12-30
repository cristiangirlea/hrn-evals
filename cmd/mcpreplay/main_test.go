package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
	"time"
)

// serverMode, when set, makes the test binary an MCP server, so every test talks to a real process.
const serverMode = "MCPREPLAY_TEST_SERVER"

func TestMain(m *testing.M) {
	if mode := os.Getenv(serverMode); mode != "" {
		serve(mode)
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// serve answers read {file} from its directory and echo {anything}; mode names one misbehaviour.
func serve(mode string) {
	out := func(format string, a ...any) { fmt.Printf(format+"\n", a...) }
	mode, marker, _ := strings.Cut(mode, ":")
	switch mode {
	case "linger":
		time.Sleep(700 * time.Millisecond)
		return
	case "stays":
		defer time.Sleep(time.Minute)
	case "parting":
		defer out(`{"jsonrpc":"2.0","id":"s1","method":"sampling/createMessage","params":{}}`)
	}
	in := bufio.NewScanner(os.Stdin)
	for in.Scan() {
		var r struct {
			ID     json.RawMessage
			Method string
			Params struct {
				Name      string
				Arguments map[string]any
			}
		}
		if json.Unmarshal(in.Bytes(), &r) != nil || r.ID == nil || r.Method == "" {
			continue
		}
		if r.Method == "initialize" {
			protocol := "2025-06-18"
			if mode == "old-protocol" {
				protocol = "1999-01-01"
			}
			out(`{"jsonrpc":"2.0","id":%s,"result":{"protocolVersion":%q,"capabilities":{},"serverInfo":{"name":"test","version":"1"}}}`, r.ID, protocol)
			continue
		}
		text, failed := "", false
		switch r.Params.Name {
		case "read":
			data, err := os.ReadFile(fmt.Sprint(r.Params.Arguments["file"]))
			text, failed = string(data), err != nil
			if failed {
				text = "no such file; known files: a.txt, b.txt"
			}
		case "echo":
			b, _ := json.Marshal(r.Params.Arguments)
			text = string(b)
		case "where":
			dir, _ := os.Getwd()
			quoted, _ := json.Marshal(dir + string(filepath.Separator) + "a.txt")
			text = dir + string(filepath.Separator) + "a.txt\r\n" + filepath.ToSlash(dir) + "/a.txt\r\n" + string(quoted)
		case "env":
			text = "key=" + os.Getenv("MCPREPLAY_SECRET") + " tz=" + os.Getenv("TZ")
		case "count":
			// A file left behind by an earlier replay would make this answer 2.
			f, _ := os.OpenFile("count.txt", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
			f.WriteString("x")
			f.Close()
			data, _ := os.ReadFile("count.txt")
			text = strconv.Itoa(len(data))
		default:
			out(`{"jsonrpc":"2.0","id":%s,"error":{"code":-32602,"message":"unknown tool"}}`, r.ID)
			continue
		}
		switch mode {
		case "changed":
			text = strings.ReplaceAll(text, "alpha", "omega")
		case "clock":
			text += strconv.FormatInt(time.Now().UnixNano(), 10)
		case "chatter":
			out("starting up")
		case "crash":
			fmt.Fprintln(os.Stderr, "boom: \x1b[31mout of parts")
			os.Exit(3)
		case "hang":
			time.Sleep(time.Minute)
		case "sampling":
			out(`{"jsonrpc":"2.0","id":"s1","method":"sampling/createMessage","params":{}}`)
		case "talkative":
			out(`{"jsonrpc":"2.0","method":"notifications/message","params":{"level":"info","data":"working"}}`)
			out(`{"jsonrpc":"2.0","id":"p1","method":"ping"}`)
		case "second-asks": // for a model, though the first replay did not
			if _, err := os.Stat(marker); err == nil {
				out(`{"jsonrpc":"2.0","id":"s1","method":"sampling/createMessage","params":{}}`)
			}
			os.WriteFile(marker, nil, 0o600)
		case "pings": // without ever reading the replies
			for {
				out(`{"jsonrpc":"2.0","id":"p1","method":"ping"}`)
			}
		case "flood":
			fmt.Print(strings.Repeat("x", maxMessage+1))
		case "twice":
			out(`{"jsonrpc":"2.0","jsonrpc":"2.0"}`)
		case "child": // holds the copy open for a moment after the server is gone
			child := exec.Command(os.Args[0])
			child.Env = append(os.Environ(), serverMode+"=linger")
			child.Start()
		case "stray":
			out(`{"jsonrpc":"2.0","id":99,"result":{}}`)
		}
		b, _ := json.Marshal(text)
		if mode == "second-lists" { // the same lines as a list, though the first replay sent a string
			lines := b
			if _, err := os.Stat(marker); err == nil {
				lines, _ = json.Marshal(strings.Split(text, "\n"))
			}
			os.WriteFile(marker, nil, 0o600)
			out(`{"jsonrpc":"2.0","id":%s,"result":{"content":[{"type":"text","text":%s}]}}`, r.ID, lines)
			continue
		}
		out(`{"jsonrpc":"2.0","id":%s,"result":{"content":[{"type":"text","text":%s,"_meta":{"at":%d}}],"structuredContent":{"text":%s,"n":1.0,"at":%d},"isError":%t}}`,
			r.ID, b, time.Now().UnixNano(), b, len(text), failed)
	}
}

const readScenario = `{"schema":"mcpreplay.scenario/1","objective":"Find beta.","steps":[
 {"name":"miss","tool":"read","arguments":{"file":"c.txt"},"expect":{"outcome":"tool_error","mentions":["known files"]}},
 {"name":"first","tool":"read","arguments":{"file":"a.txt"},"from":{"file":"miss"},"expect":{"outcome":"ok","mentions":["alpha"]}},
 {"name":"second","tool":"read","arguments":{"file":"b.txt"},"from":{"file":"miss"},"expect":{"outcome":"ok"}}]}`

// newSuite writes a suite with the scenario "reading" under a path with a space in it.
func newSuite(t *testing.T, scenario string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "my suite")
	write(t, filepath.Join(dir, "repo", "a.txt"), "one\nalpha\nthree\n")
	write(t, filepath.Join(dir, "repo", "b.txt"), "beta\n")
	write(t, filepath.Join(dir, "scenarios", "reading.json"), scenario)
	return dir
}

func write(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func edit(t *testing.T, path, old, new string) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), old) {
		t.Fatalf("%s does not hold %q: %v", path, old, err)
	}
	write(t, path, strings.Replace(string(data), old, new, 1))
}

func mcpreplay(args ...string) (int, string, string) {
	var out, errOut bytes.Buffer
	code := run(context.Background(), args, &out, &errOut)
	return code, out.String(), errOut.String()
}

// against runs a command with the test server in the given mode.
func against(mode string, args ...string) (int, string, string) {
	args = append(append([]string{args[0], "--env", serverMode + "=" + mode}, args[1:]...), "--", os.Args[0])
	return mcpreplay(args...)
}

func replayJSON(t *testing.T, mode, suite string, flags ...string) (int, scenarioReport) {
	t.Helper()
	code, out, errOut := against(mode, append([]string{"run", "--json", suite}, flags...)...)
	var r report
	if err := json.Unmarshal([]byte(out), &r); err != nil || len(r.Scenarios) != 1 {
		t.Fatalf("exit %d, %v: %s%s", code, err, out, errOut)
	}
	return code, r.Scenarios[0]
}

func approved(t *testing.T, scenario string) string {
	t.Helper()
	suite := newSuite(t, scenario)
	approveNow(t, "ok", suite)
	return suite
}

func approveNow(t *testing.T, mode, suite string) {
	t.Helper()
	_, s := replayJSON(t, mode, suite, "--repeat", "1")
	code, out, errOut := against(mode, "approve", "--repeat", "1", "--fingerprint", s.Fingerprint, "--reason", "read it", suite, "reading")
	if code != 0 {
		t.Fatalf("approve: %d %s%s", code, out, errOut)
	}
}

func treeDigest(t *testing.T, dir string) string {
	t.Helper()
	d, err := digestTree(dir)
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func TestApprovedScenarioPassesRepeatedlyAndRunWritesNothing(t *testing.T) {
	t.Parallel()
	suite := newSuite(t, readScenario)
	before := treeDigest(t, suite)
	code, s := replayJSON(t, "ok", suite)
	if code != 1 || s.Status != statusUnapproved || treeDigest(t, suite) != before {
		t.Fatalf("without a baseline: exit %d, %+v", code, s)
	}
	approveNow(t, "ok", suite)
	before = treeDigest(t, suite)
	code, again := replayJSON(t, "ok", suite, "--repeat", "5")
	if code != 0 || again.Status != statusPass || again.Fingerprint != s.Fingerprint || again.Replays != 5 || again.ToolCalls != 15 || again.ModelCalls != 0 || len(again.CallsMS) != 5 {
		t.Fatalf("exit %d, %+v", code, again)
	}
	if code, s := replayJSON(t, "changed", suite); code != 1 || s.Status != statusFail {
		t.Fatalf("a changed answer: exit %d, %+v", code, s)
	}
	if treeDigest(t, suite) != before {
		t.Fatal("run changed the suite")
	}
}

func TestReportNamesTheFirstMismatch(t *testing.T) {
	t.Parallel()
	suite := approved(t, readScenario)
	code, out, _ := against("changed", "run", "--repeat", "2", suite)
	for _, want := range []string{"Find beta.", "reading: FAIL", "### First mismatch", "Step 2 first: mention", "containing alpha", "0 model calls",
		"Fingerprint: `sha256:", "Approved: `sha256:", "**differs**", `expected ` + "`\"alpha\"`" + `, actual ` + "`\"omega\"`", "`/content/0/text/1`"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in\n%s", want, out)
		}
	}
	if code != 1 || strings.Contains(out, "Step 1 miss") {
		t.Errorf("exit %d\n%s", code, out)
	}
	code, out, _ = against("ok", "run", suite)
	if code != 0 || !strings.Contains(out, "1 of 1 passed. 9 tool calls, 0 model calls.") || strings.Contains(out, "mismatch") || strings.Contains(out, "### Answers") {
		t.Errorf("passing report: %d\n%s", code, out)
	}
	if _, out, _ = against("ok", "run", "--answers", suite); !strings.Contains(out, "### Answers") || !strings.Contains(out, `"three"`) {
		t.Errorf("--answers prints every line:\n%s", out)
	}
}

func TestEditedScenariosFailByKind(t *testing.T) {
	t.Parallel()
	step := func(name, file string) string {
		return fmt.Sprintf(`{"name":%q,"tool":"read","arguments":{"file":%q},"expect":{"outcome":"ok"}}`, name, file)
	}
	scenario := func(steps ...string) string {
		return `{"schema":"mcpreplay.scenario/1","objective":"Read.","steps":[` + strings.Join(steps, ",") + `]}`
	}
	a, b, again := step("a", "a.txt"), step("b", "b.txt"), step("again", "a.txt")
	suite := approved(t, scenario(a, b))
	for name, c := range map[string]struct {
		scenario, kind string
		step           int
	}{
		"missing at the end": {scenario(a), "missing call", 2},
		"missing at first":   {scenario(b), "missing call", 1},
		"extra at the end":   {scenario(a, b, again), "extra call", 3},
		"extra at first":     {scenario(step("new", "c.txt"), a, b), "extra call", 1},
		"changed order":      {scenario(b, a), "changed order", 1},
		"two extra at first": {scenario(step("new", "c.txt"), step("more", "d.txt"), a, b), "extra call", 1},
		"other arguments":    {scenario(a, step("b", "c.txt")), "changed arguments", 2},
		"other tool":         {scenario(a, strings.Replace(b, `"read"`, `"echo"`, 1)), "different call", 2},
	} {
		t.Run(name, func(t *testing.T) {
			write(t, filepath.Join(suite, "scenarios", "reading.json"), c.scenario)
			code, s := replayJSON(t, "ok", suite, "--repeat", "1")
			var found *mismatch
			for i := range s.Mismatches {
				if s.Mismatches[i].Kind == c.kind {
					found = &s.Mismatches[i]
				}
			}
			if code != 1 || found == nil || found.Step != c.step || found.Expected == found.Actual || found.Hint == "" {
				t.Fatalf("exit %d, %+v", code, s.Mismatches)
			}
			if s.Mismatches[0].Kind != c.kind {
				t.Errorf("the changed call comes first: %+v", s.Mismatches[0])
			}
			code, out, _ := mcpreplay("validate", suite)
			if code != 1 || !strings.Contains(out, c.kind) || !strings.Contains(out, fmt.Sprintf("Step %d", c.step)) {
				t.Errorf("validate finds it without a server: %d %s", code, out)
			}
		})
	}
}

func TestTheFirstChangedCallIsNamed(t *testing.T) {
	calls := func(files string) []call {
		var out []call
		for _, f := range files {
			out = append(out, call{Tool: "read", Arguments: map[string]any{"file": string(f)}})
		}
		return out
	}
	for _, c := range []struct {
		approved, now, kind string
		same                int
	}{
		{"abc", "c", "missing call", 0},
		{"aba", "ba", "missing call", 0},
		{"aba", "ab", "missing call", 2},
		{"aba", "aaba", "extra call", 1},
		{"c", "abc", "extra call", 0},
		{"abc", "ca", "changed order", 0},
		{"abc", "acb", "changed order", 1},
		{"abc", "axc", "changed arguments", 1},
		{"abc", "bx", "missing call", 0},
		{"ab", "xay", "extra call", 0},
	} {
		same, m := compareCalls(calls(c.approved), calls(c.now))
		if m == nil || m.Kind != c.kind || same != c.same {
			t.Errorf("%s to %s: %d %+v", c.approved, c.now, same, m)
		}
	}
}

func TestWrongExpectationsFailWhateverTheBaselineSays(t *testing.T) {
	t.Parallel()
	for old, c := range map[string]struct{ new, kind string }{
		`"tool_error"`: {`"ok"`, "outcome"},
		`["alpha"]`:    {`["gamma"]`, "mention"},
		`{"file":"miss"},"expect":{"outcome":"ok"}}]`: {`{"file":"first"},"expect":{"outcome":"ok"}}]`, "origin"},
	} {
		suite := approved(t, readScenario)
		edit(t, filepath.Join(suite, "scenarios", "reading.json"), old, c.new)
		code, s := replayJSON(t, "ok", suite, "--repeat", "1")
		if code != 1 || len(s.Mismatches) != 1 || s.Mismatches[0].Kind != c.kind {
			t.Errorf("%s: exit %d, %+v", c.kind, code, s.Mismatches)
		}
		code, out, _ := against("ok", "approve", "--fingerprint", s.Fingerprint, "--reason", "x", suite, "reading")
		if code != 1 || !strings.Contains(out, "Not approved") {
			t.Errorf("%s: approve: %d %s", c.kind, code, out)
		}
		// Without the baseline the expectation still blocks approval.
		if err := os.RemoveAll(filepath.Join(suite, "baselines")); err != nil {
			t.Fatal(err)
		}
		code, out, _ = against("ok", "approve", "--fingerprint", s.Fingerprint, "--reason", "x", suite, "reading")
		if code != 1 || !strings.Contains(out, c.kind) {
			t.Errorf("%s: first approval: %d %s", c.kind, code, out)
		}
	}
}

func TestApprovalIsExplicitAndKeepsHistory(t *testing.T) {
	t.Parallel()
	suite := approved(t, strings.Replace(readScenario, `,"mentions":["alpha"]`, "", 1))
	first := filepath.Join(suite, "baselines", "reading", "0001.json")
	original, err := os.ReadFile(first)
	if err != nil {
		t.Fatal(err)
	}
	_, s := replayJSON(t, "changed", suite, "--repeat", "1")
	for name, args := range map[string][]string{
		"no fingerprint":    {"approve", "--reason", "x", suite, "reading"},
		"no reason":         {"approve", "--fingerprint", s.Fingerprint, suite, "reading"},
		"blank reason":      {"approve", "--fingerprint", s.Fingerprint, "--reason", " ", suite, "reading"},
		"no scenario":       {"approve", "--fingerprint", s.Fingerprint, "--reason", "x", suite},
		"other fingerprint": {"approve", "--fingerprint", s.Approved, "--reason", "x", suite, "reading"},
	} {
		if code, out, errOut := against("changed", args...); code == 0 {
			t.Errorf("%s was approved: %s%s", name, out, errOut)
		}
	}
	if code, out, _ := against("ok", "approve", "--fingerprint", s.Approved, "--reason", "x", suite, "reading"); code != 1 || !strings.Contains(out, "0001.json already approves") {
		t.Errorf("the same behaviour twice: %d %s", code, out)
	}
	if files, _ := os.ReadDir(filepath.Dir(first)); len(files) != 1 {
		t.Fatalf("a refused approval left %v", files)
	}
	code, out, _ := against("changed", "approve", "--fingerprint", s.Fingerprint, "--reason", "omega is the new name", suite, "reading")
	if code != 0 || !strings.Contains(out, "0002.json") || !strings.Contains(out, "omega") {
		t.Fatalf("approve: %d %s", code, out)
	}
	if now, _ := os.ReadFile(first); !bytes.Equal(now, original) {
		t.Error("approval changed the earlier baseline")
	}
	if code, s := replayJSON(t, "changed", suite); code != 0 || s.Baseline != 2 {
		t.Errorf("after approval: %d %+v", code, s)
	}
	code, out, _ = mcpreplay("diff", suite, "reading")
	if code != 0 || !strings.Contains(out, "0001.json to 0002.json") || !strings.Contains(out, "omega is the new name") || !strings.Contains(out, "Expected: `\"alpha\"`") {
		t.Errorf("diff: %d %s", code, out)
	}
	if code, out, _ = mcpreplay("diff", suite, "reading", "2", "2"); code != 0 || !strings.Contains(out, "No differences.") {
		t.Errorf("diff of one with itself: %d %s", code, out)
	}
	if code, _, errOut := mcpreplay("diff", suite, "reading", "1", "3"); code != 2 || !strings.Contains(errOut, "2 approved baselines") {
		t.Errorf("diff past the end: %d %s", code, errOut)
	}
}

func TestEditedOrRemovedBaselinesAreRefused(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]func(t *testing.T, dir string){
		"edited answer": func(t *testing.T, dir string) { edit(t, filepath.Join(dir, "0002.json"), "omega", "alpha") },
		"edited chain": func(t *testing.T, dir string) {
			edit(t, filepath.Join(dir, "0002.json"), `"previous": "sha256:`, `"previous": "sha256:0`)
		},
		"unknown field": func(t *testing.T, dir string) {
			edit(t, filepath.Join(dir, "0001.json"), `"number"`, `"Number": 1, "number"`)
		},
		"removed":       func(t *testing.T, dir string) { os.Remove(filepath.Join(dir, "0001.json")) },
		"newer version": func(t *testing.T, dir string) { edit(t, filepath.Join(dir, "0001.json"), "baseline/1", "baseline/2") },
		"no scenario":   func(t *testing.T, dir string) { os.Mkdir(filepath.Join(filepath.Dir(dir), "gone"), 0o755) },
	} {
		t.Run(name, func(t *testing.T) {
			suite := approved(t, strings.Replace(readScenario, `,"mentions":["alpha"]`, "", 1))
			approveNow(t, "changed", suite)
			change(t, filepath.Join(suite, "baselines", "reading"))
			if code, _, errOut := mcpreplay("validate", suite); code != 2 || !strings.Contains(errOut, "baselines") {
				t.Errorf("exit %d: %s", code, errOut)
			}
		})
	}
}

func TestInvalidScenariosAreNamed(t *testing.T) {
	t.Parallel()
	for _, c := range []struct{ old, new, message string }{
		{`scenario/1`, `scenario/2`, "reads up to 1: use a newer mcpreplay"},
		{`scenario/1`, `scenario/01`, "schema is"},
		{`mcpreplay.scenario/1`, `mcpreplay.baseline/1`, "schema is"},
		{`"schema":"mcpreplay.scenario/1",`, ``, "schema is missing"},
		{`"objective":"Find beta."`, `"objective":" "`, "objective is missing"},
		{`"objective":"Find beta."`, `"objective":"x","setup":"rm -rf /"`, "setup is not a field"},
		{`"tool":"read"`, `"tool":"read","tool":"echo"`, `key "tool" appears twice`},
		{`"tool":"read"`, `"Tool":"read"`, "steps[0].Tool is not a field"},
		{`"name":"first"`, `"name":"miss"`, "comes earlier"},
		{`"name":"first"`, `"name":"First!"`, "steps[1].name"},
		{`"from":{"file":"miss"}`, `"from":{"file":"second"}`, "no earlier step"},
		{`"from":{"file":"miss"}`, `"from":{"path":"miss"}`, "not a text argument"},
		{`"outcome":"tool_error"`, `"outcome":"error"`, "steps[0].expect.outcome"},
		{`"mentions":["alpha"]`, `"mentions":[""]`, "mentions[0]"},
		{`"arguments":{"file":"a.txt"}`, `"arguments":[]`, "steps[1].arguments is not an object"},
		{`"expect":{"outcome":"ok"}}]`, `"expect":{"outcome":"ok"},"ignore":["n"]}]`, "JSON pointer"},
		{`}}]}`, `}}]} {}`, "more than one JSON value"},
		{`}}]}`, `}}]`, "unexpected EOF"},
		{`Find beta`, "Find \xff", "UTF-8"},
	} {
		suite := newSuite(t, strings.Replace(readScenario, c.old, c.new, 1))
		code, _, errOut := mcpreplay("validate", suite)
		if code != 2 || !strings.Contains(errOut, c.message) || !strings.Contains(errOut, "reading.json") {
			t.Errorf("%s: exit %d: %s", c.new, code, errOut)
		}
	}
	deep := strings.Repeat("[", 300) + strings.Repeat("]", 300)
	if _, err := parseJSON([]byte(deep)); err == nil || !strings.Contains(err.Error(), "levels") {
		t.Errorf("deep nesting: %v", err)
	}
	suite := newSuite(t, readScenario)
	write(t, filepath.Join(suite, "scenarios", "Bad Name.json"), readScenario)
	if code, _, errOut := mcpreplay("validate", suite); code != 2 || !strings.Contains(errOut, "Bad Name.json") {
		t.Errorf("a bad file name: %d %s", code, errOut)
	}
	if code, _, _ := mcpreplay("validate", t.TempDir()); code != 2 {
		t.Error("an empty directory is not a suite")
	}
}

func oneStep(tool, arguments, rest string) string {
	return `{"schema":"mcpreplay.scenario/1","objective":"One call.","steps":[{"name":"only","tool":"` + tool + `","arguments":` + arguments + rest + `}]}`
}

const wantOK = `,"expect":{"outcome":"ok"}`

func TestNormalizationLeavesNothingOfThisComputer(t *testing.T) {
	t.Parallel()
	suite := approved(t, oneStep("where", `{}`, wantOK))
	data, err := os.ReadFile(filepath.Join(suite, "baselines", "reading", "0001.json"))
	if err != nil {
		t.Fatal(err)
	}
	b := string(data)
	if strings.Count(b, `{repo}/a.txt`) != 6 || strings.Contains(b, "mcpreplay-") || strings.Contains(b, `\r`) || strings.Contains(b, "_meta") || !strings.Contains(b, `"n": 1,`) {
		t.Errorf("baseline:\n%s", b)
	}
	// {repo} in an argument reaches the server as the real path and the baseline as {repo}.
	suite = approved(t, oneStep("read", `{"file":"{repo}/b.txt"}`, `,"expect":{"outcome":"ok","mentions":["beta"]}`))
	if code, s := replayJSON(t, "ok", suite); code != 0 {
		t.Errorf("%+v", s)
	}
}

// A server may answer with the length of a path, which normalization cannot see.
func TestWorkspacePathsHaveOneLength(t *testing.T) {
	t.Parallel()
	suite := newSuite(t, readScenario)
	lengths := map[int]bool{}
	for range 40 {
		w, err := newWorkspace(t.Context(), suite, nil, nil)
		if err != nil {
			t.Fatal(err)
		}
		lengths[len(w.repo)] = true
		if err := w.close(); err != nil {
			t.Error(err)
		}
	}
	if len(lengths) != 1 {
		t.Errorf("lengths: %v", lengths)
	}
}

func TestEveryReplayStartsFromTheSameFiles(t *testing.T) {
	t.Parallel()
	suite := approved(t, oneStep("count", `{}`, `,"expect":{"outcome":"ok","mentions":["1"]}`))
	if code, s := replayJSON(t, "ok", suite, "--repeat", "4"); code != 0 {
		t.Errorf("%+v", s.Mismatches)
	}
	if _, err := os.Stat(filepath.Join(suite, "repo", "count.txt")); err == nil {
		t.Error("the server wrote into the suite")
	}
	edit(t, filepath.Join(suite, "repo", "b.txt"), "beta", "gamma")
	if code, s := replayJSON(t, "ok", suite); code != 1 || s.Mismatches[0].Kind != "repository" {
		t.Errorf("a changed repo: %d %+v", code, s.Mismatches)
	}
	if code, out, _ := mcpreplay("validate", suite); code != 1 || !strings.Contains(out, "repository") {
		t.Errorf("validate: %d %s", code, out)
	}
}

func TestUnstableAnswersFailAndCannotBeApproved(t *testing.T) {
	t.Parallel()
	suite := newSuite(t, oneStep("echo", `{"a":"b"}`, wantOK))
	code, s := replayJSON(t, "clock", suite)
	if code != 1 || s.Status != statusFail || !strings.HasPrefix(s.Mismatches[0].Kind, "unstable") || s.Replays != 2 {
		t.Fatalf("%d %+v", code, s)
	}
	write(t, filepath.Join(suite, "scenarios", "reading.json"), oneStep("echo", `{"a":"b"}`, wantOK+`,"ignore":["/content/0/text","/structured/text"]`))
	approveNow(t, "clock", suite)
	if code, s := replayJSON(t, "clock", suite); code != 0 {
		t.Errorf("with the clock ignored: %+v", s.Mismatches)
	}
	write(t, filepath.Join(suite, "scenarios", "reading.json"), oneStep("echo", `{"a":"b"}`, wantOK+`,"ignore":["/structured/gone"]`))
	if code, s := replayJSON(t, "ok", suite); code != 1 || s.Mismatches[0].Kind != "ignore" {
		t.Errorf("an ignore entry for nothing: %+v", s.Mismatches)
	}
}

func TestServerTroubleIsExplained(t *testing.T) {
	t.Parallel()
	suite := newSuite(t, readScenario)
	for mode, want := range map[string]string{
		"crash":        `boom: \x1b[31mout of parts`,
		"chatter":      "looking for beginning of value): starting up",
		"stray":        "an answer with id 99",
		"old-protocol": `the server speaks MCP "1999-01-01"`,
		"hang":         "no answer to tools/call within 5s",
		"pings":        "without reading the replies",
		"flood":        "token too long",
		"twice":        `key "jsonrpc" appears twice`,
	} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			timeout := "30s"
			if mode == "hang" {
				timeout = "5s"
			}
			code, out, errOut := against(mode, "run", "--timeout", timeout, suite)
			if code != 2 || !strings.Contains(out, want) || !strings.Contains(out, "reading: ERROR") {
				t.Errorf("exit %d\n%s%s", code, out, errOut)
			}
		})
	}
	t.Run("missing", func(t *testing.T) {
		code, out, _ := mcpreplay("run", suite, "--", "no-such-server")
		if code != 2 || !strings.Contains(out, "cannot start the server") {
			t.Errorf("exit %d %s", code, out)
		}
	})
	t.Run("rpc error", func(t *testing.T) {
		suite := newSuite(t, oneStep("nope", `{}`, `,"expect":{"outcome":"rpc_error","mentions":["unknown tool"]}`))
		approveNow(t, "ok", suite)
	})
}

func TestAModelCallFailsWheneverItComes(t *testing.T) {
	t.Parallel()
	suite := approved(t, readScenario)
	for _, mode := range []string{"second-asks:" + filepath.Join(t.TempDir(), "asked"), "parting"} {
		if code, s := replayJSON(t, mode, suite); code != 1 || s.ModelCalls == 0 || s.Mismatches[0].Kind != kindModelCall || s.Fingerprint != s.Approved {
			t.Errorf("%s: %d %+v", mode, code, s)
		}
	}
	fresh := newSuite(t, readScenario)
	_, s := replayJSON(t, "ok", fresh)
	code, out, _ := against("second-asks:"+filepath.Join(t.TempDir(), "asked"), "approve", "--fingerprint", s.Fingerprint, "--reason", "r", fresh, "reading")
	if code != 1 || !strings.Contains(out, kindModelCall) {
		t.Errorf("approve: %d %s", code, out)
	}
}

func TestSlowEndingsDoNotFailAReplay(t *testing.T) {
	t.Parallel()
	suite := approved(t, readScenario)
	for _, mode := range []string{"stays", "child"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			if code, s := replayJSON(t, mode, suite, "--repeat", "2"); code != 0 {
				t.Errorf("%d %+v", code, s)
			}
		})
	}
}

func TestRelativeProgramsStartFromTheCallersDirectory(t *testing.T) {
	exe, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	suite, here := approved(t, readScenario), t.TempDir()
	if err := os.WriteFile(filepath.Join(here, "server.exe"), exe, 0o755); err != nil {
		t.Fatal(err)
	}
	t.Chdir(here)
	if code, out, errOut := mcpreplay("run", "--env", serverMode+"=ok", suite, "--", "./server.exe"); code != 0 {
		t.Errorf("%d %s%s", code, out, errOut)
	}
}

func TestTwoApprovalsAtOnceAddOneBaseline(t *testing.T) {
	t.Parallel()
	suite := newSuite(t, readScenario)
	_, s := replayJSON(t, "ok", suite)
	codes := make(chan int, 2)
	for range 2 {
		go func() {
			code, _, _ := against("ok", "approve", "--fingerprint", s.Fingerprint, "--reason", "r", suite, "reading")
			codes <- code
		}()
	}
	if a, b := <-codes, <-codes; (a == 0) == (b == 0) {
		t.Errorf("exit %d and %d", a, b)
	}
	if code, out, _ := mcpreplay("validate", suite); code != 0 || !strings.Contains(out, "0001.json") {
		t.Errorf("%d %s", code, out)
	}
}

func TestTheServerGetsNoModelAndNoSecrets(t *testing.T) {
	suite := newSuite(t, readScenario)
	code, s := replayJSON(t, "sampling", suite, "--repeat", "1")
	if code != 1 || s.ModelCalls != 3 || s.Mismatches[0].Kind != "model call" {
		t.Errorf("sampling: %d %+v", code, s)
	}
	if code, s := replayJSON(t, "talkative", suite); s.Status != statusUnapproved {
		t.Errorf("pings and notifications are no mismatch: %d %+v", code, s)
	}
	t.Setenv("MCPREPLAY_SECRET", "hunter2")
	suite = newSuite(t, oneStep("env", `{}`, `,"expect":{"outcome":"ok","mentions":["key= tz=UTC"]}`))
	if _, s := replayJSON(t, "ok", suite); s.Status != statusUnapproved {
		t.Errorf("a variable got through: %+v", s.Mismatches)
	}
	if _, s := replayJSON(t, "ok", suite, "--env", "MCPREPLAY_SECRET"); s.Status != statusFail || !strings.Contains(s.Mismatches[0].Actual, "hunter2") {
		t.Errorf("--env passes it on: %+v", s)
	}
}

func TestPrivateAnswersAreNotApproved(t *testing.T) {
	t.Parallel()
	home, err := os.UserHomeDir()
	if err != nil {
		t.Skip(err)
	}
	for name, value := range map[string]string{
		"home directory": filepath.Join(home, "notes"), "credential": "ghp_" + strings.Repeat("x", 36),
	} {
		b, _ := json.Marshal(map[string]string{"v": value})
		suite := newSuite(t, oneStep("echo", string(b), wantOK))
		_, s := replayJSON(t, "ok", suite, "--repeat", "1")
		code, out, _ := against("ok", "approve", "--fingerprint", s.Fingerprint, "--reason", "x", suite, "reading")
		if code != 1 || !strings.Contains(out, name) || strings.Contains(out, value) {
			t.Errorf("%s: %d %s", name, code, out)
		}
		if _, err := os.Stat(filepath.Join(suite, "baselines")); err == nil {
			t.Errorf("%s: something was written", name)
		}
	}
}

func TestSetupRunsOnceInTheCopy(t *testing.T) {
	t.Parallel()
	suite := newSuite(t, oneStep("read", `{"file":"built.txt"}`, `,"expect":{"outcome":"ok","mentions":["built"]}`))
	code, out, errOut := mcpreplay("run", "--setup", "go run {repo}/build.go", suite, "--", "x")
	if code != 2 || !strings.Contains(errOut, `setup ["go" "run" "{repo}/build.go"]`) {
		t.Fatalf("a failing setup: %d %s%s", code, out, errOut)
	}
	write(t, filepath.Join(suite, "repo", "build.go"), "package main\n\nimport \"os\"\n\nfunc main() {\n\tif os.WriteFile(os.Args[1]+\"/built.txt\", []byte(\"built\"), 0o600) != nil {\n\t\tos.Exit(1)\n\t}\n}\n")
	if _, s := replayJSON(t, "ok", suite, "--setup", "go run {repo}/build.go {repo}"); s.Status != statusUnapproved {
		t.Errorf("%+v", s)
	}
	if _, err := os.Stat(filepath.Join(suite, "repo", "built.txt")); err == nil {
		t.Error("setup wrote into the suite")
	}
}

func TestLinksInASuiteAreRefused(t *testing.T) {
	t.Parallel()
	suite := newSuite(t, readScenario)
	if err := os.Symlink(t.TempDir(), filepath.Join(suite, "repo", "out")); err != nil {
		t.Skip("no right to make links here:", err)
	}
	if code, _, errOut := against("ok", "run", suite); code != 2 || !strings.Contains(errOut, "not a plain file") {
		t.Errorf("%d %s", code, errOut)
	}
}

func TestUsage(t *testing.T) {
	t.Parallel()
	suite := newSuite(t, readScenario)
	for _, args := range [][]string{
		{}, {"nope"}, {"run"}, {"run", suite}, {"run", "--repeat", "0", suite, "--", "x"}, {"run", suite, "gone", "--", "x"},
		{"run", "--setup", " ", suite, "--", "x"}, {"run", "--env", "MCPREPLAY_UNSET", suite, "--", "x"}, {"run", "--env", "=x", suite, "--", "x"},
		{"validate", suite, "--", "x"}, {"validate", suite, "reading"}, {"validate", "--json", suite}, {"diff", suite}, {"diff", suite, "reading"}, {"diff", suite, "reading", "a", "b"},
	} {
		if code, _, _ := mcpreplay(args...); code != 2 {
			t.Errorf("%q: exit %d", args, code)
		}
	}
	for _, args := range [][]string{{"help"}, {"run", "-h"}} {
		if code, out, _ := mcpreplay(args...); code != 0 || !strings.Contains(out, "mcpreplay run") {
			t.Errorf("%q: exit %d %s", args, code, out)
		}
	}
}

func TestUntrustedTextStaysInItsCell(t *testing.T) {
	t.Parallel()
	if got := cell("a|b`c\n\x1b[2J\u202e<img>"); got != "`` a\\|b`c\\n\\x1b[2J\\u202e<img> ``" {
		t.Errorf("%s", got)
	}
	long := strings.Repeat("x", 500)
	a, b := shortPair(long+"1", long+"2")
	if a == b || !strings.HasSuffix(a, "1") || !strings.HasSuffix(b, "2") {
		t.Errorf("a late difference is cut off: %q %q", a, b)
	}
}

func TestMentionsReadTextNotFieldNames(t *testing.T) {
	t.Parallel()
	suite := newSuite(t, oneStep("read", `{"file":"b.txt"}`, `,"expect":{"outcome":"ok","mentions":["structured"]}`))
	if code, s := replayJSON(t, "ok", suite); code != 1 || s.Mismatches[0].Kind != "mention" || s.Mismatches[0].Actual != "ok: beta" {
		t.Errorf("%d %+v", code, s.Mismatches)
	}
	if got := allText(map[string]any{"structured": map[string]any{"name": []any{"x", json.Number("1")}}}); got != "x\n" {
		t.Errorf("%q", got)
	}
}

func TestAnswersAreKeptWhole(t *testing.T) {
	t.Parallel()
	w := &workspace{base: "/tmp/mcpreplay-x", paths: pathForms("/tmp/mcpreplay-x/repo")}
	got, notes := w.normalResult(outcomeRPCError, map[string]any{"code": json.Number("1"), "message": "m", "data": []any{"known: beta"}}, nil)
	if len(notes) != 0 || !strings.Contains(allText(got), "known: beta") {
		t.Errorf("error data: %v %v", got, notes)
	}
	got, _ = w.normalResult(outcomeOK, map[string]any{"content": []any{map[string]any{"type": "resource",
		"resource": map[string]any{"uri": "u", "text": "one\r\nbeta", "_meta": "at"}}}}, nil)
	if want := `{"content":[{"resource":{"text":["one","beta"],"uri":"u"},"type":"resource"}]}`; compact(got) != want || !strings.Contains(allText(got), "beta") {
		t.Errorf("resource: %s", compact(got))
	}
	// Two spellings of one path as keys: neither value may vanish.
	_, notes = w.normalResult(outcomeOK, map[string]any{"structuredContent": map[string]any{"/tmp/mcpreplay-x/repo/a": "1", "/tmp/mcpreplay-x/repo//a": "2"}}, nil)
	if len(notes) != 1 || notes[0].Kind != "temporary path" {
		t.Errorf("colliding keys: %+v", notes)
	}
}

func TestNumbersHaveOneSpelling(t *testing.T) {
	t.Parallel()
	for in, want := range map[string]string{"1.0": "1", "1e2": "100", "-0": "0", "-0.0": "0", "0.10": "0.1", "12345678901234567890": "12345678901234567890",
		"1000000.0": "1000000", "1e6": "1000000", "1000000": "1000000", "-2.50e1": "-25", "1.5e-3": "0.0015", "0.000001": "0.000001",
		"12345678901234567890.5": "12345678901234567890.5", "12345678901234567891.5": "12345678901234567891.5",
		"1e999999999": "1e999999999", "10E+999999998": "1e999999999", "25e-30": "25e-30"} {
		if v, err := parseJSON([]byte(in)); err != nil || compact(v) != want {
			t.Errorf("%s: %s %v", in, compact(v), err)
		}
	}
}

func TestCommittedSuitesAreValid(t *testing.T) {
	t.Parallel()
	for _, suite := range []string{"../../fixtures/mcp-replay/map", exampleSuite} {
		if code, out, errOut := mcpreplay("validate", suite); code != 0 {
			t.Errorf("%s: %s%s", suite, out, errOut)
		}
	}
}

const exampleSuite = "../../examples/mcp-replay/glossary"

func TestTheExampleReplays(t *testing.T) {
	t.Parallel()
	exe := filepath.Join(t.TempDir(), "server.exe")
	if out, err := exec.Command("go", "build", "-o", exe, "../../examples/mcp-replay/server").CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, out)
	}
	if code, out, errOut := mcpreplay("run", exampleSuite, "--", exe); code != 0 {
		t.Errorf("exit %d\n%s%s", code, out, errOut)
	}
}

func TestGuideMatchesTheToolAndCI(t *testing.T) {
	t.Parallel()
	var texts []string
	for _, f := range []string{"../../docs/mcp-replay.md", "../../.github/workflows/ci.yml"} {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		texts = append(texts, string(data))
	}
	for _, f := range regexp.MustCompile(`(?m)^  (--[a-z]+)`).FindAllStringSubmatch(usage, -1) {
		if !strings.Contains(texts[0], "`"+f[1]) {
			t.Errorf("docs/mcp-replay.md does not explain %s", f[1])
		}
	}
	for _, pin := range []string{`cmd/adamap@\S+`, `cmd/scip-go@\S+`} {
		guide, ci := regexp.MustCompile(pin).FindString(texts[0]), regexp.MustCompile(pin).FindString(texts[1])
		if guide == "" || guide != ci {
			t.Errorf("the guide installs %q and CI %q", guide, ci)
		}
	}
}
