package core

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/store"
)

// DESIGN section 2: each project's store lives in a directory of its own under the data
// directory, <data dir>/<project>/bycatch.db, so that a harness sandbox can be given write
// access to one project's store and nothing else. The Hub builds that path with
// store.Path and from nothing else.
func TestEachProjectHasADirectoryOfItsOwn(t *testing.T) {
	data := filepath.Join(t.TempDir(), "share", "bycatch")
	h := NewHub(Options{DataDir: data, Clock: &testClock{now: testEpoch}, Ranker: &fakeRanker{}})
	defer h.Close()
	for _, project := range []string{"one", "two"} {
		if _, err := dispatch(t, h, project, api.OpAdd, agentMeta, `{"title":"first","done_when":["x"]}`); err != nil {
			t.Fatal(err.Message)
		}
		// The query connection opens the same file.
		if _, err := dispatch(t, h, project, api.OpQuery, agentMeta, `{"sql":"SELECT count(*) FROM tasks"}`); err != nil {
			t.Fatal(err.Message)
		}
	}
	want := []string{"one/bycatch.db", "one/bycatch.db-shm", "one/bycatch.db-wal", "two/bycatch.db", "two/bycatch.db-shm", "two/bycatch.db-wal"}
	if got := dataDir(t, data); !equal(got, want) {
		t.Errorf("the data directory holds %v, want %v", got, want)
	}
	if store.Path(data, "one") != filepath.Join(data, "one", "bycatch.db") {
		t.Errorf("store.Path is %q", store.Path(data, "one"))
	}
	// Created on first use, for their owner alone.
	if runtime.GOOS != "windows" {
		for _, dir := range []string{data, filepath.Join(data, "one"), filepath.Join(data, "two")} {
			if info, err := os.Stat(dir); err != nil || info.Mode().Perm() != 0o700 {
				t.Errorf("%s: mode %v (%v), want 0700", dir, info.Mode(), err)
			}
		}
	}
}

// What the layout is for. A command that may write to one project's directory and to
// nothing else under the data directory does everything with that project, and cannot
// start another.
func TestAProjectNeedsOnlyItsOwnDirectory(t *testing.T) {
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("needs permission bits that bind the user running the test")
	}
	w := newWorld(t)
	a := w.agent("s1")
	a.file("before")
	w.hub.Close()

	// As a sandbox leaves it: the project's directory writable, the data directory not.
	if err := os.Chmod(w.dir, 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.Chmod(w.dir, 0o700) })
	w.hub = w.newHub()
	a = w.agent("s1")

	task := a.file("after")
	a.claim(task)
	a.note(task, "working")
	a.done(task)
	if got := cells(a.query(`SELECT count(*) FROM tasks`)); !equal(got, []string{"2"}) {
		t.Errorf("tasks: %v", got)
	}
	// A sort too large for memory spills to SQLite's temporary files, which are not in
	// the data directory.
	a.query(`WITH RECURSIVE n(x) AS (SELECT 1 UNION ALL SELECT x + 1 FROM n WHERE x < 200000) SELECT x FROM n ORDER BY (x * 7919) % 100003, x LIMIT 2`)
	ok[api.ExportResult](a, api.OpExport, api.ExportArgs{})
	if got := dataDir(t, w.dir); !equal(got, storeFiles(w.dir, testProject)) {
		t.Errorf("the data directory holds %v", got)
	}

	// Another project cannot be started from here, and the error says where and why.
	_, err := w.hub.Dispatch(context.Background(), "another", api.OpReady, a.meta, nil)
	var e *api.Error
	if !errors.As(err, &e) || e.Code != api.CodeInternal || !contains(e.Message, store.Path(w.dir, "another")) || len(e.Hints) == 0 {
		t.Errorf("a project whose directory cannot be created: %v", err)
	}
	if entries, _ := os.ReadDir(w.dir); len(entries) != 1 {
		t.Errorf("the data directory holds %v", entries)
	}
}
