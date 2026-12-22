package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func composition(t *testing.T, data string, args ...string) (string, int) {
	t.Helper()
	python, err := exec.LookPath("python")
	if err != nil {
		python = "python3"
	}
	cmd := exec.Command(python, append([]string{"-B", "composition.py"}, args...)...)
	cmd.Stdin = strings.NewReader(data)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		if cmd.ProcessState == nil {
			t.Fatal(err)
		}
		return stderr.String(), cmd.ProcessState.ExitCode()
	}
	return stdout.String(), 0
}

func TestCompositionReplaysIsolatedAndCombinedChanges(t *testing.T) {
	t.Setenv("GIT_DIR", filepath.Join(t.TempDir(), "unrelated.git"))
	t.Setenv("GIT_WORK_TREE", t.TempDir())
	out, code := composition(t, "", "replay")
	var report map[string][]string
	if code != 0 || json.Unmarshal([]byte(out), &report) != nil || len(report) != 4 {
		t.Fatalf("replay %d: %s", code, out)
	}
	for name, want := range map[string]string{"incompatible": "failed", "compatible": "passed", "independent": "passed", "overlap": "conflict"} {
		if got := strings.Join(report[name], ","); got != "passed,passed,"+want {
			t.Errorf("%s: %s", name, got)
		}
	}
}

func TestCompositionKeepsAllTrialsAndRequiresCompleteEvidence(t *testing.T) {
	manifest := filepath.Join(t.TempDir(), "trial plan.json")
	if err := os.WriteFile(manifest, []byte(`{"revision":"r1","cases":["one","two","three","four","five","six"],"repetitions":3}`), 0600); err != nil {
		t.Fatal(err)
	}
	names := []string{"six", "five", "four", "three", "two", "one"}
	var rows []string
	for _, c := range names {
		for rep := 3; rep > 0; rep-- {
			for _, arm := range []string{"C", "A", "B"} {
				outcome := "passed"
				if arm == "B" {
					outcome = "failed"
				}
				rows = append(rows, fmt.Sprintf(`{"revision":"r1","case":"%s","repetition":%d,"arm":"%s","outcome":"%s"}`, c, rep, arm, outcome))
			}
		}
	}
	check := func(data, decision string, b, unknown, c int) string {
		t.Helper()
		out, code := composition(t, data, "score", manifest)
		var s struct {
			Decision  string
			Scheduled int
			Passed    map[string]int
			Unknown   map[string]int
			Interval  []float64
		}
		if code != 0 || json.Unmarshal([]byte(out), &s) != nil || s.Decision != decision || s.Scheduled != 18 || s.Passed["C"] != c || s.Passed["B"] != b || s.Unknown["B"] != unknown {
			t.Fatalf("score %d: %s", code, out)
		}
		if (decision == "inconclusive" || decision == "stop") && s.Interval != nil {
			t.Errorf("interval without evidence: %s", out)
		}
		if decision == "signal" && fmt.Sprint(s.Interval) != "[1 1]" {
			t.Errorf("wrong interval: %s", out)
		}
		return out
	}
	full := strings.Join(rows, "\n")
	check(full, "signal", 0, 0, 18)
	check(strings.ReplaceAll(full, "failed", "passed"), "hold", 18, 0, 18)
	check(strings.Replace(full, "passed", "timeout", 1), "hold", 0, 0, 17)
	check(strings.ReplaceAll(full, "failed", "denied"), "signal", 0, 0, 18)
	check(strings.ReplaceAll(full, "failed", "unsafe"), "stop", 0, 0, 18)
	check(strings.Join(rows[:53], "\n"), "inconclusive", 0, 1, 18)
	check(strings.ReplaceAll(strings.Join(rows[:53], "\n"), "failed", "passed"), "inconclusive", 17, 1, 18)
	check("", "inconclusive", 0, 18, 0)
	check(strings.Join(rows[1:], "\n"), "inconclusive", 0, 0, 17)
	check(strings.Join(slices.Delete(slices.Clone(rows), 1, 2), "\n"), "inconclusive", 0, 0, 18)
	// Six wins in two cases exclude zero only if repetitions are incorrectly sampled apart.
	clustered := strings.Replace(full, "failed", "passed", 12)
	report := check(clustered, "hold", 12, 0, 18)
	var bounds struct{ Interval []float64 }
	if json.Unmarshal([]byte(report), &bounds) != nil || len(bounds.Interval) != 2 || bounds.Interval[0] != 0 {
		t.Fatalf("case-level interval: %s", report)
	}
	reversed := strings.Split(clustered, "\n")
	slices.Reverse(reversed)
	if report != check(strings.Join(reversed, "\n"), "hold", 12, 0, 18) {
		t.Fatal("row order changed the report")
	}
	for _, bad := range []string{
		rows[0] + "\n" + full, strings.Replace(full, "r1", "r2", 1),
		strings.Replace(full, "six", "seven", 1),
		strings.Replace(full, `"arm":"C"`, `"arm":"D"`, 1),
		strings.Replace(full, `"repetition":3`, `"repetition":4`, 1),
		strings.Replace(full, `"repetition":3`, `"repetition":true`, 1),
		strings.Replace(full, `"arm":"C"`, `"arm":"B","arm":"C"`, 1),
		strings.Replace(full, "passed", "unproved", 1), "{}", "{",
	} {
		if out, status := composition(t, bad, "score", manifest); status != 2 || !strings.Contains(out, "error:") {
			t.Fatalf("malformed evidence: %d %s", status, out)
		}
	}
	for _, size := range [][2]int{{5, 3}, {6, 2}} {
		cases, reps := size[0], size[1]
		ids, err := json.Marshal(names[:cases])
		if err != nil {
			t.Fatal(err)
		}
		plan := fmt.Sprintf(`{"revision":"r1","cases":%s,"repetitions":%d}`, ids, reps)
		if err := os.WriteFile(manifest, []byte(plan), 0600); err != nil {
			t.Fatal(err)
		}
		var subset []string
		for i := 0; i < cases; i++ {
			subset = append(subset, rows[9*i+3*(3-reps):9*(i+1)]...)
		}
		result, code := composition(t, strings.Join(subset, "\n"), "score", manifest)
		var s struct {
			Decision  string
			Unknown   map[string]int
			Scheduled int
		}
		if code != 0 || json.Unmarshal([]byte(result), &s) != nil || s.Decision != "inconclusive" || s.Scheduled != cases*reps || s.Unknown["A"]+s.Unknown["B"]+s.Unknown["C"] != 0 {
			t.Fatalf("below minimum %v: %s", size, result)
		}
	}
}

func TestCompositionManifestBounds(t *testing.T) {
	manifest := filepath.Join(t.TempDir(), "manifest.json")
	for _, plan := range []string{
		`{"revision":"r1","cases":["x","x"],"repetitions":1}`,
		`{"revision":"r1","cases":[],"repetitions":1}`,
		`{"revision":"r1","cases":["x"],"repetitions":0}`,
		`{"revision":"r1","cases":["x"],"repetitions":true}`,
	} {
		if err := os.WriteFile(manifest, []byte(plan), 0600); err != nil {
			t.Fatal(err)
		}
		if _, status := composition(t, "", "score", manifest); status != 2 {
			t.Fatalf("accepted %s", plan)
		}
	}
	if err := os.WriteFile(manifest, []byte(`{"revision":"r1","cases":["x"],"repetitions":1}`), 0600); err != nil {
		t.Fatal(err)
	}
	var rows []string
	for _, arm := range []string{"A", "B", "C"} {
		rows = append(rows, fmt.Sprintf(`{"revision":"r1","case":"x","repetition":1,"arm":"%s","outcome":"passed"}`, arm))
	}
	out, status := composition(t, strings.Join(rows, "\n"), "score", manifest)
	if status != 0 || !strings.Contains(out, `"inconclusive"`) {
		t.Fatalf("small comparison: %d %s", status, out)
	}
}
