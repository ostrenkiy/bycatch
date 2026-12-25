package store

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// lists is a file that has had three versions.
func lists(version int) File {
	return File{
		Schema: `CREATE TABLE entry (id INTEGER PRIMARY KEY, text TEXT NOT NULL)`,
		Upgrades: []string{
			`CREATE TABLE mark (entry INTEGER NOT NULL); INSERT INTO mark SELECT id FROM entry`,
			`ALTER TABLE entry ADD COLUMN day TEXT NOT NULL DEFAULT 'none'`,
		}[:version-1],
		Noun: "list", Fresh: "to start a new list",
	}
}

func openList(t *testing.T, path string, f File) *Store {
	t.Helper()
	s, err := OpenFile(context.Background(), path, f)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func layoutOf(t *testing.T, s *Store) string {
	t.Helper()
	var out string
	if err := s.Peek(context.Background(), `SELECT group_concat(sql, ';') FROM (SELECT sql FROM sqlite_master ORDER BY name)`).Scan(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

// The project's store stays at version 1, whatever its neighbour does.
func TestTheStoreHasNoUpgrades(t *testing.T) {
	if backlog.Version() != SchemaVersion || SchemaVersion != 1 {
		t.Errorf("the store has version %d and SchemaVersion %d, want 1", backlog.Version(), SchemaVersion)
	}
}

func TestAFileIsUpgradedFromEveryVersion(t *testing.T) {
	newest := lists(3)
	fresh := openList(t, filepath.Join(t.TempDir(), "list.db"), newest)
	defer fresh.Close()
	for from := 1; from <= 3; from++ {
		path := filepath.Join(t.TempDir(), "list.db")
		s := openList(t, path, lists(from))
		mustWrite(t, s, `INSERT INTO entry (id, text) VALUES (7, 'kept')`)
		s.Close()
		s = openList(t, path, newest)
		if got := readInt(t, s, `PRAGMA user_version`); got != 3 {
			t.Errorf("from version %d: version %d, want 3", from, got)
		}
		if got := readInt(t, s, `SELECT count(*) FROM entry WHERE id = 7 AND text = 'kept' AND day = 'none'`); got != 1 {
			t.Errorf("from version %d: the entry is not what it was", from)
		}
		// The step that fills a table ran once, and only where it was due.
		want := 0
		if from == 1 {
			want = 1
		}
		if got := readInt(t, s, `SELECT count(*) FROM mark`); got != want {
			t.Errorf("from version %d: %d marks, want %d", from, got, want)
		}
		if got, want := layoutOf(t, s), layoutOf(t, fresh); got != want {
			t.Errorf("from version %d the layout is\n%s\na new file has\n%s", from, got, want)
		}
		s.Close()
	}
}

// An upgrade that fails halfway leaves the file as it was, for the version that wrote it.
func TestAFailedUpgradeChangesNothing(t *testing.T) {
	path := filepath.Join(t.TempDir(), "list.db")
	s := openList(t, path, lists(1))
	mustWrite(t, s, `INSERT INTO entry (id, text) VALUES (7, 'kept')`)
	before := layoutOf(t, s)
	s.Close()

	broken := lists(3)
	broken.Upgrades[1] = `ALTER TABLE no_such_table ADD COLUMN x`
	if _, err := OpenFile(context.Background(), path, broken); err == nil || !strings.Contains(err.Error(), "upgrade the list from version 2 to 3") {
		t.Fatalf("a step that fails: %v", err)
	}
	s = openList(t, path, lists(1))
	defer s.Close()
	if got := layoutOf(t, s); got != before || readInt(t, s, `PRAGMA user_version`) != 1 || readInt(t, s, `SELECT count(*) FROM entry`) != 1 {
		t.Errorf("the file after the failed upgrade:\n%s\nwant\n%s", got, before)
	}
}

func TestManyOpenAnOldFileAtOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "list.db")
	s := openList(t, path, lists(1))
	mustWrite(t, s, `INSERT INTO entry (id, text) VALUES (7, 'kept')`)
	s.Close()
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := OpenFile(context.Background(), path, lists(3))
			if err != nil {
				t.Error(err)
				return
			}
			s.Close()
		}()
	}
	wg.Wait()
	s = openList(t, path, lists(3))
	defer s.Close()
	if got := readInt(t, s, `SELECT count(*) FROM mark`); got != 1 {
		t.Errorf("the step ran %d times, want once", got)
	}
}

// Real data is in such a file, so nobody is told to move it out of the way.
func TestAFileOfANewerVersionIsLeftAlone(t *testing.T) {
	path := filepath.Join(t.TempDir(), "list.db")
	openList(t, path, lists(3)).Close()
	_, err := OpenFile(context.Background(), path, lists(2))
	if err == nil {
		t.Fatal("a newer file was opened")
	}
	e := api.AsError(err)
	all := e.Message + "\n" + fmt.Sprint(e.Hints)
	if !strings.Contains(all, "the list has schema version 3 and this program knows version 2") || !strings.Contains(all, "leave it where it is") || strings.Contains(all, "move") {
		t.Errorf("a newer file: %s", all)
	}
}

// A file says itself which older programs may go on using it.
func TestAFileOfANewerVersionCanBeOpenToOlderPrograms(t *testing.T) {
	path := filepath.Join(t.TempDir(), "list.db")
	s := openList(t, path, lists(3))
	mustWrite(t, s, `CREATE TABLE format (readable_from INTEGER NOT NULL)`)
	mustWrite(t, s, `INSERT INTO format VALUES (2)`)
	s.Close()
	s = openList(t, path, lists(2))
	mustWrite(t, s, `INSERT INTO entry (id, text) VALUES (8, 'by the older one')`)
	if got := readInt(t, s, `PRAGMA user_version`); got != 3 {
		t.Errorf("the older program made it version %d", got)
	}
	s.Close()
	if _, err := OpenFile(context.Background(), path, lists(1)); err == nil {
		t.Error("a program that is older than the file allows opened it")
	}
	s = openList(t, path, lists(3))
	defer s.Close()
	if got := readInt(t, s, `SELECT count(*) FROM entry WHERE day = 'none'`); got != 1 {
		t.Errorf("%d entries, want the one", got)
	}
}
