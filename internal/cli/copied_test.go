package cli

import (
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// oldBuffer puts an inbox there as a version 1 wrote it, with one item.
func oldBuffer(t *testing.T, x *testCLI) {
	t.Helper()
	schema, err := os.ReadFile(filepath.Join("..", "buffer", "testdata", "schema_1.sql"))
	if err != nil {
		t.Fatal(err)
	}
	file := sortBufferFile(x)
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", file)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(string(schema) + `
		INSERT INTO item (id, title, why, actor, session, noted_at) VALUES (1, 'Tune the cache', 'p95', 'a', 's', 1798000000);
		PRAGMA user_version = 1`); err != nil {
		t.Fatal(err)
	}
}

// Whoever has a new version for the first time hears once where the copy of the inbox is: beside the
// answer of a command, and in what a session reads at its start.
func TestACopyIsSaidOnce(t *testing.T) {
	const says = "stores the inbox in a new way; a copy from before is in "
	where := func(t *testing.T, x *testCLI, text string) {
		t.Helper()
		if strings.Count(text, says) != 1 {
			t.Fatalf("it is said %d times:\n%s", strings.Count(text, says), text)
		}
		_, at, _ := strings.Cut(text, says)
		at, _, _ = strings.Cut(at, "\n")
		if _, err := os.Stat(at); err != nil || filepath.Dir(at) != filepath.Join(filepath.Dir(sortBufferFile(x)), "copies") {
			t.Errorf("there is no copy at %q: %v", at, err)
		}
	}
	t.Run("a command", func(t *testing.T) {
		x := sortCLI(t)
		oldBuffer(t, x)
		r := x.run("sort", "--json")
		if r.Code != api.ExitOK || strings.Contains(r.Stdout, says) || !strings.Contains(r.Stdout, "Tune the cache") {
			t.Errorf("exit %d\n%s", r.Code, r.Stdout)
		}
		where(t, x, r.Stderr)
		if r := x.run("sort"); r.Stderr != "" {
			t.Errorf("said again: %s", r.Stderr)
		}
	})
	t.Run("the start of a session", func(t *testing.T) {
		x := sortCLI(t)
		oldBuffer(t, x)
		x.Stdin = `{"session_id":"0199a213-81c0","cwd":` + quote(x.Dir) + `}`
		r := x.run("hook", "session-start", "--harness", "claude-code")
		if r.Code != api.ExitOK || r.Stderr != "" {
			t.Errorf("exit %d, stderr %s", r.Code, r.Stderr)
		}
		where(t, x, r.Stdout)
	})
}
