package store

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
)

func copied(version int) File {
	f := lists(version)
	f.Copies = 3
	return f
}

func copiesOf(t *testing.T, path string) []string {
	t.Helper()
	found, err := filepath.Glob(filepath.Join(filepath.Dir(path), CopiesDir, "*"))
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func TestAFileIsCopiedBeforeItIsUpgraded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "list.db")
	old := openList(t, path, copied(2))
	defer old.Close() // it stays open, so the rows are in the write-ahead log and not in the file
	if old.Copied() != "" || len(copiesOf(t, path)) != 0 {
		t.Errorf("a new file was copied: %q", old.Copied())
	}
	mustWrite(t, old, `WITH RECURSIVE n(i) AS (SELECT 1 UNION ALL SELECT i + 1 FROM n WHERE i < 10000) INSERT INTO entry SELECT i, 'entry ' || i FROM n`)

	s := openList(t, path, copied(3))
	defer s.Close()
	at := s.Copied()
	if all := copiesOf(t, path); len(all) != 1 || all[0] != at || !strings.HasPrefix(filepath.Base(at), "list-format-2-") {
		t.Fatalf("the copies are %q, and it says %q", all, at)
	}
	// The copy is what the older version had, and it goes on with it.
	data, err := os.ReadFile(at)
	if err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(t.TempDir(), "list.db")
	if err := os.WriteFile(other, data, 0o600); err != nil {
		t.Fatal(err)
	}
	back := openList(t, other, copied(2))
	defer back.Close()
	if n := readInt(t, back, `SELECT count(*) FROM entry WHERE text = 'entry ' || id`); n != 10000 {
		t.Errorf("the copy has %d of 10000 rows", n)
	}
	if v := readInt(t, back, `PRAGMA user_version`); v != 2 {
		t.Errorf("the copy has version %d", v)
	}
	again := openList(t, path, copied(3))
	defer again.Close()
	if again.Copied() != "" || len(copiesOf(t, path)) != 1 {
		t.Errorf("a file of this version was copied: %q", again.Copied())
	}
}

func TestWithoutACopyNothingIsUpgraded(t *testing.T) {
	path := filepath.Join(t.TempDir(), "list.db")
	s := openList(t, path, copied(1))
	mustWrite(t, s, `INSERT INTO entry (id, text) VALUES (7, 'kept')`)
	s.Close()
	inTheWay := filepath.Join(filepath.Dir(path), CopiesDir)
	if err := os.WriteFile(inTheWay, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := OpenFile(context.Background(), path, copied(3))
	if err == nil {
		t.Fatal("it was upgraded without a copy")
	}
	e := api.AsError(err)
	if !strings.Contains(e.Message, "the list could not be copied, so it was not updated") || !strings.Contains(strings.Join(e.Hints, " "), "nothing in it was changed or lost") {
		t.Errorf("the error: %s %q", e.Message, e.Hints)
	}
	s = openList(t, path, copied(1))
	defer s.Close()
	if n := readInt(t, s, `SELECT count(*) FROM entry`); n != 1 {
		t.Errorf("the file has %d rows", n)
	}
	// Once the way is free it goes through.
	os.Remove(inTheWay)
	if now := openList(t, path, copied(3)); now.Copied() == "" {
		t.Error("no copy at the second try")
	} else {
		now.Close()
	}
}

func TestAnUpgradeThatFailsLeavesNoCopy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "list.db")
	openList(t, path, copied(2)).Close()
	broken := copied(3)
	broken.Upgrades = []string{broken.Upgrades[0], "NO SQL"}
	if _, err := OpenFile(context.Background(), path, broken); err == nil {
		t.Fatal("it was opened")
	}
	if all := copiesOf(t, path); len(all) != 0 {
		t.Errorf("left behind: %q", all)
	}
}

func TestOneCopyForManyThatUpgradeAtOnce(t *testing.T) {
	path := filepath.Join(t.TempDir(), "list.db")
	openList(t, path, copied(1)).Close()
	var wg sync.WaitGroup
	said := make([]string, 8)
	for i := range said {
		wg.Add(1)
		go func() {
			defer wg.Done()
			s, err := OpenFile(context.Background(), path, copied(3))
			if err != nil {
				t.Error(err)
				return
			}
			said[i] = s.Copied()
			s.Close()
		}()
	}
	wg.Wait()
	if all := copiesOf(t, path); len(all) != 1 || strings.Join(said, "") != all[0] {
		t.Errorf("the copies are %q, and it was said %q", all, said)
	}
}

func TestOnlyTheNewestCopiesStay(t *testing.T) {
	path := filepath.Join(t.TempDir(), "list.db")
	openList(t, path, copied(1)).Close()
	dir := filepath.Join(filepath.Dir(path), CopiesDir)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	put := func(name string, days int) {
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		at := time.Now().AddDate(0, 0, -days)
		if err := os.Chtimes(file, at, at); err != nil {
			t.Fatal(err)
		}
	}
	for i := 1; i <= 4; i++ {
		put(fmt.Sprintf("list-format-1-%d.db", i), i)
	}
	put("my own.db", 900)
	put("lists-format-1-1.db", 900) // of another file
	s := openList(t, path, copied(3))
	defer s.Close()
	var names []string
	for _, f := range copiesOf(t, path) {
		if f != s.Copied() {
			names = append(names, filepath.Base(f))
		}
	}
	if got := strings.Join(names, ", "); got != "list-format-1-1.db, list-format-1-2.db, lists-format-1-1.db, my own.db" {
		t.Errorf("beside the new one there are %s", got)
	}
}
