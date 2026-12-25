package store

import (
	"context"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// Both directories are created on first use, for their owner alone, and an existing
// data directory is left as it is.
func TestOpenCreatesBothDirectoriesForTheirOwner(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no permission bits to look at")
	}
	ctx := context.Background()
	data := filepath.Join(t.TempDir(), "share", "data")
	path := pathIn(data, "proj")
	s, err := openBacklog(ctx, path)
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
	s, err = openBacklog(ctx, path)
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
	other, err := openBacklog(ctx, pathIn(data, "other"))
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	if info, err := os.Stat(data); err != nil || info.Mode().Perm() != 0o750 {
		t.Errorf("the data directory now has mode %v (%v)", info.Mode(), err)
	}
	if info, err := os.Stat(filepath.Dir(pathIn(data, "other"))); err != nil || info.Mode().Perm() != 0o700 {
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
	path := pathIn(data, "proj")
	s, err := openBacklog(ctx, path)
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

	s, err = openBacklog(ctx, path)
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
	_, err = openBacklog(ctx, pathIn(data, "other"))
	wantInternalWithHint(t, err, "cannot open the store at "+pathIn(data, "other"))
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
	s, err := openBacklog(ctx, pathIn(data, "proj"))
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
	if s.Path() != pathIn(data, "proj") {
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
