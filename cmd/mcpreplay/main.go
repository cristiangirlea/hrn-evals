// Command mcpreplay replays scripted MCP tool calls against a real server, in a copy of a synthetic
// repository, and compares every answer with a baseline a person approved. It runs no model.
// docs/mcp-replay.md is the guide.
package main

import (
	"cmp"
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/signal"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

const usage = `mcpreplay replays MCP tool scenarios against a real server and compares the answers with
approved baselines. No model runs.

  mcpreplay validate SUITE
      check the files alone, without starting anything
  mcpreplay run [flags] SUITE [SCENARIO...] -- SERVER [ARG...]
      replay and report; never writes to the suite
  mcpreplay approve [flags] --fingerprint DIGEST --reason TEXT SUITE SCENARIO -- SERVER [ARG...]
      replay again and, if the fingerprint is the one given, add it as the next baseline
  mcpreplay diff SUITE SCENARIO [OLDER NEWER]
      compare two approved baselines, by default the last two

A SUITE is a directory with repo/, scenarios/ and baselines/. SERVER is an MCP server on stdio; in
its arguments {repo} is the private copy of repo/ it works in, which is also its directory.

Flags of run and approve:
  --setup "COMMAND ARG..."  run this in the copy first, such as an indexer; may be repeated; split
                            at spaces, with no shell and no quoting
  --env NAME[=VALUE]        pass this variable on; may be repeated; others are withheld
  --repeat N                replay each scenario N times and require one fingerprint (default 3)
  --timeout DURATION        for the start and for each call (default 30s)
  --answers                 print every answer in full, not only unapproved ones (run only)
  --json                    print the report as JSON (run only)

Exit status: 0 all passed, 1 a scenario failed or has no baseline, 2 the replay could not run.
`

var errUsage = errors.New("see mcpreplay help")

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	os.Exit(run(ctx, os.Args[1:], os.Stdout, os.Stderr))
}

func run(ctx context.Context, args []string, stdout, stderr io.Writer) int {
	commands := map[string]func(context.Context, options, io.Writer) (int, error){
		"validate": validate, "run": replaySuite, "approve": approve, "diff": diffBaselines,
	}
	if len(args) == 0 || slices.Contains([]string{"help", "-h", "--help"}, args[0]) {
		fmt.Fprint(stdout, usage)
		if len(args) == 0 {
			return 2
		}
		return 0
	}
	command, ok := commands[args[0]]
	if !ok {
		fmt.Fprintf(stderr, "mcpreplay: no command %q; %v\n", args[0], errUsage)
		return 2
	}
	o, err := parseOptions(args[0], args[1:])
	if errors.Is(err, flag.ErrHelp) {
		fmt.Fprint(stdout, usage)
		return 0
	}
	status := 2
	if err == nil {
		status, err = command(ctx, o, stdout)
	}
	if err != nil {
		fmt.Fprintf(stderr, "mcpreplay %s: %v\n", args[0], err)
		return 2
	}
	return status
}

type options struct {
	suite       string
	names       []string
	server      []string
	setups      [][]string
	env         []string
	repeat      int
	timeout     time.Duration
	json        bool
	answers     bool
	fingerprint string
	reason      string
}

func parseOptions(command string, args []string) (options, error) {
	var o options
	if i := slices.Index(args, "--"); i >= 0 {
		args, o.server = args[:i], args[i+1:]
	}
	fl := flag.NewFlagSet(command, flag.ContinueOnError)
	fl.SetOutput(io.Discard)
	replays := command == "run" || command == "approve"
	if replays {
		fl.Func("setup", "", func(s string) error {
			fields := strings.Fields(s)
			if len(fields) == 0 {
				return errors.New("no command")
			}
			o.setups = append(o.setups, fields)
			return nil
		})
		fl.Func("env", "", func(s string) error { o.env = append(o.env, s); return nil })
		fl.IntVar(&o.repeat, "repeat", 3, "")
		fl.DurationVar(&o.timeout, "timeout", 30*time.Second, "")
	}
	if command == "run" {
		fl.BoolVar(&o.json, "json", false, "")
		fl.BoolVar(&o.answers, "answers", false, "")
	}
	if command == "approve" {
		fl.StringVar(&o.fingerprint, "fingerprint", "", "")
		fl.StringVar(&o.reason, "reason", "", "")
	}
	var plain []string
	for len(args) > 0 {
		if err := fl.Parse(args); err != nil {
			return o, err
		}
		if args = fl.Args(); len(args) > 0 {
			plain, args = append(plain, args[0]), args[1:]
		}
	}
	if len(plain) == 0 {
		return o, fmt.Errorf("no suite given; %w", errUsage)
	}
	o.suite, o.names = plain[0], plain[1:]
	switch {
	case replays && len(o.server) == 0:
		return o, fmt.Errorf("no server given after --; %w", errUsage)
	case !replays && len(o.server) > 0:
		return o, fmt.Errorf("%s starts no server; %w", command, errUsage)
	case replays && (o.repeat < 1 || o.timeout <= 0):
		return o, errors.New("--repeat and --timeout must be positive")
	case command == "approve" && (o.fingerprint == "" || strings.TrimSpace(o.reason) == ""):
		return o, errors.New("approval needs --fingerprint, from the report you reviewed, and --reason")
	case command == "approve" && len(o.names) != 1:
		return o, errors.New("approve takes one scenario at a time")
	case command == "validate" && len(o.names) > 0:
		return o, errors.New("validate checks a whole suite")
	case command == "diff" && len(o.names) != 1 && len(o.names) != 3:
		return o, fmt.Errorf("diff takes a scenario and, optionally, two baseline numbers; %w", errUsage)
	}
	return o, nil
}

// load reads the suite and picks the scenarios named, or all of them.
func (o options) load(names []string) ([]scenario, error) {
	s, err := loadSuite(o.suite)
	if err != nil || len(names) == 0 {
		return s.Scenarios, err
	}
	var picked []scenario
	for _, name := range names {
		i := slices.IndexFunc(s.Scenarios, func(sc scenario) bool { return sc.Name == name })
		if i < 0 {
			return nil, fmt.Errorf("%s has no scenario %q", o.suite, name)
		}
		picked = append(picked, s.Scenarios[i])
	}
	return picked, nil
}

func validate(_ context.Context, o options, out io.Writer) (int, error) {
	scenarios, err := o.load(nil)
	if err != nil {
		return 2, err
	}
	repository, err := digestTree(filepath.Join(o.suite, "repo"))
	if err != nil {
		return 2, err
	}
	status := 0
	for _, sc := range scenarios {
		b := sc.current()
		if b == nil {
			fmt.Fprintf(out, "%s: %d steps, no approved baseline\n", sc.Name, len(sc.Steps))
			status = 1
			continue
		}
		planned := make([]call, len(sc.Steps))
		for i, st := range sc.Steps {
			planned[i] = call{Step: st.Name, Tool: st.Tool, Arguments: st.Arguments}
		}
		_, changed := compareCalls(b.Calls, planned)
		if b.Repository != repository {
			changed = &mismatch{Kind: "repository", Expected: b.Repository, Actual: repository}
		}
		if changed != nil {
			fmt.Fprintf(out, "%s: differs from %s: %s, %s: expected %s, actual %s\n",
				sc.Name, baselineFile(b.Number), changed.place(), changed.Kind, changed.Expected, changed.Actual)
			status = 1
			continue
		}
		fmt.Fprintf(out, "%s: %d steps, %s approved as %s\n", sc.Name, len(sc.Steps), baselineFile(b.Number), b.Fingerprint)
	}
	return status, nil
}

func replaySuite(ctx context.Context, o options, out io.Writer) (int, error) {
	r, _, err := o.replay(ctx)
	if err != nil && len(r.Scenarios) == 0 {
		return 2, err
	}
	if o.json {
		fmt.Fprintln(out, string(encodeJSON(r, "  ")))
	} else {
		r.write(out, o.answers)
		for _, s := range r.Scenarios {
			if s.Status == statusUnapproved {
				fmt.Fprintf(out, "\nTo approve %s after reading its answers, run `mcpreplay approve` with the same setup and server, --reason and\n--fingerprint %s\n", s.Name, s.Fingerprint)
			}
		}
	}
	if err != nil {
		return 2, err
	}
	status := 0
	for _, s := range r.Scenarios {
		switch s.Status {
		case statusError:
			return 2, nil
		case statusFail, statusUnapproved:
			status = 1
		}
	}
	return status, nil
}

// replay runs the chosen scenarios and also returns the last recording of each.
func (o options) replay(ctx context.Context) (r report, last []recording, err error) {
	scenarios, err := o.load(o.names)
	if err != nil {
		return r, nil, err
	}
	start := time.Now()
	w, err := newWorkspace(ctx, o.suite, o.setups, o.env)
	if err != nil {
		return r, nil, err
	}
	defer func() { err = cmp.Or(err, w.close()) }()
	r = report{Schema: "mcpreplay.report/1", Suite: filepath.Base(filepath.Clean(o.suite)), Repository: w.repository, SetupMS: milliseconds(time.Since(start))}
	for _, sc := range scenarios {
		s, rec := o.replayScenario(ctx, w, sc)
		if s.Status == statusPass {
			r.Passed++
		}
		r.Scenarios, last = append(r.Scenarios, s), append(last, rec)
		if ctx.Err() != nil {
			return r, last, ctx.Err()
		}
	}
	return r, last, nil
}

func (o options) replayScenario(ctx context.Context, w *workspace, sc scenario) (scenarioReport, recording) {
	s := scenarioReport{Name: sc.Name, Objective: sc.Objective, Status: statusPass, ReplayMS: []float64{}, CallsMS: []float64{}, Mismatches: []mismatch{}}
	for _, st := range sc.Steps {
		s.wanted = append(s.wanted, strings.Join(append([]string{st.Outcome}, st.Mentions...), "; "))
	}
	approved := sc.current()
	if approved != nil {
		s.Baseline, s.Approved, s.expected = approved.Number, approved.Fingerprint, approved.Calls
	}
	var first recording
	var fromBaseline []mismatch
	for n := range o.repeat {
		rec, broken, err := w.replay(ctx, sc, o.server, o.timeout)
		if err != nil {
			s.Status, s.Error = statusError, fmt.Sprintf("replay %d: %v", n+1, err)
			return s, rec
		}
		s.Replays++
		s.ToolCalls += len(rec.Calls)
		s.ModelCalls += rec.ModelCalls
		s.ReplayMS = append(s.ReplayMS, milliseconds(rec.Duration))
		s.CallsMS = append(s.CallsMS, milliseconds(rec.CallTime))
		if n == 0 {
			first, s.blocking = rec, broken
			s.Server, s.Fingerprint, s.actual = rec.Server, rec.Fingerprint, rec.Calls
			if approved != nil {
				fromBaseline = compareRecorded(approved.Repository, approved.Calls, w.repository, rec.Calls)
			}
			continue
		}
		// A model call leaves no trace in the answers, so the fingerprint alone would miss it.
		if rec.ModelCalls > 0 && first.ModelCalls == 0 {
			i := slices.IndexFunc(broken, func(m mismatch) bool { return m.Kind == kindModelCall })
			s.blocking = append(s.blocking, broken[i])
			break
		}
		if rec.Fingerprint != first.Fingerprint {
			for _, m := range compareRecorded(w.repository, first.Calls, w.repository, rec.Calls) {
				m.Kind = "unstable " + m.Kind
				m.Hint = fmt.Sprintf("replay %d answers differently than replay 1: find the cause, or add the place to the step's ignore list", n+1)
				s.blocking = append(s.blocking, m)
			}
			break
		}
	}
	s.Mismatches = append(append(s.Mismatches, s.blocking...), fromBaseline...)
	slices.SortStableFunc(s.Mismatches, func(a, b mismatch) int {
		switch {
		case a.Step != b.Step:
			return a.Step - b.Step
		case a.call && !b.call:
			return -1
		case b.call && !a.call:
			return 1
		}
		return 0
	})
	switch {
	case len(s.Mismatches) > 0:
		s.Status = statusFail
	case approved == nil:
		s.Status = statusUnapproved
	}
	return s, first
}

func approve(ctx context.Context, o options, out io.Writer) (int, error) {
	scenarios, err := o.load(o.names)
	if err != nil {
		return 2, err
	}
	sc := scenarios[0]
	previous := sc.current()
	r, last, err := o.replay(ctx)
	if err != nil {
		return 2, err
	}
	s, rec := r.Scenarios[0], last[0]
	if s.Status == statusError {
		return 2, errors.New(s.Error)
	}
	if s.Fingerprint != o.fingerprint {
		return 1, refuse(out, "the replay gives %s, not the fingerprint you reviewed (%s); run it again and read the report", s.Fingerprint, printable(o.fingerprint))
	}
	if previous != nil && previous.Fingerprint == s.Fingerprint {
		return 1, refuse(out, "%s already approves this behaviour", baselineFile(previous.Number))
	}
	if len(s.blocking) > 0 {
		m := s.blocking[0]
		return 1, refuse(out, "%s, %s: expected %s, actual %s; %s", m.place(), m.Kind, m.Expected, m.Actual, m.Hint)
	}
	if err := checkPrivate(rec.Calls); err != nil {
		return 1, refuse(out, "%v", err)
	}
	b := baseline{Schema: fmt.Sprint(baselineKind, version), Scenario: sc.Name, Number: len(sc.Baselines) + 1, Reason: strings.TrimSpace(o.reason),
		Server: rec.Server, Repository: r.Repository, Fingerprint: rec.Fingerprint, Calls: rec.Calls}
	if previous != nil {
		b.Previous = previous.Fingerprint
	}
	path, err := writeBaseline(o.suite, b)
	if err != nil {
		return 2, err
	}
	fmt.Fprintf(out, "Approved %s as %s\n%s\n", sc.Name, filepath.ToSlash(path), b.Fingerprint)
	if previous != nil {
		fmt.Fprintf(out, "\nWhat changed since %s:\n\n", baselineFile(previous.Number))
		writeMismatches(printer(out), compareRecorded(previous.Repository, previous.Calls, b.Repository, b.Calls))
	}
	return 0, nil
}

func printer(out io.Writer) func(string, ...any) {
	return func(format string, a ...any) { fmt.Fprintf(out, format+"\n", a...) }
}

func refuse(out io.Writer, format string, a ...any) error {
	fmt.Fprintf(out, "Not approved: "+format+"\n", a...)
	return nil
}

// writeBaseline adds a file and never replaces one.
func writeBaseline(suite string, b baseline) (string, error) {
	dir := filepath.Join(suite, "baselines", b.Scenario)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return "", err
	}
	path := filepath.Join(dir, baselineFile(b.Number))
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return "", err
	}
	_, err = f.Write(append(encodeJSON(b, "  "), '\n'))
	if err = errors.Join(err, f.Close()); err == nil {
		_, err = loadBaselines(dir, b.Scenario)
	}
	if err != nil {
		return "", errors.Join(err, os.Remove(path))
	}
	return path, nil
}

func diffBaselines(_ context.Context, o options, out io.Writer) (int, error) {
	scenarios, err := o.load(o.names[:1])
	if err != nil {
		return 2, err
	}
	all := scenarios[0].Baselines
	older, newer := len(all)-1, len(all)
	if len(o.names) == 3 {
		var errs [2]error
		older, errs[0] = strconv.Atoi(o.names[1])
		newer, errs[1] = strconv.Atoi(o.names[2])
		if err := errors.Join(errs[:]...); err != nil {
			return 2, err
		}
	}
	if older < 1 || newer < 1 || older > len(all) || newer > len(all) {
		return 2, fmt.Errorf("%s has %d approved baselines; diff needs two of them", o.names[0], len(all))
	}
	a, b := all[older-1], all[newer-1]
	p := printer(out)
	p("# %s: %s to %s\n", o.names[0], baselineFile(older), baselineFile(newer))
	p("Reason for %s: %s\n", baselineFile(newer), plain(b.Reason))
	differences := compareRecorded(a.Repository, a.Calls, b.Repository, b.Calls)
	if len(differences) == 0 {
		p("No differences.")
		return 0, nil
	}
	writeMismatches(p, differences)
	return 0, nil
}
