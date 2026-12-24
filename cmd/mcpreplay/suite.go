package main

import (
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

const (
	scenarioKind = "mcpreplay.scenario/"
	baselineKind = "mcpreplay.baseline/"
	// version is the only format version so far; docs/mcp-replay.md has the rules for the next one.
	version = 1
)

const (
	outcomeOK        = "ok"
	outcomeToolError = "tool_error"
	outcomeRPCError  = "rpc_error"
)

// suite is a directory with repo/, scenarios/<name>.json and baselines/<name>/<number>.json.
type suite struct {
	Dir       string
	Scenarios []scenario
}

type scenario struct {
	Name      string
	Objective string
	Steps     []step
	Baselines []baseline // oldest first
}

type step struct {
	Name      string
	Tool      string
	Arguments map[string]any
	// From names, per argument, the earlier step whose answer must contain its value.
	From     map[string]string
	Outcome  string
	Mentions []string
	Ignore   []string
}

// call is one tool call and its normalized answer.
type call struct {
	Step      string         `json:"step"`
	Tool      string         `json:"tool"`
	Arguments map[string]any `json:"arguments"`
	Outcome   string         `json:"outcome"`
	Result    map[string]any `json:"result"`
}

func (c call) key() string { return c.Tool + " " + compact(c.Arguments) }

type server struct {
	Name    string `json:"name"`
	Version string `json:"version"`
}

type baseline struct {
	Schema      string `json:"schema"`
	Scenario    string `json:"scenario"`
	Number      int    `json:"number"`
	Previous    string `json:"previous"`
	Reason      string `json:"reason"`
	Server      server `json:"server"`
	Repository  string `json:"repository"`
	Fingerprint string `json:"fingerprint"`
	Calls       []call `json:"calls"`
}

// fingerprint covers what an agent could see: the repository, and each call with its answer. Step
// names, the reason and the server's version are labels, so they are left out.
func fingerprint(repository string, calls []call) string {
	list := make([]any, len(calls))
	for i, c := range calls {
		list[i] = map[string]any{"tool": c.Tool, "arguments": c.Arguments, "outcome": c.Outcome, "result": c.Result}
	}
	return digest(encodeJSON(map[string]any{
		"schema": fmt.Sprint(baselineKind, version), "repository": repository, "calls": list,
	}, ""))
}

func digest(data []byte) string { return fmt.Sprintf("sha256:%x", sha256.Sum256(data)) }

func (s scenario) current() *baseline {
	if len(s.Baselines) == 0 {
		return nil
	}
	return &s.Baselines[len(s.Baselines)-1]
}

var nameForm = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

func loadSuite(dir string) (suite, error) {
	s := suite{Dir: dir}
	if info, err := os.Stat(filepath.Join(dir, "repo")); err != nil || !info.IsDir() {
		return s, fmt.Errorf("%s has no repo directory; a suite holds repo/, scenarios/ and baselines/", dir)
	}
	files, err := os.ReadDir(filepath.Join(dir, "scenarios"))
	if err != nil {
		return s, err
	}
	known := map[string]bool{}
	for _, f := range files {
		name, isJSON := strings.CutSuffix(f.Name(), ".json")
		path := filepath.Join(dir, "scenarios", f.Name())
		if !isJSON || !nameForm.MatchString(name) {
			return s, fmt.Errorf("%s: a scenario is named with lower-case letters, digits and hyphens, and ends in .json", path)
		}
		sc, err := loadScenario(path, name)
		if err != nil {
			return s, fmt.Errorf("%s: %w", path, err)
		}
		if sc.Baselines, err = loadBaselines(filepath.Join(dir, "baselines", name), name); err != nil {
			return s, err
		}
		s.Scenarios = append(s.Scenarios, sc)
		known[name] = true
	}
	if len(s.Scenarios) == 0 {
		return s, fmt.Errorf("%s holds no scenarios", filepath.Join(dir, "scenarios"))
	}
	dirs, err := os.ReadDir(filepath.Join(dir, "baselines"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return s, err
	}
	for _, d := range dirs {
		if !known[d.Name()] {
			return s, fmt.Errorf("%s belongs to no scenario", filepath.Join(dir, "baselines", d.Name()))
		}
	}
	return s, nil
}

func readObject(path, kind string) (fields, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return fields{}, err
	}
	v, err := parseJSON(data)
	if err != nil {
		return fields{}, err
	}
	f, err := asFields("", v)
	if err != nil {
		return f, err
	}
	schema, err := f.str("schema")
	if err != nil {
		return f, err
	}
	var got int
	if n, _ := fmt.Sscanf(schema, kind+"%d", &got); n != 1 || schema != fmt.Sprint(kind, got) || got < 1 {
		return f, fmt.Errorf("schema is %q, not %q", schema, fmt.Sprint(kind, version))
	}
	if got > version {
		return f, fmt.Errorf("schema is version %d and this mcpreplay reads up to %d: use a newer mcpreplay", got, version)
	}
	return f, nil
}

func loadScenario(path, name string) (scenario, error) {
	sc := scenario{Name: name}
	f, err := readObject(path, scenarioKind)
	if err != nil {
		return sc, err
	}
	if err := f.only("schema", "objective", "steps"); err != nil {
		return sc, err
	}
	if sc.Objective, err = f.str("objective"); err != nil {
		return sc, err
	}
	steps, err := f.list("steps")
	if err != nil {
		return sc, err
	}
	if len(steps) == 0 {
		return sc, errors.New("steps is empty")
	}
	seen := map[string]bool{}
	for i, v := range steps {
		st, err := readStep(fmt.Sprintf("steps[%d]", i), v)
		if err != nil {
			return sc, err
		}
		if seen[st.Name] {
			return sc, fmt.Errorf("steps[%d]: a step named %q comes earlier", i, st.Name)
		}
		for arg, from := range st.From {
			if _, ok := st.Arguments[arg].(string); !ok {
				return sc, fmt.Errorf("steps[%d].from: %q is not a text argument of this step", i, arg)
			}
			if !seen[from] {
				return sc, fmt.Errorf("steps[%d].from: no earlier step is named %q", i, from)
			}
		}
		seen[st.Name] = true
		sc.Steps = append(sc.Steps, st)
	}
	return sc, nil
}

func readStep(at string, v any) (step, error) {
	var st step
	f, err := asFields(at, v)
	if err != nil {
		return st, err
	}
	if err := f.only("name", "tool", "arguments", "from", "expect", "ignore"); err != nil {
		return st, err
	}
	if st.Name, err = f.str("name"); err != nil {
		return st, err
	}
	if !nameForm.MatchString(st.Name) {
		return st, fmt.Errorf("%s.name: %q is not lower-case letters, digits and hyphens", at, st.Name)
	}
	if st.Tool, err = f.str("tool"); err != nil {
		return st, err
	}
	args, err := f.object("arguments")
	if err != nil {
		return st, err
	}
	st.Arguments = args.m
	if f.has("from") {
		from, err := f.object("from")
		if err != nil {
			return st, err
		}
		st.From = map[string]string{}
		for _, k := range sortedKeys(from.m) {
			if st.From[k], err = from.str(k); err != nil {
				return st, err
			}
		}
	}
	expect, err := f.object("expect")
	if err != nil {
		return st, err
	}
	if err := expect.only("outcome", "mentions"); err != nil {
		return st, err
	}
	if st.Outcome, err = expect.str("outcome"); err != nil {
		return st, err
	}
	if !slices.Contains([]string{outcomeOK, outcomeToolError, outcomeRPCError}, st.Outcome) {
		return st, fmt.Errorf("%s.expect.outcome: %q is not ok, tool_error or rpc_error", at, st.Outcome)
	}
	if st.Mentions, err = expect.strings("mentions"); err != nil {
		return st, err
	}
	if st.Ignore, err = f.strings("ignore"); err != nil {
		return st, err
	}
	for _, p := range st.Ignore {
		if !strings.HasPrefix(p, "/") {
			return st, fmt.Errorf("%s.ignore: %q is not a JSON pointer such as /structured/created", at, p)
		}
	}
	return st, nil
}

// loadBaselines reads 0001.json, 0002.json and so on, and checks that none is missing, edited or
// out of its chain.
func loadBaselines(dir, name string) ([]baseline, error) {
	files, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var out []baseline
	previous := ""
	for i, f := range files {
		path := filepath.Join(dir, f.Name())
		if want := baselineFile(i + 1); f.Name() != want {
			return nil, fmt.Errorf("%s: expected %s here; baselines are numbered without gaps and never removed", path, want)
		}
		b, err := loadBaseline(path)
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		if b.Scenario != name || b.Number != i+1 || b.Previous != previous {
			return nil, fmt.Errorf("%s: scenario, number or previous does not fit its place after %q", path, previous)
		}
		if got := fingerprint(b.Repository, b.Calls); got != b.Fingerprint {
			return nil, fmt.Errorf("%s: the contents give %s but the file says %s: a baseline is not edited, a new one is approved", path, got, b.Fingerprint)
		}
		previous = b.Fingerprint
		out = append(out, b)
	}
	return out, nil
}

func baselineFile(n int) string { return fmt.Sprintf("%04d.json", n) }

func loadBaseline(path string) (baseline, error) {
	var b baseline
	f, err := readObject(path, baselineKind)
	if err != nil {
		return b, err
	}
	if err := f.only("schema", "scenario", "number", "previous", "reason", "server", "repository", "fingerprint", "calls"); err != nil {
		return b, err
	}
	calls, err := f.list("calls")
	if err != nil {
		return b, err
	}
	for i, v := range calls {
		c, err := asFields(fmt.Sprintf("calls[%d]", i), v)
		if err != nil {
			return b, err
		}
		if err := c.only("step", "tool", "arguments", "outcome", "result"); err != nil {
			return b, err
		}
		for _, k := range []string{"arguments", "result"} {
			if _, err := c.object(k); err != nil {
				return b, err
			}
		}
	}
	// The shape is checked; the decoder fills the struct and still refuses a wrong type.
	dec := json.NewDecoder(strings.NewReader(compact(f.m)))
	dec.UseNumber()
	return b, dec.Decode(&b)
}

// fields reads an object by exact key, with errors that name the place.
type fields struct {
	at string
	m  map[string]any
}

func asFields(at string, v any) (fields, error) {
	m, ok := v.(map[string]any)
	if !ok {
		return fields{}, fmt.Errorf("%s is not an object", place(at))
	}
	return fields{at, m}, nil
}

func place(at string) string {
	if at == "" {
		return "the file"
	}
	return at
}

func (f fields) name(key string) string { return strings.TrimPrefix(f.at+"."+key, ".") }

func (f fields) has(key string) bool { _, ok := f.m[key]; return ok }

func (f fields) only(keys ...string) error {
	for _, k := range sortedKeys(f.m) {
		if !slices.Contains(keys, k) {
			return fmt.Errorf("%s is not a field; %s takes %s", f.name(k), place(f.at), strings.Join(keys, ", "))
		}
	}
	return nil
}

func (f fields) str(key string) (string, error) {
	s, ok := f.m[key].(string)
	if !ok || strings.TrimSpace(s) == "" {
		return "", fmt.Errorf("%s is missing, empty or not text", f.name(key))
	}
	return s, nil
}

func (f fields) object(key string) (fields, error) {
	if !f.has(key) {
		return fields{}, fmt.Errorf("%s is missing", f.name(key))
	}
	return asFields(f.name(key), f.m[key])
}

func (f fields) list(key string) ([]any, error) {
	l, ok := f.m[key].([]any)
	if !ok {
		return nil, fmt.Errorf("%s is missing or not a list", f.name(key))
	}
	return l, nil
}

func (f fields) strings(key string) ([]string, error) {
	if !f.has(key) {
		return nil, nil
	}
	l, err := f.list(key)
	if err != nil {
		return nil, err
	}
	var out []string
	for i, v := range l {
		s, ok := v.(string)
		if !ok || s == "" {
			return nil, fmt.Errorf("%s[%d] is empty or not text", f.name(key), i)
		}
		out = append(out, s)
	}
	return out, nil
}
