package setup

import (
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const (
	begin = "<!-- tq:begin -->"
	end   = "<!-- tq:end -->"
)

// DESIGN section 9: the block is replaced in place when present, else appended; --remove
// deletes the block. Whatever stood in the file stays, to the byte.
func TestAgentsBlock(t *testing.T) {
	block := AgentsBlock()
	crlf := strings.ReplaceAll(block, "\n", "\r\n")
	old := begin + "\nan earlier text\nof two lines\n" + end
	tests := []struct {
		name    string
		file    string
		added   string
		removed string // what removing gives; "=" means the file as it was
	}{
		{"no file yet", "", block + "\n", "="},
		{"appended after one blank line", "# Notes\n\nText.\n", "# Notes\n\nText.\n\n" + block + "\n", "="},
		{"a file that ends in blank lines keeps them", "Text.\n\n\n", "Text.\n\n\n\n" + block + "\n", "="},
		{"a file that is one newline", "\n", "\n\n" + block + "\n", "="},
		{"no final newline stays no final newline", "Text.", "Text.\n\n" + block, "="},
		{"windows line endings", "Text.\r\nMore.\r\n", "Text.\r\nMore.\r\n\r\n" + crlf + "\r\n", "="},
		{"windows line endings, no final newline", "Text.\r\nMore.", "Text.\r\nMore.\r\n\r\n" + crlf, "="},
		{"replaced in place", "Above.\n\n" + old + "\n\nBelow.\n", "Above.\n\n" + block + "\n\nBelow.\n", "Above.\n\nBelow.\n"},
		{"replaced in place at the end, unterminated", "Above.\n\n" + old, "Above.\n\n" + block, "Above."},
		{"replaced at the top", old + "\n\nBelow.\n", block + "\n\nBelow.\n", "Below.\n"},
		{"current block is left as it is", "Above.\n\n" + block + "\nBelow.\n", "Above.\n\n" + block + "\nBelow.\n", "Above.\nBelow.\n"},
		{"current block with other line endings is left as it is", "Above.\n\n" + crlf + "\r\n", "Above.\n\n" + crlf + "\r\n", "Above.\n"},
		{"indented markers count", "Above.\n\n  " + begin + "  \nold\n\t" + end + "\nBelow.\n", "Above.\n\n" + block + "\nBelow.\n", "Above.\nBelow.\n"},
		{"a second copy is dropped", "A.\n\n" + old + "\n\nB.\n\n" + old + "\n", "A.\n\n" + block + "\n\nB.\n", "A.\n\nB.\n"},
		{"a marker inside a line is text", "Markers look like `" + begin + "` and `" + end + "`.\n", "Markers look like `" + begin + "` and `" + end + "`.\n\n" + block + "\n", "="},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := addBlock(tt.file, block)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.added {
				t.Errorf("added:\n%q\nwant:\n%q", got, tt.added)
			}
			if again, err := addBlock(got, block); err != nil || again != got {
				t.Errorf("adding twice changed the file (%v):\n%q", err, again)
			}
			want := tt.removed
			if want == "=" {
				want = tt.file
			}
			if back, err := removeBlocks(got); err != nil || back != want {
				t.Errorf("removed (%v):\n%q\nwant:\n%q", err, back, want)
			}
		})
	}
}

// Markers that do not pair up are not guessed at: the text between a begin line and the
// end of the file may be someone's.
func TestAgentsBlockUnpairedMarkers(t *testing.T) {
	for _, file := range []string{
		"Above.\n" + begin + "\ntext\n",
		"Above.\n" + end + "\ntext\n",
		begin + "\n" + begin + "\ntext\n" + end + "\n",
		begin + "\ntext\n" + end + "\n" + end + "\n",
	} {
		if _, err := addBlock(file, AgentsBlock()); err != errMarkers {
			t.Errorf("addBlock(%q): err %v, want errMarkers", file, err)
		}
		if _, err := removeBlocks(file); err != errMarkers {
			t.Errorf("removeBlocks(%q): err %v, want errMarkers", file, err)
		}

		dir := repo(t, map[string]string{"AGENTS.md": file})
		before := tree(t, dir)
		res := install(t, Options{Root: dir, Harnesses: []Harness{Codex}})
		a := action(t, res, "AGENTS.md")
		if a.Action != ActionSkipped || !strings.Contains(a.Note, begin) || !strings.Contains(a.Note, "`tq init`") {
			t.Errorf("install reports %+v, want skipped with the markers and what to do", a)
		}
		if got := readFile(t, dir, "AGENTS.md"); got != file {
			t.Errorf("install changed the file: %q", got)
		}
		res = remove(t, Options{Root: dir, Harnesses: []Harness{Codex}})
		if a := action(t, res, "AGENTS.md"); a.Action != ActionSkipped {
			t.Errorf("remove reports %+v, want skipped", a)
		}
		// The rest of the setup goes, the project file included; only the file whose
		// markers cannot be read is left as it was.
		if got := actions(res)[".tq.toml"]; got != ActionRemoved {
			t.Errorf("project file reported as %q, want removed", got)
		}
		sameTree(t, "after remove", tree(t, dir), before)
	}
}

// Adding and then removing gives any file back, whatever its line endings and however
// it ends.
func TestAgentsBlockOnRandomFiles(t *testing.T) {
	rnd := rand.New(rand.NewSource(3))
	pieces := []string{"# Title", "Text.", "", "  indented", "- item", "\t", "a `code` span", "<!-- note -->", "\r"}
	endings := []string{"\n", "\n", "\r\n", "\n\n", "", "\r"}
	for range 3000 {
		var b strings.Builder
		for range rnd.Intn(6) {
			b.WriteString(pieces[rnd.Intn(len(pieces))])
			b.WriteString(endings[rnd.Intn(len(endings))])
		}
		file := b.String()
		added, err := addBlock(file, AgentsBlock())
		if err != nil {
			t.Fatalf("addBlock(%q): %v", file, err)
		}
		if blocks, err := findBlocks(added); err != nil || len(blocks) != 1 {
			t.Fatalf("after adding to %q there are %d blocks (%v)", file, len(blocks), err)
		}
		if again, _ := addBlock(added, AgentsBlock()); again != added {
			t.Fatalf("adding twice to %q changed it:\n%q\n%q", file, added, again)
		}
		if back, err := removeBlocks(added); err != nil || back != file {
			t.Fatalf("remove after add on %q gives %q (%v)", file, back, err)
		}
	}
}

// Codex reads at most 32 KiB of project instructions and cuts from the end, which is
// where a new block goes. The block is still appended, and the person is told; once they
// move it up, it stays where they put it.
func TestAgentsBlockBeyondWhatCodexReads(t *testing.T) {
	long := strings.Repeat("A line of project guidance that somebody wrote.\n", 800)
	dir := repo(t, map[string]string{"AGENTS.md": long})
	res := install(t, Options{Root: dir, Harnesses: []Harness{Codex}})
	a := action(t, res, "AGENTS.md")
	if a.Action != ActionUpdated || !strings.Contains(a.Note, "32 KiB") {
		t.Errorf("AGENTS.md reported as %+v, want updated with a note about the 32 KiB limit", a)
	}

	moved := AgentsBlock() + "\n\n" + long
	if err := os.WriteFile(filepath.Join(dir, "AGENTS.md"), []byte(moved), 0o644); err != nil {
		t.Fatal(err)
	}
	res = install(t, Options{Root: dir, Harnesses: []Harness{Codex}})
	if a := action(t, res, "AGENTS.md"); a.Action != ActionUnchanged || a.Note != "" {
		t.Errorf("after moving the block to the top: %+v, want unchanged without a note", a)
	}
	if got := readFile(t, dir, "AGENTS.md"); got != moved {
		t.Error("the block was moved back")
	}
	remove(t, Options{Root: dir, Harnesses: []Harness{Codex}})
	if got := readFile(t, dir, "AGENTS.md"); got != long {
		t.Errorf("after remove the file is not the original guidance (%d bytes, want %d)", len(got), len(long))
	}
}
