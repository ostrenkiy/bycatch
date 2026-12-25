package setup

import (
	"errors"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	begin = "<!-- bycatch:begin -->"
	end   = "<!-- bycatch:end -->"
)

// The byte-order mark some editors put at the start of a file, spelt as its three bytes.
const utf8Mark = "\xef\xbb\xbf"

// DESIGN section 9: the block is replaced in place when present, else appended; --remove
// deletes the block. Whatever stood in the file stays, to the byte.
func TestAgentsBlock(t *testing.T) {
	block := AgentsBlock()
	crlf := strings.ReplaceAll(block, "\n", "\r\n")
	old := begin + "\nan earlier text\nof two lines\n" + end
	// The markers as a person shows them when explaining them: what Markdown prints as
	// code is text, and so is whatever stands between two such lines.
	example := begin + "\n(what init keeps here)\n" + end
	fenced := "# Notes\n\n```markdown\n" + example + "\n```\n\nText.\n"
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
		{"markers indented by up to three spaces count", "Above.\n\n  " + begin + "  \nold\n   " + end + "\t\nBelow.\n", "Above.\n\n" + block + "\nBelow.\n", "Above.\nBelow.\n"},
		{"a second copy is dropped", "A.\n\n" + old + "\n\nB.\n\n" + old + "\n", "A.\n\n" + block + "\n\nB.\n", "A.\n\nB.\n"},
		{"a second copy with other line endings is dropped", "A.\n\n" + block + "\n\nB.\n\n" + crlf + "\r\n", "A.\n\n" + block + "\n\nB.\n", "A.\n\nB.\n"},
		{"a marker inside a line is text", "Markers look like `" + begin + "` and `" + end + "`.\n", "Markers look like `" + begin + "` and `" + end + "`.\n\n" + block + "\n", "="},

		// Markers that Markdown shows as code are text, and what stands between them stays.
		{"markers in a fenced code block are text", fenced, fenced + "\n" + block + "\n", "="},
		{"an example in a fence above the block", fenced + "\n" + block + "\n", fenced + "\n" + block + "\n", fenced},
		{"an example in a fence above an earlier block", fenced + "\n" + old + "\n", fenced + "\n" + block + "\n", fenced},
		{"a fence of tildes, with more of them than it needs", "~~~~\n" + example + "\n~~~\nstill code\n~~~~~\n", "~~~~\n" + example + "\n~~~\nstill code\n~~~~~\n\n" + block + "\n", "="},
		{"a fence of backticks does not end at tildes", "```\n~~~\n" + example + "\n~~~\n```\n", "```\n~~~\n" + example + "\n~~~\n```\n\n" + block + "\n", "="},
		{"a fence inside a list item", "- Like this:\n\n  ```\n  " + begin + "\n  x\n  " + end + "\n  ```\n", "- Like this:\n\n  ```\n  " + begin + "\n  x\n  " + end + "\n  ```\n\n" + block + "\n", "="},
		{"markers indented by four spaces are text", "# Notes\n\n    " + begin + "\n    sample\n    " + end + "\n\nrest\n", "# Notes\n\n    " + begin + "\n    sample\n    " + end + "\n\nrest\n\n" + block + "\n", "="},
		{"markers indented by a tab are text", "\t" + begin + "\n\tsample\n\t" + end + "\n", "\t" + begin + "\n\tsample\n\t" + end + "\n\n" + block + "\n", "="},
		{"markers in a quotation are text", "> " + begin + "\n> sample\n> " + end + "\n", "> " + begin + "\n> sample\n> " + end + "\n\n" + block + "\n", "="},
		// (A fence that nothing closes: TestCodeBlockThatIsNeverClosed.)
		{"the block above a fence that is never closed", old + "\n\n```sh\nmake\n", block + "\n\n```sh\nmake\n", "```sh\nmake\n"},
		{"backticks followed by a backtick are no fence", "```a`b\n" + old + "\n```\n", "```a`b\n" + block + "\n```\n", "```a`b\n```\n"},
		{"a block that someone put between fences is not found, and a second one is added", "```\n" + block + "\n```\n", "```\n" + block + "\n```\n\n" + block + "\n", "="},

		// A byte-order mark is not part of the first line, and it stays.
		{"a byte-order mark before the block", utf8Mark + block + "\n", utf8Mark + block + "\n", utf8Mark},
		{"a byte-order mark before an earlier block", utf8Mark + old + "\n\nBelow.\n", utf8Mark + block + "\n\nBelow.\n", utf8Mark + "Below.\n"},
		{"a byte-order mark and nothing else", utf8Mark, utf8Mark + block + "\n", "="},
		{"a byte-order mark before text", utf8Mark + "# Notes\n", utf8Mark + "# Notes\n\n" + block + "\n", "="},
		{"a byte-order mark before text without a final newline", utf8Mark + "Text.", utf8Mark + "Text.\n\n" + block, "="},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, _, err := addBlock(tt.file, block)
			if err != nil {
				t.Fatal(err)
			}
			if got != tt.added {
				t.Errorf("added:\n%q\nwant:\n%q", got, tt.added)
			}
			if again, dropped, err := addBlock(got, block); err != nil || again != got || dropped != 0 {
				t.Errorf("adding twice changed the file (%v, %d dropped):\n%q", err, dropped, again)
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
		if _, _, err := addBlock(file, AgentsBlock()); err != errMarkers {
			t.Errorf("addBlock(%q): err %v, want errMarkers", file, err)
		}
		if _, err := removeBlocks(file); err != errMarkers {
			t.Errorf("removeBlocks(%q): err %v, want errMarkers", file, err)
		}

		dir := repo(t, map[string]string{"AGENTS.md": file})
		before := tree(t, dir)
		res := install(t, Options{Root: dir, Harnesses: []Harness{Codex}})
		a := action(t, res, "AGENTS.md")
		if a.Action != ActionSkipped || !strings.Contains(a.Note, begin) || !strings.Contains(a.Note, "`bycatch init`") {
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
		if got := actions(res)[".bycatch.toml"]; got != ActionRemoved {
			t.Errorf("project file reported as %q, want removed", got)
		}
		sameTree(t, "after remove", tree(t, dir), before)
	}
}

// Adding and then removing gives any file back, whatever its line endings and however
// it ends.
func TestAgentsBlockOnRandomFiles(t *testing.T) {
	rnd := rand.New(rand.NewSource(3))
	pieces := []string{"# Title", "Text.", "", "  indented", "- item", "\t", "a `code` span", "<!-- note -->", "\r",
		"```", "```sh", "````", "~~~", "~~~~ text", "  ```", "    ```", "```a`b", "    " + begin, "\t" + end, "> " + begin}
	endings := []string{"\n", "\n", "\r\n", "\n\n", "", "\r"}
	refused := 0
	for i := range 20000 {
		var b strings.Builder
		if i%7 == 0 {
			b.WriteString(utf8Mark)
		}
		for range rnd.Intn(8) {
			b.WriteString(pieces[rnd.Intn(len(pieces))])
			b.WriteString(endings[rnd.Intn(len(endings))])
		}
		file := b.String()
		added, dropped, err := addBlock(file, AgentsBlock())
		if _, fence, _ := scanBlocks(file); fence > 0 {
			// The file ends in a code block that nothing closes: there is no place for
			// the block, and nothing to take out.
			var open *openFence
			if !errors.As(err, &open) || open.markers || open.line != fence {
				t.Fatalf("addBlock(%q): %v, want the fence on line %d named", file, err, fence)
			}
			if back, err := removeBlocks(file); err != nil || back != file {
				t.Fatalf("removeBlocks(%q): %q, %v", file, back, err)
			}
			refused++
			continue
		}
		if err != nil || dropped != 0 {
			t.Fatalf("addBlock(%q): %v, %d dropped", file, err, dropped)
		}
		if blocks, err := findBlocks(added); err != nil || len(blocks) != 1 {
			t.Fatalf("after adding to %q there are %d blocks (%v)", file, len(blocks), err)
		}
		if again, _, _ := addBlock(added, AgentsBlock()); again != added {
			t.Fatalf("adding twice to %q changed it:\n%q\n%q", file, added, again)
		}
		if back, err := removeBlocks(added); err != nil || back != file {
			t.Fatalf("remove after add on %q gives %q (%v)", file, back, err)
		}
	}
	if refused < 1000 || refused > 10000 {
		t.Errorf("%d of 20000 files end in a code block that is never closed", refused)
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

// People show the markers in AGENTS.md to explain them: in a fenced code block, or
// indented as code. Such lines are text, and so is what stands between them: init neither
// writes its block there nor takes the example for the block.
func TestMarkersShownAsCodeAreText(t *testing.T) {
	examples := map[string]string{
		"in a fence":              "```markdown\n" + begin + "\n(example)\n" + end + "\n```\n",
		"in a fence of tildes":    "~~~\n" + begin + "\n(example)\n" + end + "\n~~~\n",
		"indented by four spaces": "    " + begin + "\n    sample\n    " + end + "\n",
		"indented by a tab":       "\t" + begin + "\n\tsample\n\t" + end + "\n",
	}
	for name, example := range examples {
		t.Run(name, func(t *testing.T) {
			// The example above the block init keeps: the file already holds the block,
			// so a run changes nothing, and removal takes the block and leaves the example.
			alone := "# Notes\n\n" + example + "\nText.\n"
			before := alone + "\n" + AgentsBlock() + "\n"
			dir := repo(t, map[string]string{"AGENTS.md": before})
			res := install(t, Options{Root: dir, Harnesses: []Harness{Codex}})
			if a := action(t, res, "AGENTS.md"); a.Action != ActionUnchanged || a.Note != "" {
				t.Errorf("install reports %+v for a file that already held the block", a)
			}
			if got := readFile(t, dir, "AGENTS.md"); got != before {
				t.Errorf("install rewrote a file that already held the block:\n%s", got)
			}
			remove(t, Options{Root: dir, Harnesses: []Harness{Codex}})
			if got := readFile(t, dir, "AGENTS.md"); got != alone {
				t.Errorf("after remove:\n%q\nwant the file without the block and with the example:\n%q", got, alone)
			}

			// The example alone: the block goes below it, and removal gives the file back.
			dir = repo(t, map[string]string{"AGENTS.md": alone})
			res = install(t, Options{Root: dir, Harnesses: []Harness{Codex}})
			if a := action(t, res, "AGENTS.md"); a.Action != ActionUpdated || a.Note != "" {
				t.Errorf("install reports %+v", a)
			}
			if got := readFile(t, dir, "AGENTS.md"); got != before {
				t.Errorf("after install:\n%q\nwant the example as it was and the block below it:\n%q", got, before)
			}
			if a := action(t, install(t, Options{Root: dir, Harnesses: []Harness{Codex}}), "AGENTS.md"); a.Action != ActionUnchanged {
				t.Errorf("second install reports %+v", a)
			}
			remove(t, Options{Root: dir, Harnesses: []Harness{Codex}})
			if got := readFile(t, dir, "AGENTS.md"); got != alone {
				t.Errorf("after remove:\n%q\nwant:\n%q", got, alone)
			}
		})
	}
}

// A second pair of marker lines around other text may be a person's own: there is no
// telling which pair is the block, so neither install nor remove touches the file, and
// both say why. Only a word-for-word copy of the block is taken out, and that is said too.
func TestSecondPairOfMarkers(t *testing.T) {
	own := begin + "\nhand-written\n" + end
	for _, before := range []string{
		"# A\n\n" + AgentsBlock() + "\n\n# B\n\n" + own + "\n",
		"# A\n\n" + own + "\n\n# B\n\n" + AgentsBlock() + "\n",
		own + "\n" + begin + "\nan earlier text\n" + end + "\n",
		"```\n" + own + "\n```\n" + own + "\n" + AgentsBlock() + "\n",
	} {
		if _, _, err := addBlock(before, AgentsBlock()); err != errBlocks {
			t.Errorf("addBlock(%q): err %v, want errBlocks", before, err)
		}
		if _, err := removeBlocks(before); err != errBlocks {
			t.Errorf("removeBlocks(%q): err %v, want errBlocks", before, err)
		}

		dir := repo(t, map[string]string{"AGENTS.md": before})
		res := install(t, Options{Root: dir, Harnesses: []Harness{Codex}})
		a := action(t, res, "AGENTS.md")
		for _, want := range []string{"more than one pair of marker lines", "the texts differ", begin, end, "Keep the markers around one block only", "fenced code block", "`bycatch init` again"} {
			if a.Action != ActionSkipped || !strings.Contains(a.Note, want) {
				t.Errorf("install reports %+v, want skipped with a note that says %q", a, want)
			}
		}
		if again := action(t, install(t, Options{Root: dir, Harnesses: []Harness{Codex}}), "AGENTS.md"); again != a {
			t.Errorf("second install reports %+v", again)
		}
		res = remove(t, Options{Root: dir, Harnesses: []Harness{Codex}})
		if a := action(t, res, "AGENTS.md"); a.Action != ActionSkipped || !strings.Contains(a.Note, "the texts differ") || !strings.Contains(a.Note, "by hand") {
			t.Errorf("remove reports %+v, want skipped with the reason and what to do", a)
		}
		if got := readFile(t, dir, "AGENTS.md"); got != before {
			t.Errorf("the file was changed:\n%s", got)
		}
	}

	// Copies of one text are one block written several times: the first stays where it
	// is and is brought up to date, the others go, and the report says how many there were.
	earlier := begin + "\nan earlier text\n" + end
	dir := repo(t, map[string]string{"AGENTS.md": "A.\n\n" + earlier + "\n\nB.\n\n" + earlier + "\n\nC.\n\n" + earlier + "\n"})
	a := action(t, install(t, Options{Root: dir, Harnesses: []Harness{Codex}}), "AGENTS.md")
	if a.Action != ActionUpdated || !strings.Contains(a.Note, "held the block 3 times") {
		t.Errorf("install reports %+v, want updated with a note about the copies", a)
	}
	if got, want := readFile(t, dir, "AGENTS.md"), "A.\n\n"+AgentsBlock()+"\n\nB.\n\nC.\n"; got != want {
		t.Errorf("AGENTS.md:\n%q\nwant:\n%q", got, want)
	}
	if again := action(t, install(t, Options{Root: dir, Harnesses: []Harness{Codex}}), "AGENTS.md"); again.Action != ActionUnchanged || again.Note != "" {
		t.Errorf("second install reports %+v", again)
	}
}

// An editor may save AGENTS.md with a byte-order mark. When init created the file, the
// begin marker is its first line, and the mark then stands before it: the line is still
// the marker, the mark stays where it is, and a file that holds the mark and nothing
// else is as empty as one that holds nothing.
func TestByteOrderMarkBeforeTheBlock(t *testing.T) {
	codex := Options{Harnesses: []Harness{Codex}}

	t.Run("a file init created", func(t *testing.T) {
		dir := repo(t, nil)
		codex.Root = dir
		install(t, codex)
		marked := utf8Mark + readFile(t, dir, "AGENTS.md")
		write(t, dir, "AGENTS.md", marked, 0o644)

		if a := action(t, install(t, codex), "AGENTS.md"); a.Action != ActionUnchanged || a.Note != "" {
			t.Errorf("install reports %+v for a file that holds the block", a)
		}
		if got := readFile(t, dir, "AGENTS.md"); got != marked {
			t.Errorf("install changed the file: %q", got)
		}
		res := remove(t, codex)
		if a := action(t, res, "AGENTS.md"); a.Action != ActionRemoved {
			t.Errorf("remove reports %+v, want removed: the file held the block and nothing else", a)
		}
		sameTree(t, "after remove", tree(t, dir), map[string]string{})
	})

	t.Run("a file with text of its own", func(t *testing.T) {
		before := utf8Mark + "# Notes\n"
		dir := repo(t, map[string]string{"AGENTS.md": before})
		codex.Root = dir
		install(t, codex)
		if got, want := readFile(t, dir, "AGENTS.md"), before+"\n"+AgentsBlock()+"\n"; got != want {
			t.Errorf("after install:\n%q\nwant:\n%q", got, want)
		}
		// An earlier block right behind the mark is replaced where it stands.
		write(t, dir, "AGENTS.md", utf8Mark+begin+"\nan earlier text\n"+end+"\n\n# Notes\n", 0o644)
		if a := action(t, install(t, codex), "AGENTS.md"); a.Action != ActionUpdated {
			t.Errorf("install reports %+v, want updated", a)
		}
		if got, want := readFile(t, dir, "AGENTS.md"), utf8Mark+AgentsBlock()+"\n\n# Notes\n"; got != want {
			t.Errorf("after install:\n%q\nwant:\n%q", got, want)
		}
		if a := action(t, remove(t, codex), "AGENTS.md"); a.Action != ActionUpdated {
			t.Errorf("remove reports %+v, want updated", a)
		}
		if got := readFile(t, dir, "AGENTS.md"); got != before {
			t.Errorf("after remove: %q, want %q", got, before)
		}
	})
}

// Codex reads AGENTS.override.md instead of AGENTS.md where both are. The note about it
// is made when the block is not in the file Codex reads, and only then: when one of the
// two names is a link to the other, the block is there.
func TestNoteAboutTheOverrideFile(t *testing.T) {
	const override = "Codex reads AGENTS.override.md instead of AGENTS.md"
	codex := []Harness{Codex}

	t.Run("AGENTS.md is a link to it", func(t *testing.T) {
		dir := repo(t, map[string]string{"AGENTS.override.md": "# Override\n"})
		link(t, dir, "AGENTS.override.md", "AGENTS.md")
		a := action(t, install(t, Options{Root: dir, Harnesses: codex}), "AGENTS.md")
		if a.Action != ActionUpdated || a.Note != "the path is a symbolic link; the change was made to AGENTS.override.md" {
			t.Errorf("AGENTS.md reported as %+v", a)
		}
		if got := readFile(t, dir, "AGENTS.override.md"); got != "# Override\n\n"+AgentsBlock()+"\n" {
			t.Errorf("AGENTS.override.md:\n%s", got)
		}
		if again := action(t, install(t, Options{Root: dir, Harnesses: codex}), "AGENTS.md"); again.Action != ActionUnchanged || again.Note != "" {
			t.Errorf("second install reports %+v", again)
		}
	})

	t.Run("it is a link to AGENTS.md", func(t *testing.T) {
		dir := repo(t, map[string]string{"AGENTS.md": "# Agents\n"})
		link(t, dir, "AGENTS.md", "AGENTS.override.md")
		if a := action(t, install(t, Options{Root: dir, Harnesses: codex}), "AGENTS.md"); a.Action != ActionUpdated || a.Note != "" {
			t.Errorf("AGENTS.md reported as %+v, want updated without a note", a)
		}
	})

	t.Run("both are links to one file", func(t *testing.T) {
		dir := repo(t, map[string]string{"docs/agents.md": "# Agents\n"})
		link(t, dir, "docs/agents.md", "AGENTS.md")
		link(t, dir, "docs/agents.md", "AGENTS.override.md")
		if a := action(t, install(t, Options{Root: dir, Harnesses: codex}), "AGENTS.md"); strings.Contains(a.Note, override) {
			t.Errorf("AGENTS.md reported as %+v, although the block is in the file both names lead to", a)
		}
	})

	t.Run("a file of its own", func(t *testing.T) {
		for _, files := range []map[string]string{
			{"AGENTS.override.md": "local notes\n"},
			{"AGENTS.override.md": "local notes\n", "AGENTS.md": "# Agents\n"},
		} {
			dir := repo(t, files)
			a := action(t, install(t, Options{Root: dir, Harnesses: codex}), "AGENTS.md")
			for _, want := range []string{override, "init does not write there", "by hand"} {
				if !strings.Contains(a.Note, want) {
					t.Errorf("the note does not say %q: %q", want, a.Note)
				}
			}
			// The note is about the two files, so a run that changes nothing repeats it.
			if again := action(t, install(t, Options{Root: dir, Harnesses: codex}), "AGENTS.md"); again.Action != ActionUnchanged || again.Note != a.Note {
				t.Errorf("second install reports %+v", again)
			}
			if got := readFile(t, dir, "AGENTS.override.md"); got != "local notes\n" {
				t.Errorf("AGENTS.override.md was changed: %q", got)
			}
		}
	})

	// Two names of one hard-linked file: while nothing is written they are one file and
	// the block is in it; a write parts them, and the one Codex reads keeps the old text.
	t.Run("a hard link to AGENTS.md", func(t *testing.T) {
		dir := repo(t, map[string]string{"AGENTS.md": "# Agents\n"})
		hardLink(t, dir, "AGENTS.md", "AGENTS.override.md")
		a := action(t, install(t, Options{Root: dir, Harnesses: codex}), "AGENTS.md")
		if a.Action != ActionUpdated || !strings.Contains(a.Note, override) || !strings.Contains(a.Note, "hard link") {
			t.Errorf("AGENTS.md reported as %+v, want updated with both notes: the write parted the two names", a)
		}
		if got := readFile(t, dir, "AGENTS.override.md"); got != "# Agents\n" {
			t.Errorf("AGENTS.override.md was written through its other name: %q", got)
		}

		dir = repo(t, map[string]string{"AGENTS.md": "# Agents\n\n" + AgentsBlock() + "\n"})
		hardLink(t, dir, "AGENTS.md", "AGENTS.override.md")
		if a := action(t, install(t, Options{Root: dir, Harnesses: codex}), "AGENTS.md"); a.Action != ActionUnchanged || a.Note != "" {
			t.Errorf("AGENTS.md reported as %+v, want unchanged without a note: the block is in the one file both names are", a)
		}
	})

	// A file system that ignores case knows the override file under other spellings too.
	t.Run("AGENTS.md is a link to it, spelt in another case", func(t *testing.T) {
		dir := repo(t, map[string]string{"AGENTS.override.md": "# Override\n"})
		if _, err := os.Stat(filepath.Join(dir, "agents.OVERRIDE.md")); err != nil {
			t.Skip("this file system tells names apart by case")
		}
		link(t, dir, "agents.OVERRIDE.md", "AGENTS.md")
		if a := action(t, install(t, Options{Root: dir, Harnesses: codex}), "AGENTS.md"); a.Action != ActionUpdated || strings.Contains(a.Note, override) {
			t.Errorf("AGENTS.md reported as %+v, want updated without the note about the override file", a)
		}
	})

	t.Run("a link that leads elsewhere", func(t *testing.T) {
		dir := repo(t, map[string]string{"AGENTS.md": "# Agents\n", "docs/override.md": "local notes\n"})
		link(t, dir, "docs/override.md", "AGENTS.override.md")
		if a := action(t, install(t, Options{Root: dir, Harnesses: codex}), "AGENTS.md"); !strings.Contains(a.Note, override) {
			t.Errorf("AGENTS.md reported as %+v, want the note: the override leads to another file", a)
		}
	})
}

// Copies of the block that stand right behind one another, the last of them without a
// final newline: taking the last one out takes the line ending before it too, and that
// one belongs to the block in front. The cuts go by what is left of the file, not by
// where the blocks once ended.
func TestCopiesOfTheBlockBehindOneAnother(t *testing.T) {
	earlier := begin + "\nan earlier text\n" + end
	crlf := strings.ReplaceAll(earlier, "\n", "\r\n")
	tests := []struct{ name, file, added, removed string }{
		{"two, the second unterminated", earlier + "\n" + earlier, AgentsBlock(), ""},
		{"three, the last unterminated", "Above.\n" + earlier + "\n" + earlier + "\n" + earlier, "Above.\n" + AgentsBlock(), "Above."},
		{"two with Windows line endings", "Above.\r\n\r\n" + crlf + "\r\n" + crlf, "Above.\r\n\r\n" + strings.ReplaceAll(AgentsBlock(), "\n", "\r\n"), "Above."},
		{"two, terminated", earlier + "\n" + earlier + "\n", AgentsBlock() + "\n", ""},
		{"two behind a byte-order mark", utf8Mark + earlier + "\n" + earlier, utf8Mark + AgentsBlock(), utf8Mark},
		{"the current block twice", AgentsBlock() + "\n" + AgentsBlock(), AgentsBlock(), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			added, dropped, err := addBlock(tt.file, AgentsBlock())
			if err != nil || added != tt.added || dropped != strings.Count(tt.file, begin)-1 {
				t.Errorf("addBlock: %q, %d dropped, %v\nwant %q", added, dropped, err, tt.added)
			}
			if removed, err := removeBlocks(tt.file); err != nil || removed != tt.removed {
				t.Errorf("removeBlocks: %q, %v\nwant %q", removed, err, tt.removed)
			}

			dir := repo(t, map[string]string{"AGENTS.md": tt.file})
			res := install(t, Options{Root: dir, Harnesses: []Harness{Codex}})
			if a := action(t, res, "AGENTS.md"); a.Action != ActionUpdated || !strings.Contains(a.Note, "held the block") {
				t.Errorf("install reports %+v, want updated with a note about the copies", a)
			}
			if got := readFile(t, dir, "AGENTS.md"); got != tt.added {
				t.Errorf("after install:\n%q\nwant:\n%q", got, tt.added)
			}
			write(t, dir, "AGENTS.md", tt.file, 0o644)
			remove(t, Options{Root: dir, Harnesses: []Harness{Codex}})
			if blank(tt.removed) {
				if _, err := os.Stat(filepath.Join(dir, "AGENTS.md")); err == nil {
					t.Errorf("after remove the file is still there: %q", readFile(t, dir, "AGENTS.md"))
				}
			} else if got := readFile(t, dir, "AGENTS.md"); got != tt.removed {
				t.Errorf("after remove:\n%q\nwant:\n%q", got, tt.removed)
			}
		})
	}
}

// Whatever a file holds, real markers and quoted ones, in any order: the block functions
// either refuse it, both in the same words, or add exactly one block, find it again, and
// take it out again; and taking several blocks out at once gives what taking them out
// one at a time gives.
func TestAgentsBlockOnRandomFilesWithMarkers(t *testing.T) {
	rnd := rand.New(rand.NewSource(42))
	block := AgentsBlock()
	earlier := begin + "\nan earlier text\n" + end
	pieces := []string{"# Title", "Text.", "", "  indented", "- item", "\t", "a `code` span", "<!-- note -->", "\r",
		"```", "```sh", "````", "~~~", "~~~~ text", "  ```", "    ```", "```a`b", "    " + begin, "\t" + end, "> " + begin,
		begin, end, "  " + begin, "   " + end, begin + "  ", end + "\t", block, earlier, earlier, strings.ReplaceAll(earlier, "\n", "\r\n"), "x" + begin, begin + "x"}
	endings := []string{"\n", "\n", "\r\n", "\n\n", "", "\r"}
	// oneAtATime takes blocks out from the back, finding them again after every cut,
	// until keep of them are left.
	oneAtATime := func(s string, keep int) string {
		for {
			blocks, err := findBlocks(s)
			if err != nil {
				t.Fatalf("findBlocks(%q) after a cut: %v", s, err)
			}
			if len(blocks) <= keep {
				return s
			}
			s = cutBlocks(s, blocks[len(blocks)-1:])
		}
	}
	accepted, several := 0, 0
	for i := range 60000 {
		var b strings.Builder
		if i%11 == 0 {
			b.WriteString(utf8Mark)
		}
		for range rnd.Intn(9) {
			b.WriteString(pieces[rnd.Intn(len(pieces))])
			b.WriteString(endings[rnd.Intn(len(endings))])
		}
		file := b.String()
		before, fence, findErr := scanBlocks(file)
		added, _, err := addBlock(file, block)
		_, removeErr := removeBlocks(file)
		if said(removeErr) != said(findErr) {
			t.Fatalf("%q: findBlocks says %v, removeBlocks %v", file, findErr, removeErr)
		}
		// Adding refuses one file more: one without a block that ends in a code block
		// which nothing closes, so that there is no place for the block.
		wantErr := findErr
		if findErr == nil && len(before) == 0 && fence > 0 {
			wantErr = &openFence{line: fence}
		}
		if said(err) != said(wantErr) {
			t.Fatalf("%q: addBlock says %v, want %v", file, err, wantErr)
		}
		if err != nil {
			continue
		}
		accepted++
		if blocks, err := findBlocks(added); err != nil || len(blocks) != 1 {
			t.Fatalf("after adding to %q there are %d blocks (%v):\n%q", file, len(blocks), err, added)
		}
		if again, dropped, err := addBlock(added, block); err != nil || again != added || dropped != 0 {
			t.Fatalf("adding twice to %q changed it (%v, %d dropped):\n%q\n%q", file, err, dropped, added, again)
		}
		back, err := removeBlocks(added)
		if err != nil {
			t.Fatalf("removing from %q: %v", added, err)
		}
		if left, err := findBlocks(back); err != nil || len(left) != 0 {
			t.Fatalf("after removing from %q there are %d blocks (%v):\n%q", added, len(left), err, back)
		}
		if len(before) == 0 && back != file {
			t.Fatalf("remove after add on %q gives %q", file, back)
		}
		if len(before) > 1 {
			several++
			if got, want := cutBlocks(file, before), oneAtATime(file, 0); got != want {
				t.Fatalf("all blocks cut from %q:\n%q\none at a time:\n%q", file, got, want)
			}
			if got, want := cutBlocks(file, before[1:]), oneAtATime(file, 1); got != want {
				t.Fatalf("all blocks but the first cut from %q:\n%q\none at a time:\n%q", file, got, want)
			}
		}
	}
	if accepted < 10000 || several < 300 {
		t.Errorf("only %d files were accepted and %d of them held several blocks: the test does not test much", accepted, several)
	}
}

// said is what an error says, for comparing two of them.
func said(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}

// A code block whose fence nothing closes runs to the end of the file: that is how
// Markdown shows it, and marker lines in it are text like any other in a code block.
// (They once counted as markers, so that a block appended below such a fence was found
// again; a person's quoted example there was then rewritten by install and deleted by
// remove.) Such a file has no place for the block, since the end of the file is inside
// the code block, and marker lines that stand in it may be an example or the block
// itself, below a fence someone forgot to close. So the file is left as it is, and the
// report names the fence.
func TestCodeBlockThatIsNeverClosed(t *testing.T) {
	codex := []Harness{Codex}
	example := "# Notes\n\nWhat init manages looks like this:\n\n```html\n" + begin + "\nmy own words about the block\n" + end + "\n"
	for name, tt := range map[string]struct {
		file   string
		line   int  // of the fence
		inside bool // marker lines stand in the code block
	}{
		"a quoted example":                           {example, 5, true},
		"the block itself below the fence":           {"Text.\n\n```sh\nmake\n\n" + AgentsBlock() + "\n", 3, true},
		"one marker only":                            {"~~~\n" + end + "\n", 1, true},
		"markers indented as code are none":          {"```\n        " + begin + "\n\t" + end + "\n", 1, false},
		"a block above the fence and markers in it":  {AgentsBlock() + "\n\n```\n" + begin + "\nx\n" + end + "\n", strings.Count(AgentsBlock(), "\n") + 3, true},
		"no markers":                                 {"Text.\n\n```sh\nmake\n", 3, false},
		"a fence that only a longer one could close": {"````\ncode\n```\n", 1, false},
		"a fence of tildes that backticks follow":    {"~~~\ncode\n```\n```\n", 1, false},
	} {
		t.Run(name, func(t *testing.T) {
			_, _, err := addBlock(tt.file, AgentsBlock())
			var fence *openFence
			if !errors.As(err, &fence) || fence.line != tt.line || fence.markers != tt.inside {
				t.Fatalf("addBlock: %v, want the fence on line %d", err, tt.line)
			}
			back, err := removeBlocks(tt.file)
			if tt.inside && (!errors.As(err, &fence) || fence.line != tt.line) || !tt.inside && (err != nil || back != tt.file) {
				t.Fatalf("removeBlocks: %q, %v", back, err)
			}

			dir := repo(t, map[string]string{"AGENTS.md": tt.file})
			res := install(t, Options{Root: dir, Harnesses: codex})
			a := action(t, res, "AGENTS.md")
			where := fmt.Sprintf("a code block that is never closed (its fence is on line %d)", tt.line)
			if a.Action != ActionSkipped || !strings.Contains(a.Note, where) || !strings.Contains(a.Note, "Close the code block, then run `bycatch init` again") {
				t.Errorf("install reports %+v, want skipped with the fence and what to do", a)
			}
			if again := action(t, install(t, Options{Root: dir, Harnesses: codex}), "AGENTS.md"); again != a {
				t.Errorf("second install reports %+v", again)
			}
			if got := readFile(t, dir, "AGENTS.md"); got != tt.file {
				t.Errorf("install changed the file: %q", got)
			}

			res = remove(t, Options{Root: dir, Harnesses: codex})
			a = action(t, res, "AGENTS.md")
			switch {
			case tt.inside && (a.Action != ActionSkipped || !strings.Contains(a.Note, where) || !strings.Contains(a.Note, "take it out by hand")):
				t.Errorf("remove reports %+v, want skipped with the fence and what to do", a)
			case !tt.inside && (a.Action != ActionUnchanged || a.Note != ""):
				t.Errorf("remove reports %+v, want unchanged", a)
			}
			if got := readFile(t, dir, "AGENTS.md"); got != tt.file {
				t.Errorf("remove changed the file: %q", got)
			}
			// The rest of the setup went, the project file included.
			if got := actions(res)[".bycatch.toml"]; got != ActionRemoved {
				t.Errorf("project file reported as %q, want removed", got)
			}
		})
	}

	// Once the fence is closed, the file is like any other: an example in the code
	// block stays, and the block is added below it and taken out again.
	dir := repo(t, map[string]string{"AGENTS.md": example + "```\n"})
	install(t, Options{Root: dir, Harnesses: codex})
	if got := readFile(t, dir, "AGENTS.md"); got != example+"```\n\n"+AgentsBlock()+"\n" {
		t.Errorf("after install:\n%s", got)
	}
	remove(t, Options{Root: dir, Harnesses: codex})
	if got := readFile(t, dir, "AGENTS.md"); got != example+"```\n" {
		t.Errorf("after remove:\n%s", got)
	}

	// A block above the fence is init's as ever, when no marker stands below the fence.
	dir = repo(t, map[string]string{"AGENTS.md": begin + "\nan earlier text\n" + end + "\n\n```sh\nmake\n"})
	if a := action(t, install(t, Options{Root: dir, Harnesses: codex}), "AGENTS.md"); a.Action != ActionUpdated {
		t.Errorf("install reports %+v, want updated", a)
	}
	if got := readFile(t, dir, "AGENTS.md"); got != AgentsBlock()+"\n\n```sh\nmake\n" {
		t.Errorf("after install:\n%s", got)
	}
	remove(t, Options{Root: dir, Harnesses: codex})
	if got := readFile(t, dir, "AGENTS.md"); got != "```sh\nmake\n" {
		t.Errorf("after remove:\n%s", got)
	}
}

// A file that holds the block many thousand times is still read and written once.
func TestManyCopiesOfTheBlock(t *testing.T) {
	const copies = 100000
	earlier := begin + "\nan earlier text\n" + end + "\n"
	for name, file := range map[string]string{
		"apart":              "# Notes\n\n" + strings.Repeat(earlier+"\n", copies),
		"behind one another": strings.TrimSuffix(strings.Repeat(earlier, copies), "\n"),
	} {
		started := time.Now()
		added, dropped, err := addBlock(file, AgentsBlock())
		if err != nil || dropped != copies-1 || strings.Count(added, begin) != 1 {
			t.Errorf("%s: addBlock: %d dropped, %v, %d blocks left", name, dropped, err, strings.Count(added, begin))
		}
		removed, err := removeBlocks(file)
		if err != nil || strings.Contains(removed, begin) || len(removed) > 16 {
			t.Errorf("%s: removeBlocks: %q, %v", name, removed, err)
		}
		if took := time.Since(started); took > 20*time.Second {
			t.Errorf("%s: %d copies took %s", name, copies, took)
		}
	}
}
