package setup

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// repo makes a temporary repository holding the given files (path → content). The
// directory is always called "repo", so that a project name derived from it is always
// repo-3fa9 and the tests can spell out what init writes.
func repo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "repo")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range files {
		write(t, dir, name, content, 0o644)
	}
	return dir
}

// write puts one file into a test directory, creating the directories on the way.
func write(t *testing.T, dir, name, content string, mode fs.FileMode) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
}

// link makes a symbolic link in a test directory. Windows lets only some users make one
// (an administrator, or anyone once Developer Mode is on); for the others the test is
// skipped, since what it is about cannot be set up there.
func link(t *testing.T, dir, target, name string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, p); err != nil {
		if runtime.GOOS == "windows" && errors.Is(err, errNoLinkPrivilege) {
			t.Skipf("symbolic links need a privilege this user does not hold: %v", err)
		}
		t.Fatal(err)
	}
}

// setHome makes dir the home directory for the length of a test, or leaves none when it
// is empty. os.UserHomeDir reads HOME, but USERPROFILE on Windows, so both are set.
func setHome(t *testing.T, dir string) {
	t.Helper()
	t.Setenv("HOME", dir)
	t.Setenv("USERPROFILE", dir)
}

// permIs reports whether a file or directory has the permission bits perm. Windows keeps
// no such bits: it reports 0666 for a file that may be written, 0444 for one with the
// read-only attribute, and 0777 for every directory. There only the owner's write bit,
// which stands for the read-only attribute, can be compared.
func permIs(info fs.FileInfo, perm fs.FileMode) bool {
	if runtime.GOOS == "windows" {
		return info.Mode().Perm()&0o200 == perm&0o200
	}
	return info.Mode().Perm() == perm
}

// changed lists the files and links that differ between two trees of one directory:
// created, rewritten or gone. Directories are left out; sameTree is the check for those.
func changed(before, after map[string]string) []string {
	var names []string
	for name, content := range after {
		if old, ok := before[name]; !strings.HasSuffix(name, "/") && (!ok || old != content) {
			names = append(names, name)
		}
	}
	for name := range before {
		if _, ok := after[name]; !ok && !strings.HasSuffix(name, "/") {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	return names
}

// sameList fails unless got holds exactly the strings of want, in any order.
func sameList(t *testing.T, what string, got, want []string) {
	t.Helper()
	g, w := append([]string{}, got...), append([]string{}, want...)
	sort.Strings(g)
	sort.Strings(w)
	if strings.Join(g, "\n") != strings.Join(w, "\n") {
		t.Errorf("%s:\n  %s\nwant:\n  %s", what, strings.Join(g, "\n  "), strings.Join(w, "\n  "))
	}
}

// strs reads a list of strings out of a decoded document.
func strs(t *testing.T, v any, path ...any) []string {
	t.Helper()
	list, ok := dig(t, v, path...).([]any)
	if !ok {
		t.Fatalf("no list at %v", path)
	}
	var out []string
	for _, item := range list {
		s, ok := item.(string)
		if !ok {
			t.Fatalf("list at %v holds %v, which is not a string", path, item)
		}
		out = append(out, s)
	}
	return out
}

// tree reads a directory into a map: every file with its bytes, every directory with a
// trailing slash and no content. Directories are in it so that a leftover empty
// directory counts as a difference.
func tree(t *testing.T, dir string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil || rel == "." {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			out[rel+"/"] = ""
			return nil
		}
		if d.Type()&fs.ModeSymlink != 0 {
			target, err := os.Readlink(p)
			out[rel] = "-> " + target
			return err
		}
		b, err := os.ReadFile(p)
		out[rel] = string(b)
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return out
}

// sameTree fails when two trees differ in any path or byte.
func sameTree(t *testing.T, what string, got, want map[string]string) {
	t.Helper()
	var names []string
	for name := range got {
		names = append(names, name)
	}
	for name := range want {
		if _, ok := got[name]; !ok {
			names = append(names, name)
		}
	}
	sort.Strings(names)
	for _, name := range names {
		g, inGot := got[name]
		w, inWant := want[name]
		switch {
		case !inGot:
			t.Errorf("%s: %s is missing", what, name)
		case !inWant:
			t.Errorf("%s: %s should not be there", what, name)
		case g != w:
			t.Errorf("%s: %s differs\n--- got\n%q\n--- want\n%q", what, name, g, w)
		}
	}
}

// ruleCode is a Codex rule file without its comment lines: what Codex acts on.
func ruleCode(text string) string {
	var b strings.Builder
	for _, line := range strings.SplitAfter(text, "\n") {
		if !strings.HasPrefix(line, "#") {
			b.WriteString(line)
		}
	}
	return b.String()
}

// suffix is a random source that makes every derived project name end in -3fa9.
func suffix() io.Reader { return bytes.NewReader([]byte{0x3f, 0xa9}) }

func install(t *testing.T, opts Options) api.InitResult {
	t.Helper()
	if opts.Rand == nil {
		opts.Rand = suffix()
	}
	res, err := Install(opts)
	if err != nil {
		t.Fatalf("Install: %v", err)
	}
	return res
}

func remove(t *testing.T, opts Options) api.InitResult {
	t.Helper()
	res, err := Remove(opts)
	if err != nil {
		t.Fatalf("Remove: %v", err)
	}
	// The rules file stays, since it holds a repository's own choices (TestInstall). Where
	// it is as init wrote it, it is taken away here, so that a test can compare with before.
	_, err = os.Stat(filepath.Join(opts.Root, brand.ProjectFile()))
	if p := filepath.Join(opts.Root, brand.RulesFile()); os.IsNotExist(err) || len(opts.Harnesses) == 0 {
		if b, err := os.ReadFile(p); err == nil && string(b) == RulesFileText() {
			if err := os.Remove(p); err != nil {
				t.Fatal(err)
			}
		}
	}
	return res
}

// actions maps each reported path to what happened to it.
func actions(res api.InitResult) map[string]string {
	out := map[string]string{}
	for _, a := range res.Actions {
		out[a.Path] = a.Action
	}
	return out
}

func action(t *testing.T, res api.InitResult, path string) api.InitAction {
	t.Helper()
	for _, a := range res.Actions {
		if a.Path == path {
			return a
		}
	}
	t.Fatalf("no action reported for %s; got %+v", path, res.Actions)
	return api.InitAction{}
}

// wantActions fails unless the result reports exactly these paths, in this order, with
// these actions ("path=action").
func wantActions(t *testing.T, res api.InitResult, want ...string) {
	t.Helper()
	var got []string
	for _, a := range res.Actions {
		got = append(got, a.Path+"="+a.Action)
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("actions:\n%s\nwant:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}
}

// apiError fails unless err is an *api.Error of the given class with at least one hint,
// which is what every failure that reaches a user has to be.
func apiError(t *testing.T, err error, code api.Code) *api.Error {
	t.Helper()
	var e *api.Error
	if !errors.As(err, &e) {
		t.Fatalf("error is %T (%v), want *api.Error", err, err)
	}
	if e.Code != code {
		t.Errorf("error class %q, want %q: %s", e.Code, code, e.Message)
	}
	if len(e.Hints) == 0 {
		t.Errorf("error has no hint: %s", e.Message)
	}
	return e
}

func readFile(t *testing.T, dir, name string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(name)))
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

// decode parses JSON the ordinary way, for checking what a document means.
func decode(t *testing.T, src string) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal([]byte(src), &v); err != nil {
		t.Fatalf("not valid JSON: %v\n%s", err, src)
	}
	return v
}

// dig follows keys and list indexes into a decoded document.
func dig(t *testing.T, v any, path ...any) any {
	t.Helper()
	for _, step := range path {
		switch s := step.(type) {
		case string:
			m, ok := v.(map[string]any)
			if !ok {
				t.Fatalf("dig %v: not an object at %v", path, step)
			}
			v = m[s]
		case int:
			l, ok := v.([]any)
			if !ok || s >= len(l) {
				t.Fatalf("dig %v: no element %v", path, step)
			}
			v = l[s]
		}
	}
	return v
}

// topKeys returns the keys of a document's top-level object in source order.
func topKeys(t *testing.T, src string) []string {
	t.Helper()
	root, err := parseJSON([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	var keys []string
	for _, k := range root.keys {
		keys = append(keys, k.name)
	}
	return keys
}
