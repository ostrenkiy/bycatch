package oldtracker

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/oldtracker/oldtrackertest"
)

// The file is one that v0.4.0 made: four tasks of which three are open, one question that waits and
// one that was answered, and one lesson.
func TestReadsAFileOfAnOlderVersionAndLeavesItAlone(t *testing.T) {
	ctx := context.Background()
	data := t.TempDir()
	file := oldtrackertest.Put(t, data, "shop")
	before, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if got := Path(data, "shop"); got != file {
		t.Errorf("Path = %q, want %q", got, file)
	}
	if got := Path(data, "other"); got != "" {
		t.Errorf("a project without a tracker has %q", got)
	}

	left, err := Look(ctx, file)
	if err != nil {
		t.Fatal(err)
	}
	if want := (Left{Tasks: 3, Questions: 1, Lessons: 1}); left != want || !left.Any() {
		t.Errorf("left %+v, want %+v", left, want)
	}

	all, err := Read(ctx, file, "shop")
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Tasks) != 4 || len(all.Questions) != 2 || len(all.Lessons) != 1 {
		t.Fatalf("%d tasks, %d questions, %d lessons", len(all.Tasks), len(all.Questions), len(all.Lessons))
	}
	total := all.Tasks[1]
	if total.Title != "Show the total" || total.Why != "People leave before paying" || total.Parent != "T-1" || !total.Open() ||
		!reflect.DeepEqual(total.DoneWhen, []string{"the total is on every page", "tax is in it"}) || !reflect.DeepEqual(total.Paths, []string{"src/cart.go:12"}) {
		t.Errorf("T-2: %+v", total)
	}
	if cache := all.Tasks[2]; !reflect.DeepEqual(cache.WaitsFor, []string{"T-2"}) || cache.State != "blocked" {
		t.Errorf("T-3: %+v", cache)
	}
	logo := all.Tasks[3]
	if logo.Open() || logo.State != "done" || logo.Outcome != "The logo is an SVG" || logo.Evidence != "looked at it" || len(logo.Notes) == 0 || logo.Notes[0].Text != "The file is an old PNG" {
		t.Errorf("T-4: %+v", logo)
	}
	if q := all.Questions; !q[0].Open || q[0].Task != "T-1" || q[0].Text != "Which currency first?" || q[1].Open || q[1].Answer != "Until March" {
		t.Errorf("questions: %+v", q)
	}
	if l := all.Lessons[0]; l.Text != "Prices are whole cents" || l.Kind != "gotcha" || l.Paths != "src/cart.go" || l.Replaced {
		t.Errorf("lesson: %+v", l)
	}

	if Exported(data, "shop") {
		t.Error("exported before anybody did it")
	}
	if err := MarkExported(data, "shop", time.Now()); err != nil || !Exported(data, "shop") {
		t.Errorf("the mark does not hold: %v", err)
	}
	after, err := os.ReadFile(file)
	if err != nil || !bytes.Equal(before, after) {
		t.Errorf("reading changed the file (%v)", err)
	}
	if _, err := Look(ctx, filepath.Join(data, "none.db")); err == nil {
		t.Error("a file that is not there was read")
	}
}

// Where the folder may only be read, a copy is, with what stands in the second file of SQLite.
func TestTheCopyHasWhatWasWrittenLast(t *testing.T) {
	data := t.TempDir()
	file := oldtrackertest.Put(t, data, "shop")
	if err := os.WriteFile(file+"-wal", []byte("written last"), 0o600); err != nil {
		t.Fatal(err)
	}
	copied, remove, err := readableCopy(file)
	if err != nil {
		t.Fatal(err)
	}
	for _, end := range []string{"", "-wal"} {
		want, _ := os.ReadFile(file + end)
		if got, err := os.ReadFile(copied + end); err != nil || !bytes.Equal(got, want) {
			t.Errorf("the copy of %q differs (%v)", end, err)
		}
	}
	remove()
	if _, err := os.Stat(filepath.Dir(copied)); !os.IsNotExist(err) {
		t.Errorf("the copy is still there: %v", err)
	}
}
