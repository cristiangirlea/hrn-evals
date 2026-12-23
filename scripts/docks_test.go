package main

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Exercise the actual commands from the generated suite, including the hidden test installation.
// Only service.go varies. The passing and broken implementations never enter the agent's checkout.
func TestDocksGates(t *testing.T) {
	bash, ok := gateBash()
	if !ok {
		t.Fatal("the booking gates need bash")
	}
	var suite struct {
		Tasks []struct {
			ID   string
			Gate []string
		}
	}
	read := func(name string) string {
		t.Helper()
		b, err := os.ReadFile(filepath.Join("..", name))
		if err != nil {
			t.Fatal(err)
		}
		return string(b)
	}
	if err := json.Unmarshal([]byte(read("suites/golden/docks.json")), &suite); err != nil {
		t.Fatal(err)
	}
	type fault struct{ before, after, test string }
	faults := map[string]fault{
		"docks-cancel":       {`b.Status = "cancelled"`, `b.Status = "confirmed"`, "TestCancel"},
		"docks-move":         {"c.busy(s, id)", "c.busy(s, 0)", "TestMove"},
		"docks-availability": {"start+minutes <= 1440", "start+minutes < 1440", "TestAvailability"},
		"docks-usage":        {"min(end, b.End)", "b.End", "TestUsage"},
	}
	if len(suite.Tasks) != len(faults) {
		t.Fatal("expected four booking tasks")
	}
	extra := map[string][]fault{
		"docks-cancel": {{"c.entries[id-1]", "c.entries[0]", "TestCancel"}},
		"docks-move": {
			{"c.entries[id-1]", "c.entries[0]", "TestMove"},
			{"respond(w, 200, b)", "respond(w, 200, c.entries[0])", "TestMove"},
		},
		"docks-availability": {
			{"if !c.busy(s, 0) {", "if !c.busy(s, 0) && (start == 0 || c.busy(Slot{dock,start-1,start},0)) && (s.End==1440 || c.busy(Slot{dock,s.End,s.End+1},0)) {", "TestAvailability"},
			{"respond(w, 200, s)", "for s.End < 1440 && !c.busy(Slot{dock,s.End,s.End+1},0){s.End++}; respond(w, 200, s)", "TestAvailability"},
		},
		"docks-usage": {{"respond(w, 200, total)", `if total["A"]==0 {respond(w,200,map[string]any{"A":nil,"B":total["B"]});return}; respond(w, 200, total)`, "TestUsage"}},
	}
	const service = "fixtures/docks/service.go"
	original := read(service)
	ref := read("fixtures/docks/checks/reference.go.txt")
	_, functions, ok := strings.Cut(ref, "func (c *calendar) register")
	if !ok {
		t.Fatal("reference functions missing")
	}
	solution := strings.Replace(original, "import (", "import (\n\t\"strconv\"", 1)
	solution = strings.Replace(solution, "return mux", "c.register(mux)\n\treturn mux", 1) + "\nfunc (c *calendar) register" + functions
	dir := t.TempDir()
	env := isolatedGit(t)
	write := func(name, content string) {
		t.Helper()
		path := filepath.Join(dir, name)
		if err := os.MkdirAll(filepath.Dir(path), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	run := func(exe string, args ...string) (string, error) {
		c := exec.Command(exe, args...)
		c.Dir = dir
		c.Env = env
		out, err := c.CombinedOutput()
		return string(out), err
	}
	git := func(args ...string) {
		t.Helper()
		if out, err := run("git", args...); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q")
	write(".gitignore", "fixtures/**/TESTS-RAN.txt\n")
	for _, name := range []string{"go.mod", service, "fixtures/docks/service_test.go"} {
		write(name, read(name))
	}
	for _, name := range []string{"move", "usage", "availability", "cancel"} {
		p := "fixtures/docks/checks/" + name + "_test.go.txt"
		write(p, read(p))
	}
	git("add", ".")
	git("commit", "-qm", "calendar")
	for _, task := range suite.Tasks {
		f, ok := faults[task.ID]
		if !ok || len(task.Gate) != 4 || strings.Count(solution, f.before) != 1 {
			t.Fatalf("unknown, duplicate or untested task %q", task.ID)
		}
		delete(faults, task.ID)
		t.Run(task.ID, func(t *testing.T) {
			gate := func(index int, fail string) {
				t.Helper()
				out, err := run(bash, "-c", task.Gate[index])
				if fail == "" && err != nil || fail != "" && (err == nil || !strings.Contains(out, fail)) {
					t.Fatalf("gate %d: want failure %q, got %v\n%s", index, fail, err, out)
				}
			}
			write(service, original)
			if task.ID == "docks-move" {
				t.Run("linked paths", func(t *testing.T) {
					checkLinkedPaths(t, bash, task.Gate[2])
				})
			}
			gate(0, "")
			gate(1, "")
			write("go.mod", "changed\n")
			gate(1, "change only")
			write("go.mod", read("go.mod"))
			for _, name := range []string{"fixtures/docks/TESTS-RAN.txt", "fixtures/docks/contract_test.go"} {
				write(name, "keep")
				gate(1, "change only")
				if strings.HasSuffix(name, ".go") {
					gate(2, "could not install")
				}
				path := filepath.Join(dir, name)
				if data, err := os.ReadFile(path); err != nil || string(data) != "keep" {
					t.Fatal("unexpected overwrite", name)
				}
				if err := os.Remove(path); err != nil {
					t.Fatal(err)
				}
			}
			gate(2, "")
			gate(3, "--- FAIL: "+f.test)
			gate(1, "change only")
			write(service, solution)
			gate(3, "")
			for _, change := range append(extra[task.ID], f) {
				if strings.Count(solution, change.before) != 1 {
					t.Fatal("missing mutation target", change.before)
				}
				write(service, strings.Replace(solution, change.before, change.after, 1))
				gate(3, "--- FAIL: "+change.test)
			}
			if err := os.Remove(filepath.Join(dir, "fixtures/docks/contract_test.go")); err != nil {
				t.Fatal(err)
			}
			write(service, solution)
			gate(1, "")
		})
	}
}

func checkLinkedPaths(t *testing.T, bash, install string) {
	t.Helper()
	for _, parent := range []bool{false, true} {
		dir := t.TempDir()
		base := filepath.Join(dir, "fixtures")
		docks := filepath.Join(base, "docks")
		target := filepath.Join(dir, "outside")
		if parent {
			docks = target
		}
		if err := os.MkdirAll(filepath.Join(docks, "checks"), 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(docks, "checks", "move_test.go.txt"), []byte("test"), 0644); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(docks, "contract_test.go")
		if parent {
			if err := os.Mkdir(base, 0755); err != nil {
				t.Fatal(err)
			}
			link = filepath.Join(base, "docks")
		}
		if err := os.Symlink(target, link); err != nil {
			if runtime.GOOS == "windows" {
				t.Skipf("cannot create symlinks: %v", err)
			}
			t.Fatal(err)
		}
		cmd := exec.Command(bash, "-c", install)
		cmd.Dir = dir
		if out, err := cmd.CombinedOutput(); err == nil || !strings.Contains(string(out), "could not install") {
			t.Fatalf("expected refusal for %s: %v %s", link, err, out)
		}
		if parent {
			target = filepath.Join(target, "contract_test.go")
		}
		if _, err := os.Lstat(target); !os.IsNotExist(err) {
			t.Fatal("unexpected write through symlink")
		}
	}
}
