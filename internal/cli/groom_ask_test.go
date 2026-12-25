package cli

import (
	"encoding/binary"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

const askedList = `{"place":"docs/tasks.md:1","title":"A","result":"over","why":"built","change":1}
{"place":"docs/tasks.md:2","title":"B","result":"changes","to":"title: B2","why":"vague","was":"B","change":2}
{"place":"docs/tasks.md:3","title":"C","result":"over","why":"the app is gone","change":3}
{"place":"docs/tasks.md:4","title":"D","result":"stays"}
`

const askedChanges = `{"change":1,"title":"Close what is built","why":"The code has it.","lost":"nothing","proof":"code"}
{"change":2,"title":"Say B clearly","why":"Nobody understood it.","lost":"nothing"}
{"change":3,"title":"Drop the old app","why":"It is switched off.","lost":"the idea of C"}
{"undo":"Git has the old lines.","note":"Urgent: D."}
`

func askedShop(t *testing.T) *testCLI {
	t.Helper()
	x := healthOnLoop(t, rules.Choice{Kind: "task", Home: "markdown", Value: "docs/tasks.md"})
	x.Real = true
	healthWrite(t, x, "docs/tasks.md", "- **2026-09-02 · A**\n- **2026-09-03 · B**\n- **2026-09-04 · C**\n- **2026-09-05 · D**\n")
	healthWrite(t, x, "g.jsonl", askedList+askedChanges)
	return x
}

// Issue 136: a message for a phone, "yes to all but 3", only what got a yes, and a change taken
// back.
func TestCleanUpInTheChat(t *testing.T) {
	x := askedShop(t)
	msg := sortOK(t, x, "groom", "--ask", "g.jsonl")
	for _, want := range []string{"**Clean-up: 4 before, 2 after**\n", "1. **Close what is built** (1 item): The code has it.\n", "It is switched off. Closes: C.", "Lost: the idea of C.", "Nothing else should get lost.", `"yes to all but 3"`} {
		if !strings.Contains(msg, want) {
			t.Errorf("the message lacks %q:\n%s", want, msg)
		}
	}
	if out := sortOK(t, x, "groom", "--ask", "g.jsonl", "--show", "3"); !strings.Contains(out, "- C (docs/tasks.md:3) goes. the app is gone.") || strings.Contains(out, "built") {
		t.Errorf("--show 3:\n%s", out)
	}

	due := sortOK(t, x, "groom", "--count", "g.jsonl", "--yes", "1,2")
	for _, want := range []string{"yes to 1, 2; no to 3. 4 before, 3 after\n", "change these 2 items and nothing else", `"A"`, "to: title: B2", "--applied --yes 1,2"} {
		if !strings.Contains(due, want) {
			t.Errorf("what may change lacks %q:\n%s", want, due)
		}
	}
	if strings.Contains(due, `"C"`) {
		t.Errorf("C got a no:\n%s", due)
	}
	if r := x.run("groom", "--count", "g.jsonl", "--applied", "--yes", "1,2"); r.Code != api.ExitFindings {
		t.Errorf("before the change: exit %d\n%s", r.Code, r.Stdout)
	}
	// Whoever changes more than got a yes is told.
	healthWrite(t, x, "docs/tasks.md", "- **2026-09-03 · B2**\n- **2026-09-05 · D**\n")
	if r := x.run("groom", "--count", "g.jsonl", "--applied", "--yes", "1,2"); r.Code != api.ExitFindings || !strings.Contains(r.Stdout, `"C"`) {
		t.Errorf("C is gone without a yes: exit %d\n%s", r.Code, r.Stdout)
	}
	healthWrite(t, x, "docs/tasks.md", "- **2026-09-03 · B2**\n- **2026-09-04 · C**\n- **2026-09-05 · D**\n")
	sortFails(t, x, api.ExitUsage, "which got a yes", "groom", "--count", "g.jsonl", "--applied")
	done := sortOK(t, x, "groom", "--count", "g.jsonl", "--applied", "--yes", "1,2")
	if !strings.HasPrefix(done, "Done: 4 before, 3 after. Changed: 1, 2. Left as it was: 3. To undo one, say \"take back 1\".\nwhat stays is there") {
		t.Errorf("done:\n%s", done)
	}

	// A later session finds the list, and it reads like the one before.
	_, kept, _ := strings.Cut(strings.TrimSpace(done), "take a change back later: ")
	text, err := os.ReadFile(kept)
	if err != nil || !strings.Contains(string(text), `{"yes":"1,2"}`) || !strings.Contains(string(text), `"was":"B"`) {
		t.Fatalf("the kept list %q: %v\n%s", kept, err, text)
	}
	x.Fake.reply(api.OpGroom, api.GroomResult{Findings: []api.Finding{}})
	if out := sortOK(t, x, "groom"); !strings.Contains(out, kept) {
		t.Errorf("the guide does not name %s", kept)
	}
	if r := x.run("groom", "--count", kept, "--applied", "--yes", "1"); r.Code != api.ExitFindings {
		t.Errorf("2 is not taken back yet: exit %d\n%s", r.Code, r.Stdout)
	}
	healthWrite(t, x, "docs/tasks.md", "- **2026-09-03 · B**\n- **2026-09-04 · C**\n- **2026-09-05 · D**\n")
	if out := sortOK(t, x, "prime", "--caught"); !strings.Contains(out, "cleaned up from this computer: 4 items before, 3 after (on ") || !strings.Contains(out, "a fourth line") {
		t.Errorf("the week does not say what was cleaned:\n%s", out)
	}
	// Taking all of it back is no clean-up any more, and the week says so.
	x.Now = x.Now.Add(time.Minute)
	sortOK(t, x, "groom", "--count", kept, "--applied", "--yes", "1")
	if out := sortOK(t, x, "prime", "--caught"); strings.Count(out, "cleaned up from") != 1 {
		t.Errorf("one clean-up, told twice:\n%s", out)
	}
	healthWrite(t, x, "docs/tasks.md", "- **2026-09-02 · A**\n- **2026-09-03 · B**\n- **2026-09-04 · C**\n- **2026-09-05 · D**\n")
	x.Now = x.Now.Add(time.Minute)
	sortOK(t, x, "groom", "--count", kept, "--applied", "--yes", "none")
	if out := sortOK(t, x, "prime", "--caught"); strings.Contains(out, "cleaned up from") {
		t.Errorf("taken back, and still told:\n%s", out)
	}
}

// PowerShell on Windows writes UTF-16 with >, which is how the guide has the list written.
func TestAskReadsUTF16(t *testing.T) {
	x := askedShop(t)
	want := sortOK(t, x, "groom", "--ask", "g.jsonl")
	text := strings.Replace(askedList, `"why":"built"`, `"why":"größer 🙂"`, 1) + askedChanges
	for name, order := range map[string]binary.AppendByteOrder{"little": binary.LittleEndian, "big": binary.BigEndian} {
		var b []byte
		for _, u := range utf16.Encode([]rune("\ufeff" + strings.ReplaceAll(text, "\n", "\r\n"))) {
			b = order.AppendUint16(b, u)
		}
		healthWrite(t, x, "u.jsonl", string(b))
		if got := sortOK(t, x, "groom", "--ask", "u.jsonl"); got != want {
			t.Errorf("%s:\n%s", name, got)
		}
		if got := sortOK(t, x, "groom", "--ask", "u.jsonl", "--show", "1"); !strings.Contains(got, "größer 🙂") {
			t.Errorf("%s:\n%s", name, got)
		}
	}
}

// Set-Content of Windows PowerShell 5.1 writes the old code page.
func TestAskRefusesAnotherEncoding(t *testing.T) {
	x := askedShop(t)
	healthWrite(t, x, "old.jsonl", askedList+strings.Replace(askedChanges, "The code has it.", "Gr\xfcner Tee ist da.", 1))
	sortFails(t, x, api.ExitUsage, "line 5 has letters in another encoding", "groom", "--ask", "old.jsonl")
	sortFails(t, x, api.ExitUsage, "-Encoding utf8", "groom", "--prepared", "old.jsonl")
}

func TestAskIsHeldBack(t *testing.T) {
	x := askedShop(t)
	for says, text := range map[string]string{
		"missing from the results":  strings.SplitN(askedList, "\n", 2)[1] + askedChanges,
		"is not the number of a":    askedList,
		"`undo` is missing":         askedList + strings.Replace(askedChanges, `"undo":"Git has the old lines.",`, "", 1),
		"characters, and 130 fit":   askedList + strings.Replace(askedChanges, "It is switched off.", strings.Repeat("long ", 30), 1),
		"change 3: no item has its": strings.Replace(askedList, `"over","why":"the app is gone","change":3`, `"stays"`, 1) + askedChanges,
	} {
		healthWrite(t, x, "f.jsonl", text)
		if r := x.run("groom", "--ask", "f.jsonl"); r.Code != api.ExitFindings || !strings.Contains(r.Stdout, says) || strings.Contains(r.Stdout, "Answer in") {
			t.Errorf("%s: exit %d\n%s%s", says, r.Code, r.Stdout, r.Stderr)
		}
	}
	for says, args := range map[string][]string{
		"goes with --ask":     {"groom", "--show", "1"},
		"go with --count":     {"groom", "--yes", "1"},
		"does not go with":    {"groom", "--ask", "g.jsonl", "--yes", "1"},
		"no number of a":      {"groom", "--count", "g.jsonl", "--yes", "1,4"},
		"there is no change":  {"groom", "--ask", "g.jsonl", "--show", "4"},
		"the number of a cha": {"groom", "--ask", "g.jsonl", "--show", "x"},
	} {
		sortFails(t, x, api.ExitUsage, says, args...)
	}
}

// The scheduled run leaves the same message in the inbox.
func TestPreparedLeavesTheMessage(t *testing.T) {
	x := askedShop(t)
	healthWrite(t, x, "bad.jsonl", askedList+strings.Replace(askedChanges, `"lost":"the idea of C"`, `"lost":""`, 1))
	if r := x.run("groom", "--prepared", "bad.jsonl"); r.Code != api.ExitFindings || !strings.Contains(r.Stdout, "`lost` is missing") {
		t.Errorf("a change without its loss: exit %d\n%s", r.Code, r.Stdout)
	}
	healthWrite(t, x, "same.jsonl", strings.ReplaceAll(strings.ReplaceAll(askedList, `"over"`, `"stays"`), `"changes"`, `"stays"`))
	sortFails(t, x, api.ExitUsage, "nothing to ask", "groom", "--prepared", "same.jsonl")

	msg := sortOK(t, x, "groom", "--ask", "g.jsonl")
	sortOK(t, x, "groom", "--prepared", "g.jsonl")
	out := sortOK(t, x, "sort", "B-1")
	for _, line := range strings.Split(strings.TrimSpace(msg), "\n") {
		if !strings.Contains(out, line) {
			t.Errorf("the question lacks %q:\n%s", line, out)
		}
	}
}

// Windows PowerShell 5.1 made "Gr├╝ner Tee" of "Grüner Tee" with > FILE.
func TestListKeepsLettersOnWindows(t *testing.T) {
	line := []byte(`{"place":"docs/tasks.md:1","title":"Grüner Tee 茶 🍵","result":"stays"}`)
	got := groomListLine(line, "windows")
	if got != `{"place":"docs/tasks.md:1","title":"Gr\u00fcner Tee \u8336 \ud83c\udf75","result":"stays"}` {
		t.Errorf("on Windows: %s", got)
	}
	var a, b groomList
	if !a.take(got) || !b.take(string(line)) || a.results[0] != b.results[0] {
		t.Errorf("it reads as %+v, want %+v", a.results, b.results)
	}
	if got := groomListLine(line, "linux"); got != string(line) {
		t.Errorf("elsewhere: %s", got)
	}
}
