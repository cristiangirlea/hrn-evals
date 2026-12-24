package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"time"
)

const (
	repoMark     = "{repo}"
	setupTimeout = 5 * time.Minute
)

// workspace is a private copy of a suite's repo. The server only ever sees the copy, and reset puts
// it back as the setup commands left it, at the same path, before each replay.
type workspace struct {
	base       string
	repo       string
	snapshot   string
	repository string // digest of the suite's repo, before setup
	env        []string
	paths      *regexp.Regexp
}

func newWorkspace(ctx context.Context, suiteDir string, setups [][]string, extraEnv []string) (w *workspace, err error) {
	env, err := childEnv(extraEnv)
	if err != nil {
		return nil, err
	}
	// Always the same length, unlike os.MkdirTemp: an answer can depend on how long its path is.
	made := filepath.Join(os.TempDir(), "mcpreplay-"+rand.Text()[:12])
	if err := os.Mkdir(made, 0o700); err != nil {
		return nil, err
	}
	w = &workspace{base: made, env: env}
	defer func() {
		if err != nil {
			w.close()
		}
	}()
	if made, err = filepath.Abs(made); err != nil {
		return w, err
	}
	// Tools print the resolved path even when TMP is a link or a short Windows name.
	if w.base, err = filepath.EvalSymlinks(made); err != nil {
		return w, err
	}
	w.repo, w.snapshot = filepath.Join(w.base, "repo"), filepath.Join(w.base, "snapshot")
	w.paths = pathForms(w.repo, filepath.Join(made, "repo"))
	if err = copyTree(w.repo, filepath.Join(suiteDir, "repo"), false); err != nil {
		return w, err
	}
	if w.repository, err = digestTree(w.repo); err != nil {
		return w, err
	}
	for _, args := range setups {
		if err = w.setup(ctx, args); err != nil {
			return w, err
		}
	}
	err = copyTree(w.snapshot, w.repo, true)
	return w, err
}

func (w *workspace) setup(ctx context.Context, args []string) error {
	ctx, cancel := context.WithTimeout(ctx, setupTimeout)
	defer cancel()
	cmd := w.command(ctx, args)
	out := &tail{}
	cmd.Stdout, cmd.Stderr = out, out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("setup %q: %w%s", args, err, out)
	}
	return nil
}

func (w *workspace) command(ctx context.Context, args []string) *exec.Cmd {
	filled := make([]string, len(args))
	for i, a := range args {
		filled[i] = strings.ReplaceAll(a, repoMark, w.repo)
	}
	// A relative program path means the caller's directory; exec would look in cmd.Dir.
	if strings.ContainsAny(filled[0], `/`+string(filepath.Separator)) {
		if abs, err := filepath.Abs(filled[0]); err == nil {
			filled[0] = abs
		}
	}
	cmd := exec.CommandContext(ctx, filled[0], filled[1:]...)
	cmd.Dir, cmd.Env = w.repo, w.env
	cmd.WaitDelay = 2 * time.Second
	return cmd
}

func (w *workspace) reset() error {
	if err := removeAll(w.repo); err != nil {
		return err
	}
	return copyTree(w.repo, w.snapshot, true)
}

func (w *workspace) close() error { return removeAll(w.base) }

// removeAll tries again for a while: Windows can hold a stopped server's files a moment longer.
func removeAll(dir string) error {
	var err error
	for range 40 {
		if err = os.RemoveAll(dir); err == nil {
			return nil
		}
		time.Sleep(50 * time.Millisecond)
	}
	return err
}

// pathForms matches the given directories as tools write them (native, with slashes, or escaped
// inside JSON text) together with the path below them, so one spelling can replace them all.
func pathForms(roots ...string) *regexp.Regexp {
	var forms []string
	for _, r := range roots {
		for _, f := range []string{r, filepath.ToSlash(r), strings.ReplaceAll(r, `\`, `\\`)} {
			if !slices.Contains(forms, f) {
				forms = append(forms, f)
			}
		}
	}
	slices.SortFunc(forms, func(a, b string) int { return len(b) - len(a) })
	for i, f := range forms {
		forms[i] = regexp.QuoteMeta(f)
	}
	flags := ""
	if runtime.GOOS == "windows" {
		flags = "(?i)"
	}
	return regexp.MustCompile(flags + "(?:" + strings.Join(forms, "|") + `)((?:[\\/]+[^\s\\/"'<>|:*?]+)*)`)
}

var separators = regexp.MustCompile(`[\\/]+`)

// normalText is the documented normalization of every string: CRLF becomes LF, and the workspace
// path becomes {repo} with forward slashes below it.
func (w *workspace) normalText(s string) string {
	s = strings.ReplaceAll(s, "\r\n", "\n")
	return w.paths.ReplaceAllStringFunc(s, func(m string) string {
		return repoMark + separators.ReplaceAllString(w.paths.FindStringSubmatch(m)[1], "/")
	})
}

// passedEnv are the variables programs need to start. Everything else, API keys above all, stays
// behind unless --env names it.
var passedEnv = []string{
	"PATH", "PATHEXT", "HOME", "USERPROFILE", "HOMEDRIVE", "HOMEPATH", "APPDATA", "LOCALAPPDATA",
	"PROGRAMDATA", "PROGRAMFILES", "SYSTEMROOT", "SYSTEMDRIVE", "WINDIR", "COMSPEC", "TEMP", "TMP", "TMPDIR",
}

func childEnv(extra []string) ([]string, error) {
	env := []string{"TZ=UTC"}
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		if slices.Contains(passedEnv, strings.ToUpper(name)) {
			env = append(env, kv)
		}
	}
	for _, e := range extra {
		name, _, given := strings.Cut(e, "=")
		if name == "" {
			return nil, fmt.Errorf("--env %q has no name", e)
		}
		if !given {
			value, ok := os.LookupEnv(name)
			if !ok {
				return nil, fmt.Errorf("--env %s: not set here; use --env %s=value", name, name)
			}
			e = name + "=" + value
		}
		env = append(env, e)
	}
	return env, nil
}

// copyTree copies files and directories with their times. Links are copied only when links is set:
// setup may create them, but in a suite they could lead out of it.
func copyTree(dst, src string, links bool) error {
	return filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		to := filepath.Join(dst, rel)
		info, err := d.Info()
		if err != nil {
			return err
		}
		switch {
		case d.IsDir():
			return os.MkdirAll(to, 0o755)
		case info.Mode().IsRegular():
			data, err := os.ReadFile(p)
			if err != nil {
				return err
			}
			if err := os.WriteFile(to, data, info.Mode().Perm()|0o600); err != nil {
				return err
			}
			return os.Chtimes(to, info.ModTime(), info.ModTime())
		case links && info.Mode()&fs.ModeSymlink != 0:
			target, err := os.Readlink(p)
			if err != nil {
				return err
			}
			return os.Symlink(target, to)
		}
		return fmt.Errorf("%s is not a plain file or directory", p)
	})
}

func digestTree(dir string) (string, error) {
	var b bytes.Buffer
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		fmt.Fprintf(&b, "%s\x00%s\n", filepath.ToSlash(rel), digest(data))
		return err
	})
	if b.Len() == 0 && err == nil {
		err = errors.New("repo holds no files")
	}
	return digest(b.Bytes()), err
}

// tail keeps the end of a program's output for an error message.
type tail struct{ data []byte }

func (t *tail) Write(p []byte) (int, error) {
	t.data = append(t.data, p...)
	if extra := len(t.data) - 4096; extra > 0 {
		t.data = append([]byte(nil), t.data[extra:]...)
	}
	return len(p), nil
}

func (t *tail) String() string {
	var b strings.Builder
	for _, line := range strings.Split(strings.TrimSpace(string(t.data)), "\n") {
		if line != "" {
			b.WriteString("\n  " + printable(strings.TrimRight(line, "\r")))
		}
	}
	return b.String()
}
