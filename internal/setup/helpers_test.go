package setup

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/ostrenkiy/tq/internal/api"
)

// repo makes a temporary repository holding the given files (path → content).
func repo(t *testing.T, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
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
