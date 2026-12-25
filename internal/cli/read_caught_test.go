package cli

import (
	"bytes"
	"image/png"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/loop"
)

// caughtCLI is a repository with 5 notes: one sent, one done, one dropped, and 2 left, one of which
// waits. The first is 10 days old by now.
func caughtCLI(t *testing.T, x *testCLI) {
	t.Helper()
	sortOK(t, x, "add", "Secret plan", "--why", "x", "--kind", "task")
	x.Now = x.Now.Add(10 * 24 * time.Hour)
	for _, title := range []string{"Secret one", "Secret two", "Secret three"} {
		sortOK(t, x, "add", title, "--why", "x", "--kind", "task")
	}
	sortOK(t, x, "add", "Secret question", "--why", "x", "--kind", "question")
	sortOK(t, x, "sort", "B-1", "--drop")
	sortOK(t, x, "sort", "B-2", "--done")
	sortOK(t, x, "sort", "B-3", "--placed", "https://github.com/o/r/issues/7", "--owner", "ana", "--done-when", "it is there")
}

func TestCaughtSaysWhatBecameOfAWeek(t *testing.T) {
	x := sortCLI(t)
	caughtCLI(t, x)
	want := `caught: 4 (task 3, question 1)
of these: 1 sent home, 1 done, 2 still in the net
noted earlier, and left in this time: 1 dropped
home was: GitHub Issues 1
in the net now, old ones included: 2, 1 of them for a person to settle
`
	out := sortOK(t, x, "prime", "--caught")
	if !strings.Contains(out, "caught in the last 7 days, since ") || !strings.Contains(out, want) {
		t.Errorf("prime --caught prints\n%s\nwant in it\n%s", out, want)
	}
	if digest := sortOK(t, x, "digest"); digest != out {
		t.Errorf("digest says something else:\n%s", digest)
	}
	if out := sortOK(t, x, "digest", "--since", "30d"); !strings.Contains(out, "caught: 5 (") || strings.Contains(out, "noted earlier") {
		t.Errorf("30 days:\n%s", out)
	}
	var n loop.Caught
	oneJSON(t, sortOK(t, x, "prime", "--caught", "--json"), &n)
	if n.Noted != 4 || n.Now != (loop.Fate{Home: 1, Done: 1, Open: 2}) || n.Older.Dropped != 1 {
		t.Errorf("%+v", n)
	}
	if strings.Contains(out, "Secret") {
		t.Errorf("a title is in it:\n%s", out)
	}
}

func TestCaughtSaysPlainlyThatThereWasNothing(t *testing.T) {
	x := sortCLI(t)
	if out := sortOK(t, x, "prime", "--caught"); !strings.Contains(out, "caught: nothing\nin the net now, old ones included: 0\n") {
		t.Errorf("%s", out)
	}
	file := filepath.Join(t.TempDir(), "week.png")
	if r := x.run("digest", "--picture", file); r.Code == 0 || !strings.Contains(r.Stderr, "nothing was caught in the last 7 days") {
		t.Errorf("%+v", r)
	}
	if _, err := os.Stat(file); err == nil {
		t.Error("a picture of nothing was written")
	}
}

func TestCaughtForAPerson(t *testing.T) {
	x := lookCLI(t)
	caughtCLI(t, x)
	want := `◆ 4 caught   in the last 7 days

  ◆    1  went home
  ◆    1  done on the spot
  ◆    2  still in the net

Older ones  1 dropped
Home        GitHub Issues 1
Net now     2, 1 waits for you
Picture     bycatch digest --picture FILE.png
`
	if got := bare(sortOK(t, x, "digest")); got != want {
		t.Errorf("digest prints\n%s\nwant\n%s", got, want)
	}
}

// After `setup` a repository has an inbox and no file of ours. The digest counts there too, and
// leaves the repository as it was.
func TestDigestWithoutAFileInTheRepository(t *testing.T) {
	x, _ := newSetupCLI(t)
	x.Interactive, x.Host.Terminal = false, false
	sortOK(t, x, "setup", "--tasks", "Linear, team Web")
	repo := readFixInitRepo(t, x)
	x.Dir = repo
	sortOK(t, x, "add", "Secret one", "--why", "x", "--kind", "task")
	out := sortOK(t, x, "digest")
	if !strings.Contains(out, "caught: 1 (task 1)") || out != sortOK(t, x, "prime", "--caught") {
		t.Errorf("digest prints\n%s", out)
	}
	file := filepath.Join(t.TempDir(), "week.png")
	if out := sortOK(t, x, "digest", "--picture", file); !strings.Contains(out, "1 leftover caught in the last 7 days") {
		t.Errorf("%s", out)
	}
	if _, err := os.Stat(file); err != nil {
		t.Error(err)
	}
	if entries, err := os.ReadDir(repo); err != nil || len(entries) != 1 || entries[0].Name() != ".git" {
		t.Errorf("the repository holds %v, %v", entries, err)
	}
}

func TestPictureIsANewFileWithoutText(t *testing.T) {
	x := sortCLI(t)
	caughtCLI(t, x)
	file := filepath.Join(t.TempDir(), "week.png")
	out := sortOK(t, x, "digest", "--picture", file, "--caption", "Week one")
	if !strings.Contains(out, "4 leftovers caught in the last 7 days") || !strings.Contains(out, "Nothing was sent anywhere.") {
		t.Errorf("%s", out)
	}
	data, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := png.Decode(bytes.NewReader(data)); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		says string
		args []string
	}{
		{"was left alone", []string{"--picture", file}},
		{"there is no folder", []string{"--picture", filepath.Join(file+"-none", "week.png")}},
		{"ends in .png", []string{"--picture", "notes.md"}},
		{"goes with --picture", []string{"--caption", "x"}},
		{"longer than 60", []string{"--picture", file, "--caption", strings.Repeat("x", 61)}},
		{"has no", []string{"--picture", file, "--caption", "今週"}},
		{"is about the tracker", []string{"--push"}},
	} {
		if r := x.run(append([]string{"digest"}, c.args...)...); r.Code == 0 || !strings.Contains(r.Stderr, c.says) {
			t.Errorf("digest %q: exit %d, %s", c.args, r.Code, r.Stderr)
		}
	}
	if now, err := os.ReadFile(file); err != nil || !bytes.Equal(now, data) {
		t.Error("the picture that was there changed")
	}
}

func TestCaughtPlace(t *testing.T) {
	for pointer, want := range map[string]string{
		"https://github.com/o/r/issues/7": "GitHub Issues", "https://www.example.com/x": "example.com",
		"docs/decisions/a.md": "docs/decisions", "docs/ideas.md#One": "docs/ideas.md", "docs/ideas.md:12": "docs/ideas.md",
		"TODO.md": "TODO.md", `docs\decisions\a.md`: "docs/decisions",
	} {
		if got := caughtPlace(pointer); got != want {
			t.Errorf("caughtPlace(%q) = %q, want %q", pointer, got, want)
		}
	}
}
