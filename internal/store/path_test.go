package store

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"
)

// DESIGN section 2: one SQLite file per project, in a directory of its own:
// <data dir>/<project>/bycatch.db. Path is the one definition of it.
func TestPath(t *testing.T) {
	data := filepath.Join(t.TempDir(), "Application Support", "bycatch")
	for project, want := range map[string]string{
		"myrepo-3fa9":           filepath.Join(data, "myrepo-3fa9", "bycatch.db"),
		"a":                     filepath.Join(data, "a", "bycatch.db"),
		"my.repo_2":             filepath.Join(data, "my.repo_2", "bycatch.db"),
		"bycatch":               filepath.Join(data, "bycatch", "bycatch.db"),
		"x.db":                  filepath.Join(data, "x.db", "bycatch.db"),
		strings.Repeat("x", 64): filepath.Join(data, strings.Repeat("x", 64), "bycatch.db"),
		"0":                     filepath.Join(data, "0", "bycatch.db"),
		"a..b":                  filepath.Join(data, "a..b", "bycatch.db"),
	} {
		got := Path(data, project)
		if got != want {
			t.Errorf("Path(%q) = %q, want %q", project, got, want)
		}
		// The store's directory is the project's alone, directly under the data
		// directory: that is what a sandbox is given.
		if dir := filepath.Dir(got); filepath.Dir(dir) != data || filepath.Base(dir) != project {
			t.Errorf("Path(%q) is not in a directory of the project's own under the data directory: %q", project, got)
		}
	}
	// Two projects never share a directory.
	if filepath.Dir(Path(data, "one")) == filepath.Dir(Path(data, "two")) {
		t.Error("two projects share a directory")
	}
}

// No path is built from a name that is not a project name: Path panics rather than
// return one that could lie outside the data directory.
func TestPathRefusesWhatIsNotAProjectName(t *testing.T) {
	data := t.TempDir()
	for _, name := range []string{"", ".", "..", "../escape", "a/b", "a\\b", "/abs", "MyRepo", "-lead", ".hidden", "_x",
		"has space", "x\n", "x\x00", "naïve", strings.Repeat("x", 65), "a/../../b", "~", "c:"} {
		func() {
			defer func() {
				if r := recover(); r == nil {
					t.Errorf("Path(%q) returned a path", name)
				} else if msg, _ := r.(string); !strings.Contains(msg, "ValidProject") {
					t.Errorf("Path(%q) panicked with %v, want a message that names ValidProject", name, r)
				}
			}()
			Path(data, name)
		}()
	}
	if entries, err := os.ReadDir(data); err != nil || len(entries) != 0 {
		t.Errorf("something was created: %v (%v)", entries, err)
	}
}

// ValidProject is the pattern of DESIGN section 2, written without the regular
// expression package: the two agree on every name tried.
func TestValidProjectIsThePatternOfTheDesign(t *testing.T) {
	pattern := regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
	names := []string{"", "a", "0", "z9", "myrepo-3fa9", "my.repo_2", "a.", "a-", "a_", ".a", "-a", "_a", "A", "aA", "a b", "a/b", "a\\b",
		"../escape", "..", ".", "a..b", "x\n", "\nx", "x\r", "x\x00", "x\x00y", "naïve", "ñ", "日本", "a\u2028", "bycatch", "bycatch.db", "con", "a:b", "a*b", "a?b", "~", "%2e%2e"}
	for n := 60; n <= 66; n++ {
		names = append(names, strings.Repeat("x", n), strings.Repeat("9", n), "a"+strings.Repeat(".", n-1))
	}
	// Every single byte, alone and after a letter.
	for b := 0; b < 256; b++ {
		names = append(names, string([]byte{byte(b)}), "a"+string([]byte{byte(b)}), string([]byte{byte(b)})+"a")
	}
	valid := 0
	for _, name := range names {
		got, want := ValidProject(name), pattern.MatchString(name)
		if got != want {
			t.Errorf("ValidProject(%q) = %v, the pattern says %v", name, got, want)
		}
		if got {
			valid++
			// A valid name is one path element, whatever the operating system.
			if name != filepath.Base(name) || strings.ContainsAny(name, `/\`) || name == "." || name == ".." {
				t.Errorf("%q is accepted and is not a single path element", name)
			}
		}
	}
	if valid < 50 || valid > len(names)-100 {
		t.Errorf("%d of %d names are valid; the table does not try both kinds", valid, len(names))
	}
}

// Both directories are created on first use, for their owner alone, and an existing
// data directory is left as it is.
func TestOpenCreatesBothDirectoriesForTheirOwner(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no permission bits to look at")
	}
	ctx := context.Background()
	data := filepath.Join(t.TempDir(), "share", "data")
	path := Path(data, "proj")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, s, insertTask, "x")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{data, filepath.Dir(path)} {
		info, err := os.Stat(dir)
		if err != nil {
			t.Fatal(err)
		}
		if perm := info.Mode().Perm(); !info.IsDir() || perm != 0o700 {
			t.Errorf("%s has mode %v, want a directory with 0700", dir, info.Mode())
		}
	}
	// Everything of the project is in its directory: the store and, while a connection
	// is open, the two files SQLite keeps beside it.
	s, err = Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	mustWrite(t, s, insertTask, "y")
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if got := strings.Join(names, " "); got != "bycatch.db bycatch.db-shm bycatch.db-wal" {
		t.Errorf("the project's directory holds %q", got)
	}
	if entries, err := os.ReadDir(data); err != nil || len(entries) != 1 {
		t.Errorf("the data directory holds %v (%v), want the one project", entries, err)
	}

	// A second project gets a directory of its own; the data directory, which exists by
	// now with whatever mode it has, is not touched.
	if err := os.Chmod(data, 0o750); err != nil {
		t.Fatal(err)
	}
	other, err := Open(ctx, Path(data, "other"))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if info, err := os.Stat(data); err != nil || info.Mode().Perm() != 0o750 {
		t.Errorf("the data directory now has mode %v (%v)", info.Mode(), err)
	}
	if info, err := os.Stat(filepath.Dir(Path(data, "other"))); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("the second project's directory has mode %v (%v)", info.Mode(), err)
	}
}

// What the layout is for: with write access to one project's directory and to nothing
// else under the data directory, that project's store works in full, and no other
// project can be created.
func TestStoreNeedsOnlyItsOwnDirectory(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs permission bits that bind the user running the test")
	}
	ctx := context.Background()
	data := filepath.Join(t.TempDir(), "data")
	path := Path(data, "proj")
	s, err := Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	mustWrite(t, s, insertTask, "before")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	// The data directory itself becomes read-only, as it is for a sandboxed command
	// that was granted the project's directory.
	if err := os.Chmod(data, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(data, 0o700) })

	s, err = Open(ctx, path)
	if err != nil {
		t.Fatalf("the store does not open with only its own directory writable: %v", err)
	}
	defer s.Close()
	mustWrite(t, s, insertTask, "after")
	if got := readInt(t, s, `SELECT count(*) FROM task`); got != 2 {
		t.Errorf("%d tasks", got)
	}
	q, err := OpenQuery(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer q.Close()
	var n int
	if err := q.Do(ctx, func(c Queryer) error {
		return c.QueryRowContext(ctx, `SELECT count(*) FROM task`).Scan(&n)
	}); err != nil || n != 2 {
		t.Errorf("the query connection reads %d tasks (%v)", n, err)
	}
	// Another project cannot be created there, and the failure says where and why.
	_, err = Open(ctx, Path(data, "other"))
	wantInternalWithHint(t, err, "cannot open the store at "+Path(data, "other"))
	if entries, _ := os.ReadDir(data); len(entries) != 1 {
		t.Errorf("the data directory holds %v", entries)
	}
}

// Nothing was released with the old layout, a file <data dir>/<project>.db, so nothing
// reads it: a file by that name is not the project's store and is left alone.
func TestTheOldLayoutIsNotUsed(t *testing.T) {
	ctx := context.Background()
	data := t.TempDir()
	old := filepath.Join(data, "proj.db")
	if err := os.WriteFile(old, []byte("not a store"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := Open(ctx, Path(data, "proj"))
	if err != nil {
		t.Fatal(err)
	}
	defer s.Close()
	mustWrite(t, s, insertTask, "x")
	if got := readInt(t, s, `SELECT count(*) FROM task`); got != 1 {
		t.Errorf("%d tasks in the new store", got)
	}
	if b, err := os.ReadFile(old); err != nil || string(b) != "not a store" {
		t.Errorf("the file of the old layout was touched: %q (%v)", b, err)
	}
	if s.Path() != Path(data, "proj") {
		t.Errorf("the store is at %q", s.Path())
	}
}

// The address SQLite gets is a file: URI whose authority is empty on every platform. A
// Windows drive path or share does not begin with a slash, and without one the drive
// letter stands where the host of the URI belongs: SQLite then refuses the address
// ("invalid uri authority") and no store on that platform can be opened. The separator
// is a parameter so that the Windows spelling is pinned on every platform.
func TestURIPath(t *testing.T) {
	for _, c := range []struct {
		name string
		abs  string
		sep  byte
		want string
	}{
		{"a Unix path is taken as it is", "/home/u/.local/share/bycatch/proj/bycatch.db", '/', "/home/u/.local/share/bycatch/proj/bycatch.db"},
		{"a backslash in a Unix name is part of the name", `/data/odd\name/bycatch.db`, '/', `/data/odd\name/bycatch.db`},
		{"a drive path gets a leading slash and forward slashes", `C:\Users\u\.local\share\bycatch\proj\bycatch.db`, '\\', "/C:/Users/u/.local/share/bycatch/proj/bycatch.db"},
		{"a share keeps both of its slashes", `\\host\share\bycatch\proj\bycatch.db`, '\\', "//host/share/bycatch/proj/bycatch.db"},
	} {
		if got := uriPath(c.abs, c.sep); got != c.want {
			t.Errorf("%s: uriPath(%q) = %q, want %q", c.name, c.abs, got, c.want)
		}
	}
}

// The whole address, for a path of this platform: no host, and the path comes back as
// one a file can be opened at.
func TestDSNHasNoAuthority(t *testing.T) {
	abs := filepath.Join(t.TempDir(), "with space", "bycatch.db")
	for readOnly, address := range map[bool]string{false: dsn(abs, File{Durable: true}), true: readOnlyDSN(abs)} {
		u, err := url.Parse(address)
		if err != nil {
			t.Fatal(err)
		}
		if u.Scheme != "file" || u.Host != "" {
			t.Errorf("read-only %v: scheme %q, host %q in %q: want file and no host", readOnly, u.Scheme, u.Host, u)
		}
		if got := uriPath(abs, filepath.Separator); u.Path != got {
			t.Errorf("read-only %v: the path of the address is %q, want %q", readOnly, u.Path, got)
		}
	}
}
