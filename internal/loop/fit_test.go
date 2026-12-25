package loop

import (
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/buffer"
)

func TestFitting(t *testing.T) {
	note := func(id int64, title string, files ...string) buffer.Item {
		return buffer.Item{ID: id, Ref: buffer.Ref(id), Title: title, Session: "old", Origin: buffer.Origin{Files: buffer.MakeFiles(files)}}
	}
	notes := []buffer.Item{
		note(1, "The installer fails when the path has a space", "install.sh:40"),
		note(2, "Rename the settings page and everything it links to", "web/settings.ts", "web/menu.ts", "web/links.ts"),
		note(3, "Changelog entries need a date", "CHANGELOG.md"),
		note(4, "Retry the upload after a timeout", "net/upload.go"),
		note(5, "Upload progress jumps back", "net/upload.go"),
		note(6, "Old fixtures are never deleted", "test/fixtures"),
		note(7, "No file at all"),
		note(8, "Mine", "mine.go"),
	}
	notes[7].Session = "me"
	locked := note(9, "Locked", "locked.go")
	locked.Sealed = "x"
	notes = append(notes, locked)

	for _, c := range []struct {
		name string
		t    Touch
		want string
	}{
		{"a change of the file a note is about", Touch{Changed: []string{"install.sh"}, Asked: "Add a quiet switch"}, "B-1"},
		{"another file", Touch{Changed: []string{"other.sh"}, Asked: "The installer fails when the path has a space"}, ""},
		{"reading proves little", Touch{Opened: []string{"install.sh"}, Asked: "Explain how releases work"}, ""},
		{"reading for work on the same thing", Touch{Opened: []string{"install.sh"}, Asked: "Why does the installer fail when a path has spaces?"}, "B-1"},
		{"a large matter needs the words", Touch{Changed: []string{"web/menu.ts"}, Asked: "Sort the menu"}, ""},
		{"a large matter with the words", Touch{Changed: []string{"web/menu.ts"}, Asked: "Rename the settings page, links too"}, "B-2"},
		{"a file that every change touches", Touch{Changed: []string{"CHANGELOG.md"}, Asked: "Add dark mode"}, ""},
		{"the same with the words", Touch{Changed: []string{"CHANGELOG.md"}, Asked: "Put a date on the changelog entries"}, "B-3"},
		{"two notes on one file", Touch{Changed: []string{"net/upload.go"}, Asked: "Rename a variable"}, ""},
		{"two notes on one file, one with the words", Touch{Changed: []string{"net/upload.go"}, Asked: "Retry an upload that ran into a timeout"}, "B-4"},
		{"the branch has the words", Touch{Changed: []string{"net/upload.go"}, Branch: "fix/upload-progress-jumps"}, "B-5"},
		{"a folder alone", Touch{Changed: []string{"test/fixtures/a.json"}, Asked: "Add a case"}, ""},
		{"a folder with the words", Touch{Changed: []string{"test/fixtures/a.json"}, Asked: "Deleted fixtures: clean up the old ones"}, "B-6"},
		{"the session's own", Touch{Changed: []string{"mine.go"}}, ""},
		{"a locked one", Touch{Changed: []string{"locked.go"}}, ""},
		{"the person named it", Touch{Changed: []string{"install.sh"}, Asked: "Please do b-1."}, ""},
		{"a longer number is another one", Touch{Changed: []string{"install.sh"}, Asked: "Please do B-10."}, "B-1"},
		{"the better of two", Touch{Changed: []string{"install.sh", "net/upload.go"}, Asked: "Retry the upload after a timeout"}, "B-4"},
	} {
		t.Run(c.name, func(t *testing.T) {
			c.t.Session = "me"
			got := ""
			if fits := Fitting(notes, c.t); len(fits) > 0 {
				got = fits[0].Item.Ref
			}
			if got != c.want {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

func TestShown(t *testing.T) {
	now := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	s := Shown{Dir: t.TempDir() + "/shown"}
	if s.Had("a") {
		t.Error("had one before the first")
	}
	won := make(chan bool)
	for range 8 { // hooks of one session, side by side
		go func() { won <- s.Claim("a", "p", "B-1", now) }()
	}
	n := 0
	for range 8 {
		if <-won {
			n++
		}
	}
	if n != 1 || !s.Had("a") || s.Had("b") {
		t.Errorf("%d claims for one session; a %v, b %v", n, s.Had("a"), s.Had("b"))
	}
	s.Claim("b", "other", "B-2", now)
	if r := s.Resting("p", now.Add(time.Hour)); !r["B-1"] || r["B-2"] {
		t.Errorf("resting: %v", r)
	}
	if r := s.Resting("p", now.Add(shownRest)); r["B-1"] {
		t.Error("it rests for good")
	}
	s.Resting("p", now.Add(shownKeep+time.Hour))
	if s.Had("a") {
		t.Error("an old session is still remembered")
	}
	if (Shown{}).Claim("a", "p", "B-1", now) {
		t.Error("claimed without a place to write it down")
	}
}
