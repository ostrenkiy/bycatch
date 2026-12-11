package rank

import (
	"reflect"
	"testing"
)

// sameTitle is the one reason a match has when the report repeats a stored title.
var sameTitleReason = []string{"same title"}

// A report whose title says the same as a stored task's title is stopped, whatever the
// title is made of: a sentence, one concept, nothing but words the ranker drops, or no
// word at all. It is stopped by every task that carries the title, however many do,
// although each copy makes the words of the title look commoner.
func TestSameTitleIsStopped(t *testing.T) {
	for _, title := range []string{
		"Fix flaky login test",
		"CSV export times out for accounts with more than 50k rows",
		"TestParseConfig fails on windows-latest: path separator",
		"Dark mode",    // one concept
		"Pagination",   // one word
		"Fix it",       // only words that every report uses
		"Clean up",     // a filing verb
		"Make it work", // the same, three of them
		"Timeouts",     // one common symptom
		"???",          // not a word at all
		"🔥",
		"404",
		"x² speedup",
		"C++ build",
		"getURLs v1.10",
		"Naïve façade",
		"Привет, мир",
		"हिंदी शीर्षक",
		"日本語のタイトル",
		"Return -1",             // a sign that belongs to its number
		"Allow a != b",          // an operator between two words
		"> > > > > x",           // more signs than the index is asked for words
		"<= >= == != threshold", // the same, as operators
		"\xff\xfe",              // no valid text at all
		"5\xb5m",                // a stray byte inside a word
	} {
		for _, copies := range []int{1, 3} {
			db := newStore(t)
			var stored []int64
			for i := 0; i < copies; i++ {
				stored = append(stored, addTask(t, db, testTask{Title: title}))
			}
			ms := duplicates(t, db, Draft{Title: title})
			if !reflect.DeepEqual(ids(ms), stored) {
				t.Errorf("%q filed again in a store of %d: matches %v, want %v", title, copies, ids(ms), stored)
				continue
			}
			for _, m := range ms {
				if !m.Strong || m.Score != 1 || !reflect.DeepEqual(m.Reasons, sameTitleReason) {
					t.Errorf("%q filed again in a store of %d: %+v", title, copies, m)
				}
			}
		}
	}
}

// Case, spacing and punctuation do not make another title; another word does.
func TestSameTitleIsTheSameWords(t *testing.T) {
	db := newStore(t)
	stored := map[string]int64{}
	for _, title := range []string{"Dark mode", "Fix it", "Bump lodash to 4.17.21 (security advisory)", "Add --json output to the status command", "C++ build"} {
		stored[title] = addTask(t, db, testTask{Title: title})
	}
	for title, reports := range map[string][]string{
		"Dark mode": {"dark mode", "DARK MODE", "  Dark   mode  ", "Dark mode.", `"Dark mode"`, "Dark-mode", "dark_mode", "Dark mode!!!", "dark/mode"},
		"Fix it":    {"fix it", "FIX IT!", "Fix it.", "fix: it", " fix  it "},
		"Bump lodash to 4.17.21 (security advisory)": {"bump lodash to 4.17.21: security advisory", "Bump Lodash to 4.17.21 - Security Advisory"},
		"Add --json output to the status command":    {"add JSON output to the `status` command", "Add json output to the status command."},
		"C++ build": {"c++ build", "C++: build!"},
	} {
		for _, report := range reports {
			m := find(duplicates(t, db, Draft{Title: report}), stored[title])
			if !m.Strong || !reflect.DeepEqual(m.Reasons, sameTitleReason) {
				t.Errorf("%q against %q: %+v", report, title, m)
			}
		}
	}
	for _, report := range []string{
		"Dark mode toggle", "Dark modes", "Darkmode", "Mode dark", "Fix them", "Fix it now", "It fix",
		"Bump lodash to 4.17.2 (security advisory)", "Add --json output to the stats command", "", "  ", "?",
		"C# build", "C build",
	} {
		for _, m := range duplicates(t, db, Draft{Title: report}) {
			if m.Strong || reflect.DeepEqual(m.Reasons, sameTitleReason) {
				t.Errorf("%q is not the title of task %d: %+v", report, m.TaskID, m)
			}
		}
	}
}

// The same title is found among any number of tasks that share its words, where the
// search reads only the best thirty: by the tasks that merely begin with it, and by the
// tasks that only use the same words.
func TestSameTitleAmongCommonWords(t *testing.T) {
	db := newStore(t)
	first := addTask(t, db, testTask{Title: "Module test"})
	var copies []int64
	tx, err := db.Begin()
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 300; i++ {
		copies = append(copies, addTask(t, tx, testTask{Title: "Add test for module"}))
	}
	if err := tx.Commit(); err != nil {
		t.Fatal(err)
	}
	last := addTask(t, db, testTask{Title: "Add test"})
	for report, want := range map[string]int64{"module test": first, "add test": last, "Add: test.": last} {
		ms := duplicates(t, db, Draft{Title: report})
		if len(ms) == 0 || ms[0].TaskID != want || !ms[0].Strong || !reflect.DeepEqual(ms[0].Reasons, sameTitleReason) {
			t.Errorf("%q: want task %d first and strong, got %+v", report, want, ms)
		}
		for _, m := range ms[min(1, len(ms)):] {
			if m.Strong {
				t.Errorf("%q also stopped by task %d: %+v", report, m.TaskID, m)
			}
		}
	}
	// Three hundred tasks carry this title. The report is stopped by some of them, the
	// oldest first; it is not answered with all three hundred.
	ms := duplicates(t, db, Draft{Title: "Add test for module"})
	if len(ms) < resultLimit || len(ms) > sameLimit+searchLimit || ms[0].TaskID != copies[0] {
		t.Fatalf("a title that 300 tasks carry: %d matches, first %+v", len(ms), ms[:min(1, len(ms))])
	}
	for _, m := range ms {
		if !m.Strong || !reflect.DeepEqual(m.Reasons, sameTitleReason) {
			t.Errorf("task %d carries the title: %+v", m.TaskID, m)
		}
	}
}

// The same title makes a candidate only of a task that may be compared at all.
func TestSameTitleInsideTheWindow(t *testing.T) {
	for _, title := range []string{"Fix it", "Dark mode", "???"} {
		db := newStore(t)
		open := addTask(t, db, testTask{Title: title})
		active := addTask(t, db, testTask{Title: title, Status: "active"})
		closedLately := addTask(t, db, testTask{Title: title, Status: "done", ClosedAt: testNow.AddDate(0, 0, -3)})
		addTask(t, db, testTask{Title: title, Status: "done", ClosedAt: testNow.AddDate(0, 0, -90)})
		addTask(t, db, testTask{Title: title, Status: "canceled", ClosedAt: testNow.AddDate(0, 0, -1), DupOf: open})
		self := addTask(t, db, testTask{Title: title})
		ms := duplicates(t, db, Draft{Title: title, Exclude: self})
		if want := []int64{open, active, closedLately}; !reflect.DeepEqual(ids(ms), want) {
			t.Errorf("%q: considered %v, want %v: open, active and recently closed, not old, merged or excluded", title, ids(ms), want)
		}
		for _, m := range ms {
			if !m.Strong {
				t.Errorf("%q: task %d: %+v", title, m.TaskID, m)
			}
		}
	}
}

func TestWording(t *testing.T) {
	for in, want := range map[string]string{
		"Fix flaky login test":        "fix flaky login test",
		"  Dark   MODE.  ":            "dark mode",
		"dark-mode":                   "dark mode",
		"Bump lodash to 4.17.21 (v2)": "bump lodash to 4 17 21 v2",
		"loginHandler":                "loginhandler",
		"Café ÜBER":                   "cafe uber",
		"x² speedup":                  "x² speedup",
		"C++ and C# builds, +1 #42":   "c++ and c# builds +1 42",
		"cafe\u0301":                  "cafe",
		"\uff26\uff49\uff58 it":       "fix it",
		"Return -1, not 1":            "return -1 not 1",
		"re-run --json a - b":         "re run json a b",
		"a != b; x<y; !ok; done!":     "a != b x<y !ok done",
		"5\xb5m":                      "5\xb5m",
		"???":                         "???",
		" ?  ":                        "?",
		"":                            "",
		"   ":                         "",
	} {
		if got := wording(in); got != want {
			t.Errorf("wording(%q) = %q, want %q", in, got, want)
		}
	}
}
