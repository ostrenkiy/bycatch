package core

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"strings"
	"testing"
	"unicode"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/store"
)

// DESIGN section 5, "Text that is stored": every operation rejects control characters in
// what it stores, with a usage error that names the field. Single-line fields accept no
// control character at all; multi-line fields accept newline and tab only, and a CRLF
// line end is stored as LF. A control character is Unicode category Cc: C0, DEL and C1.

// fieldRule says what kind of text an argument is.
type fieldRule struct {
	kind string
	// name is how an error names the field (for the two kinds of stored text), or why
	// the field is exempt.
	name string
}

const (
	// Stored as written: one line, no control character at all.
	singleLine = "single-line"
	// Stored as written: line breaks and tabs, no other control character.
	manyLines = "multi-line"
	// One of a few fixed words; anything else is a usage error, so nothing a caller
	// writes there is stored.
	word = "word"
	// Exempt from the rule, for the reason given.
	exempt = "exempt"
)

func oneLineField(name string) fieldRule { return fieldRule{singleLine, name} }
func textField(name string) fieldRule    { return fieldRule{manyLines, name} }

var (
	// An id is parsed into a number and never stored as text; one that does not parse
	// is a usage error of its own.
	idField = fieldRule{exempt, "an id: parsed into a number, never stored as text"}
	aWord   = fieldRule{word, ""}
)

// argumentFields classifies every string, *string and []string field of every
// operation's arguments. A field that is added to api.go fails the test below until it
// has a line here.
var argumentFields = map[string]fieldRule{
	"AddArgs.Title":     oneLineField("the title"),
	"AddArgs.Why":       textField("the why text"),
	"AddArgs.DoneWhen":  textField("a done-when"),
	"AddArgs.Parent":    idField,
	"AddArgs.Blocks":    idField,
	"AddArgs.BlockedBy": idField,
	"AddArgs.Related":   idField,
	"AddArgs.Labels":    oneLineField("a label"),
	"AddArgs.Paths":     oneLineField("a path"),
	"AddArgs.Keywords":  oneLineField("a keyword"),
	"AddArgs.For":       oneLineField("--for"),
	"AddArgs.While":     idField,
	"AddArgs.DupOf":     idField,

	"ClaimArgs.Task": idField,
	// A filter, not stored; checked like the labels it is compared with, so that a
	// label nobody could have stored is an error rather than an empty answer.
	"ClaimArgs.Labels": oneLineField("a label"),

	"ShowArgs.ID": idField,

	"NoteArgs.Task":       idField,
	"NoteArgs.Kind":       aWord,
	"NoteArgs.Body":       textField("the note"),
	"NoteArgs.LessonKind": aWord,
	"NoteArgs.Keywords":   oneLineField("a keyword"),
	"NoteArgs.Labels":     oneLineField("a label"),
	"NoteArgs.Paths":      oneLineField("a path"),
	"NoteArgs.Supersedes": idField,

	"UpdateArgs.Task":  idField,
	"UpdateArgs.Title": oneLineField("the title"),
	"UpdateArgs.Why":   textField("the why text"),
	// An id, or the word "none".
	"UpdateArgs.Parent":        idField,
	"UpdateArgs.AddDoneWhen":   textField("a done-when"),
	"UpdateArgs.AddBlocks":     idField,
	"UpdateArgs.DropBlocks":    idField,
	"UpdateArgs.AddBlockedBy":  idField,
	"UpdateArgs.DropBlockedBy": idField,
	"UpdateArgs.AddRelated":    idField,
	"UpdateArgs.DropRelated":   idField,
	"UpdateArgs.AddLabels":     oneLineField("a label"),
	// What is dropped is not stored, and is checked like what is added: a value that
	// could never have been stored is a mistake, not "nothing to drop".
	"UpdateArgs.DropLabels":   oneLineField("a label"),
	"UpdateArgs.AddPaths":     oneLineField("a path"),
	"UpdateArgs.DropPaths":    oneLineField("a path"),
	"UpdateArgs.AddKeywords":  oneLineField("a keyword"),
	"UpdateArgs.DropKeywords": oneLineField("a keyword"),
	"UpdateArgs.For":          oneLineField("--for"),

	"DoneArgs.Task":     idField,
	"DoneArgs.Outcome":  oneLineField("the outcome"),
	"DoneArgs.Evidence": textField("the evidence"),

	"ReopenArgs.Task":    idField,
	"ReopenArgs.Because": textField("the reason"),

	"CancelArgs.Task":      idField,
	"CancelArgs.Reason":    textField("the reason"),
	"CancelArgs.DupOf":     idField,
	"CancelArgs.For":       oneLineField("--for"),
	"CancelArgs.Confirmed": idField,

	"AskArgs.Task": idField,
	"AskArgs.Text": textField("the question"),
	"AskArgs.Kind": aWord,

	"AnswerArgs.Question": idField,
	"AnswerArgs.Text":     textField("the answer"),
	"AnswerArgs.For":      oneLineField("--for"),

	// A filter, as for claim.
	"ReadyArgs.Labels": oneLineField("a label"),

	"QueryArgs.SQL": {exempt, "the statement is run, not stored; SQLite reads control characters in it as white space or refuses them"},
	// The two hooks never fail a harness session over a word the harness chose. The
	// source is compared with "resume" and not stored. The reason is stored in the
	// release event, folded to one clean line of at most 40 characters
	// (TestSessionEndReasonIsStoredClean).
	"SessionStartArgs.Source": {exempt, "a word of the harness, compared and not stored"},
	"SessionEndArgs.Reason":   {exempt, "a word of the harness, stored folded to one clean line"},
}

// controlCharacters are samples of everything the rule calls a control character.
var controlCharacters = map[string]string{
	"NUL":                       "\x00",
	"backspace":                 "\b",
	"escape":                    "\x1b",
	"an escape sequence":        "\x1b[31m",
	"unit separator":            "\x1f",
	"DEL":                       "\x7f",
	"C1 padding (U+0080)":       "\u0080",
	"C1 next line (U+0085)":     "\u0085",
	"C1 CSI (U+009B)":           "\u009b",
	"C1 APC (U+009F)":           "\u009f",
	"vertical tab":              "\v",
	"form feed":                 "\f",
	"a carriage return alone":   "a\rb",
	"a carriage return at last": "\r",
}

// lineCharacters are what a multi-line field takes and a single-line field does not.
var lineCharacters = map[string]string{
	"a line break":                 "\n",
	"a tab":                        "\t",
	"a CRLF line end":              "\r\n",
	"a line separator (U+2028)":    "\u2028",
	"a paragraph separator (2029)": "\u2029",
}

// argumentTypes returns the argument type of every operation, from the table Dispatch
// itself decodes with.
func argumentTypes(t *testing.T) map[string]reflect.Type {
	t.Helper()
	out := map[string]reflect.Type{}
	for _, op := range api.Ops {
		spec, ok := ops[op]
		if !ok {
			t.Fatalf("operation %q is not in the table", op)
		}
		a, err := spec.decode(nil)
		if err != nil {
			t.Fatal(err)
		}
		out[op] = reflect.TypeOf(a).Elem()
	}
	return out
}

// textFields lists the fields of an argument type that hold text, and fails the test on
// a field of a kind this test does not know how to fill.
func textFields(t *testing.T, typ reflect.Type) []reflect.StructField {
	t.Helper()
	var out []reflect.StructField
	for i := 0; i < typ.NumField(); i++ {
		f := typ.Field(i)
		switch ft := f.Type; {
		case ft.Kind() == reflect.String,
			ft.Kind() == reflect.Pointer && ft.Elem().Kind() == reflect.String,
			ft.Kind() == reflect.Slice && ft.Elem().Kind() == reflect.String:
			out = append(out, f)
		case ft.Kind() == reflect.Bool, ft.Kind() == reflect.Int, ft.Kind() == reflect.Int64,
			ft.Kind() == reflect.Pointer && ft.Elem().Kind() == reflect.Int,
			ft.Kind() == reflect.Slice && ft.Elem().Kind() == reflect.Int:
			// Not text.
		default:
			t.Errorf("%s.%s has type %s, which this test cannot look inside: text in it would go unchecked", typ.Name(), f.Name, ft)
		}
	}
	return out
}

// withText returns a copy of the arguments with one field holding the given text: the
// field itself, or one more element of a list.
func withText(args any, field reflect.StructField, text string) any {
	v := reflect.New(reflect.TypeOf(args))
	v.Elem().Set(reflect.ValueOf(args))
	f := v.Elem().FieldByIndex(field.Index)
	switch f.Kind() {
	case reflect.String:
		f.SetString(text)
	case reflect.Pointer:
		f.Set(reflect.ValueOf(&text))
	case reflect.Slice:
		list := reflect.MakeSlice(f.Type(), 0, f.Len()+1)
		list = reflect.AppendSlice(list, f)
		f.Set(reflect.Append(list, reflect.ValueOf(text)))
	}
	return v.Elem().Interface()
}

// textWorld is a backlog in which every operation has arguments that work, one after
// the other: each operation that changes a task has a task of its own.
type textWorld struct {
	w                              *world
	agent                          *actor
	open, closed, doomed, lesson   string
	toUpdate, toFinish, toAskAbout string
	question                       string
}

func newTextWorld(t *testing.T) *textWorld {
	w := newWorld(t)
	a := w.agent("s1")
	tw := &textWorld{w: w, agent: a}
	tw.open = a.file("an open task", withLabels("ci"), withPaths("internal/auth"), withKeywords("flaky"))
	for _, held := range []*string{&tw.toUpdate, &tw.toFinish, &tw.toAskAbout} {
		*held = a.file("a task this session holds", withLabels("ci"), withPaths("internal/auth"), withKeywords("flaky"))
		a.claim(*held)
	}
	tw.closed = a.file("a task that is done")
	a.done(tw.closed)
	tw.doomed = a.file("a task to cancel")
	tw.question = a.ask(tw.open, "Which way?").Question.ID
	tw.lesson = ok[api.NoteResult](a, api.OpNote, api.NoteArgs{Kind: api.NoteLesson, LessonKind: api.LessonGotcha, Body: "a lesson"}).Lesson
	return tw
}

// valid returns arguments with which the operation succeeds, every text field in use.
func (tw *textWorld) valid(op string) any {
	title, why := "a new title", "a new why"
	switch op {
	case api.OpAdd:
		return api.AddArgs{Title: "a new task", Why: "because", DoneWhen: []string{"it works"}, Labels: []string{"ci"},
			Paths: []string{"internal/x"}, Keywords: []string{"word"}, For: "maria", Blocks: []string{tw.open}}
	case api.OpClaim:
		return api.ClaimArgs{Next: true, Labels: []string{"ci"}}
	case api.OpShow:
		return api.ShowArgs{ID: tw.open}
	case api.OpNote:
		return api.NoteArgs{Task: tw.open, Kind: api.NoteLesson, Body: "a lesson", LessonKind: api.LessonHowTo,
			Keywords: []string{"word"}, Labels: []string{"ci"}, Paths: []string{"internal/x"}, Supersedes: tw.lesson}
	case api.OpUpdate:
		return api.UpdateArgs{Task: tw.toUpdate, Title: &title, Why: &why, AddDoneWhen: []string{"one more"},
			AddLabels: []string{"new"}, DropLabels: []string{"ci"}, AddPaths: []string{"a/b"}, DropPaths: []string{"internal/auth"},
			AddKeywords: []string{"fresh"}, DropKeywords: []string{"flaky"}, Release: true, For: "maria"}
	case api.OpDone:
		return api.DoneArgs{Task: tw.toFinish, Outcome: "it works now", Evidence: "ran it"}
	case api.OpReopen:
		return api.ReopenArgs{Task: tw.closed, Because: "it does not work"}
	case api.OpCancel:
		return api.CancelArgs{Task: tw.doomed, Reason: "not needed", For: "maria"}
	case api.OpAsk:
		return api.AskArgs{Task: tw.toAskAbout, Text: "Is this right?", Kind: api.QuestionKindApproval}
	case api.OpAnswer:
		return api.AnswerArgs{Question: tw.question, Text: "that way", For: "maria"}
	case api.OpReady:
		return api.ReadyArgs{Labels: []string{"ci"}}
	case api.OpGroom:
		return api.GroomArgs{}
	case api.OpDigest:
		return api.DigestArgs{}
	case api.OpPrime:
		return api.PrimeArgs{}
	case api.OpQuery:
		return api.QueryArgs{SQL: "SELECT 1"}
	case api.OpExport:
		return api.ExportArgs{}
	case api.OpSessionStart:
		return api.SessionStartArgs{Source: "startup"}
	case api.OpSessionEnd:
		return api.SessionEndArgs{Reason: "other"}
	}
	tw.w.t.Fatalf("no arguments that work are known for %q: add them, and classify its text fields in argumentFields", op)
	return nil
}

// refuse runs an operation that must end in a usage error and leave the store as it was.
func (tw *textWorld) refuse(t *testing.T, op string, args any, before string) *api.Error {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	_, derr := tw.w.hub.Dispatch(context.Background(), testProject, op, tw.agent.meta, raw)
	var e *api.Error
	if !errors.As(derr, &e) {
		t.Errorf("%s with %s was accepted (%v)", op, cut(string(raw), 200), derr)
		return nil
	}
	checkError(t, op, e)
	if e.Code != api.CodeUsage {
		t.Errorf("%s with %s failed with %s (%s), want a usage error", op, cut(string(raw), 200), e.Code, e.Message)
		return nil
	}
	if after := tw.w.snapshot(); after != before {
		t.Fatalf("%s with %s was refused and changed the store:\n%s", op, cut(string(raw), 200), diffLines(before, after))
	}
	return e
}

func TestEveryStoredTextFieldRefusesControlCharacters(t *testing.T) {
	tw := newTextWorld(t)
	before := tw.w.snapshot()
	types := argumentTypes(t)

	seen := map[string]bool{}
	counts := map[string]int{}
	for _, op := range api.Ops {
		typ := types[op]
		base := tw.valid(op)
		if reflect.TypeOf(base) != typ {
			t.Fatalf("%s takes %s, and the arguments known to work are %T", op, typ, base)
		}
		for _, f := range textFields(t, typ) {
			key := typ.Name() + "." + f.Name
			seen[key] = true
			rule, ok := argumentFields[key]
			if !ok {
				t.Errorf("%s holds text and is not classified: say in argumentFields whether it is a single-line field, a multi-line field, a fixed word, or exempt and why", key)
				continue
			}
			counts[rule.kind]++
			if rule.kind == exempt {
				if rule.name == "" {
					t.Errorf("%s is exempt without a reason", key)
				}
				continue
			}
			samples := map[string]string{}
			for name, c := range controlCharacters {
				samples[name] = c
			}
			if rule.kind != manyLines {
				for name, c := range lineCharacters {
					samples[name] = c
				}
			}
			for what, c := range samples {
				// In the middle of the text: what stands at either end is white space
				// to trim, for some of them.
				text := "before" + c + "after"
				if strings.Contains(c, "a") {
					text = c
				}
				if what == "a carriage return at last" {
					text = "before\rafter\r\nlast"
				}
				e := tw.refuse(t, op, withText(base, f, text), before)
				if e == nil {
					t.Errorf("  (%s with %s)", key, what)
					continue
				}
				if rule.kind != word && !contains(e.Message, rule.name) {
					t.Errorf("%s with %s: the error %q does not name the field as %q", key, what, e.Message, rule.name)
				}
				// The message is itself fit to print: it names the character and does
				// not carry it.
				if !isOneLine(e.Message) || !isOneLine(strings.Join(e.Hints, " ")) {
					t.Errorf("%s with %s: the error carries the character: %q %q", key, what, e.Message, e.Hints)
				}
			}
		}
	}
	for key := range argumentFields {
		if !seen[key] {
			t.Errorf("argumentFields classifies %s, which no operation has", key)
		}
	}
	// The walk is not vacuous: the contract has this many fields of each kind today.
	if counts[singleLine] < 20 || counts[manyLines] < 10 || counts[word] != 3 || counts[exempt] < 25 {
		t.Errorf("fields walked by kind: %v", counts)
	}
	// And the arguments the walk started from do work: what was refused was refused for
	// the one character.
	for _, op := range api.Ops {
		raw, _ := json.Marshal(tw.valid(op))
		if _, err := tw.w.hub.Dispatch(context.Background(), testProject, op, tw.agent.meta, raw); err != nil {
			t.Errorf("%s with the arguments the walk starts from: %v", op, err)
		}
	}
	checkStoredText(t, tw.w)
}

// The caller's actor and session are single-line fields too: they are stored with every
// event and claim.
func TestCallerNamesRefuseControlCharacters(t *testing.T) {
	w := newWorld(t)
	w.agent("s1").file("task")
	before := w.snapshot()
	samples := map[string]string{}
	for name, c := range controlCharacters {
		samples[name] = c
	}
	for name, c := range lineCharacters {
		samples[name] = c
	}
	for what, c := range samples {
		text := "before" + c + "after"
		for field, meta := range map[string]api.Meta{
			"the actor":   {Actor: text, Kind: api.KindAgent, Session: "s1"},
			"the session": {Actor: "claude-code", Kind: api.KindAgent, Session: text},
		} {
			for _, op := range []string{api.OpAdd, api.OpReady, api.OpQuery, api.OpSessionEnd} {
				_, err := w.hub.Dispatch(context.Background(), testProject, op, meta, json.RawMessage(`{"title":"x","sql":"SELECT 1"}`))
				var e *api.Error
				if !errors.As(err, &e) || e.Code != api.CodeUsage || !contains(e.Message, field) || len(e.Hints) == 0 {
					t.Errorf("%s with %s in %s: %v, want a usage error that names it", op, what, field, err)
				} else if !isOneLine(e.Message) {
					t.Errorf("%s with %s in %s: the error carries the character: %q", op, what, field, e.Message)
				}
			}
		}
	}
	if after := w.snapshot(); after != before {
		t.Errorf("refused callers changed the store:\n%s", diffLines(before, after))
	}
	// The kind of actor is one of two words.
	_, err := w.hub.Dispatch(context.Background(), testProject, api.OpReady, api.Meta{Actor: "a", Kind: "agent\x1b", Session: "s"}, nil)
	var e *api.Error
	if !errors.As(err, &e) || e.Code != api.CodeUsage {
		t.Errorf("an actor kind with an escape character: %v", err)
	}
}

// Multi-line fields keep their line breaks and tabs, CRLF line ends are stored as LF,
// and surrounding white space goes. Single-line fields are trimmed and stored as written.
func TestStoredTextIsKeptAsWritten(t *testing.T) {
	w := newWorld(t)
	a, maria := w.agent("s1"), w.person("maria")
	const given = "  first line\r\nsecond\tcolumn\r\n\r\n\tindented — ünïcödé ✓ \u2028separated\r\n  "
	const stored = "first line\nsecond\tcolumn\n\n\tindented — ünïcödé ✓ \u2028separated"

	res := a.add(api.AddArgs{Title: "  Fix the “flaky” login test — ünïcödé ✓  ", Why: given, DoneWhen: []string{given, "plain"},
		Labels: []string{" ci "}, Paths: []string{"internal/auth/login_test.go"}, Keywords: []string{"naïve"}, For: " Мария Иванова "})
	task := res.Created.ID
	a.claim(task)
	note := a.note(task, given).NoteID
	lesson := ok[api.NoteResult](a, api.OpNote, api.NoteArgs{Kind: api.NoteLesson, LessonKind: api.LessonGotcha, Body: given}).NoteID
	question := a.ask(task, given).Question.ID
	ok[api.AnswerResult](maria, api.OpAnswer, api.AnswerArgs{Question: question, Text: given})
	a.claim(task)
	ok[api.DoneResult](a, api.OpDone, api.DoneArgs{Task: task, Outcome: "  it passes 50 runs  ", Evidence: given})
	evidence := w.one(`SELECT evidence FROM task WHERE id = ?`, num(task))
	a.reopen(task, given)
	a.update(api.UpdateArgs{Task: task, Why: ptr(given + "more"), AddDoneWhen: []string{given + "more"}})
	other := a.file("to cancel")
	a.cancel(other, given)

	for what, got := range map[string]string{
		"the title":             w.one(`SELECT title FROM task WHERE id = ?`, num(task)),
		"--for":                 w.one(`SELECT origin_for FROM task WHERE id = ?`, num(task)),
		"a label":               w.one(`SELECT value FROM tag WHERE task_id = ? AND kind = 'label'`, num(task)),
		"the outcome":           w.one(`SELECT json_extract(data, '$.outcome') FROM event WHERE task_id = ? AND op = 'done'`, num(task)),
		"a done-when":           w.one(`SELECT text FROM criterion WHERE task_id = ? AND pos = 1`, num(task)),
		"a done-when added":     w.one(`SELECT text FROM criterion WHERE task_id = ? AND pos = 3`, num(task)),
		"the note":              w.one(`SELECT body FROM note WHERE id = ?`, note),
		"the lesson":            w.one(`SELECT body FROM note WHERE id = ?`, lesson),
		"the lesson's row":      w.one(`SELECT body FROM lesson_search WHERE rowid = ?`, lesson),
		"the question":          w.one(`SELECT text FROM question WHERE id = ?`, num(question)),
		"the answer":            w.one(`SELECT answer FROM question WHERE id = ?`, num(question)),
		"the evidence":          evidence,
		"the reason to reopen":  w.one(`SELECT body FROM note WHERE task_id = ? AND kind = 'problem'`, num(task)),
		"the reason in the log": w.one(`SELECT json_extract(data, '$.because') FROM event WHERE task_id = ? AND op = 'reopen'`, num(task)),
		"the why text":          w.one(`SELECT why FROM task WHERE id = ?`, num(task)),
		"the why in the index":  w.one(`SELECT why FROM task_search WHERE rowid = ?`, num(task)),
		"the reason to cancel":  w.one(`SELECT json_extract(data, '$.reason') FROM event WHERE task_id = ? AND op = 'cancel'`, num(other)),
	} {
		want := stored
		switch what {
		case "the title":
			want = "Fix the “flaky” login test — ünïcödé ✓"
		case "--for":
			want = "Мария Иванова"
		case "a label":
			want = "ci"
		case "the outcome":
			want = "it passes 50 runs"
		case "a done-when added", "the why text", "the why in the index":
			want = stored + "\r\n  more"
			want = strings.ReplaceAll(want, "\r\n", "\n")
		}
		if got != want {
			t.Errorf("%s is stored as %q, want %q", what, got, want)
		}
	}
	// A text of nothing but white space and line ends is empty, as before.
	fails(a, api.OpNote, api.NoteArgs{Task: task, Body: " \r\n\t\r\n "}, api.CodeUsage)
	fails(a, api.OpAdd, api.AddArgs{Title: "x", DoneWhen: []string{"\r\n"}}, api.CodeUsage)
	// A summary of a text of several lines is still one line.
	for _, s := range w.rows(`SELECT summary FROM event ORDER BY id`) {
		if !isOneLine(s) {
			t.Errorf("summary %q", s)
		}
	}
	checkStoredText(t, w)
}

// The reason a harness gives for the end of a session is stored with the release, as one
// clean line, and never fails the hook.
func TestSessionEndReasonIsStoredClean(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	task := a.file("task")
	a.claim(task)
	res := ok[api.SessionEndResult](a, api.OpSessionEnd, api.SessionEndArgs{Reason: "prompt\x1b[31m_input\r\nexit\u009b\x00 " + strings.Repeat("x", 100)})
	if len(res.Released) != 1 {
		t.Fatalf("released %+v", res.Released)
	}
	got := w.one(`SELECT json_extract(data, '$.hook') FROM event WHERE task_id = ? AND op = 'release'`, num(task))
	if !isOneLine(got) || !strings.HasPrefix(got, "prompt [31m_input exit xxx") || len([]rune(got)) != 40 {
		t.Errorf("the stored reason is %q", got)
	}
	// A source the hook does not know, whatever it holds, starts the session all the same.
	ok[api.PrimeResult](a, api.OpSessionStart, api.SessionStartArgs{Source: "re\x1bsume\n"})
	checkStoredText(t, w)
}

// isControl is Unicode's category Cc, written out.
func TestIsControlIsCategoryCc(t *testing.T) {
	n := 0
	for r := rune(0); r <= unicode.MaxRune; r++ {
		if isControl(r) != unicode.Is(unicode.Cc, r) {
			t.Fatalf("isControl(%U) = %v, and Unicode says %v", r, isControl(r), unicode.Is(unicode.Cc, r))
		}
		if isControl(r) {
			n++
		}
	}
	if n != 65 {
		t.Errorf("%d control characters, want the 65 of C0, DEL and C1", n)
	}
	// The messages name what they found without printing it.
	for r, want := range map[rune]string{'\n': "a line break", '\t': "a tab", 0x1b: "an escape character (U+001B)",
		0: "a NUL character (U+0000)", 0x9b: "the control character U+009B", 0x2028: "a line separator (U+2028)", '\r': "a carriage return (U+000D)"} {
		if got := runeName(r); got != want {
			t.Errorf("runeName(%U) = %q, want %q", r, got, want)
		}
	}
}

// storedTextColumns is every column of the store that holds text someone wrote, with
// whether it may span lines. A column added to the schema belongs here.
var storedTextColumns = []struct {
	table, column string
	lines         bool
}{
	{"task", "title", false}, {"task", "why", true}, {"task", "origin_actor", false}, {"task", "origin_for", false},
	{"task", "origin_session", false}, {"task", "claim_session", false}, {"task", "claim_actor", false},
	{"task", "outcome", false}, {"task", "evidence", true}, {"task", "closed_by", false},
	{"criterion", "text", true}, {"tag", "value", false}, {"note_tag", "value", false},
	{"note", "body", true}, {"note", "actor", false}, {"note", "session", false},
	{"question", "text", true}, {"question", "answer", true}, {"question", "asked_actor", false},
	{"question", "asked_session", false}, {"question", "answered_actor", false}, {"question", "answered_for", false},
	{"event", "actor", false}, {"event", "session", false}, {"event", "summary", false},
	// JSON: a control character inside a string is written as an escape.
	{"event", "data", false},
	{"task_search", "title", false}, {"task_search", "why", true}, {"task_search", "tags", false},
	{"lesson_search", "body", true}, {"lesson_search", "tags", false},
}

// checkStoredText reads every text the store holds and holds it to the rule: whatever
// the operations were given, nothing with a control character got in.
func checkStoredText(t testing.TB, w *world) {
	t.Helper()
	ctx := context.Background()
	bad := 0
	err := w.store().Read(ctx, func(q store.Queryer) error {
		for _, c := range storedTextColumns {
			rows, err := q.QueryContext(ctx, `SELECT `+c.column+` FROM `+c.table+` WHERE `+c.column+` IS NOT NULL`)
			if err != nil {
				return err
			}
			for rows.Next() {
				var v string
				if err := rows.Scan(&v); err != nil {
					rows.Close()
					return err
				}
				clean := v
				if c.lines {
					clean = strings.NewReplacer("\n", "", "\t", "", "\u2028", "", "\u2029", "").Replace(v)
				}
				if !isOneLine(clean) && bad < 10 {
					bad++
					t.Errorf("%s.%s holds %q", c.table, c.column, cut(v, 200))
				}
			}
			if err := rows.Close(); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The list above names every text column the schema has.
func TestStoredTextColumnsCoverTheSchema(t *testing.T) {
	w := newWorld(t)
	listed := map[string]bool{}
	for _, c := range storedTextColumns {
		listed[c.table+"."+c.column] = true
	}
	// Columns that hold one of a few fixed words, written by the tool.
	words := set("task.status", "task.origin_kind", "tag.kind", "link.kind", "note.kind", "note.lesson_kind", "note.actor_kind",
		"note_tag.kind", "question.kind", "question.status", "question.source", "question.asked_kind", "event.actor_kind", "event.op")
	var missing []string
	for _, table := range []string{"task", "criterion", "tag", "link", "note", "note_tag", "question", "event", "suspect"} {
		for _, r := range w.rows(`SELECT name, type FROM pragma_table_info(?)`, table) {
			name, typ, _ := strings.Cut(r, "|")
			if key := table + "." + name; typ == "TEXT" && !listed[key] && !words[key] {
				missing = append(missing, key)
			}
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("text columns that checkStoredText does not read: %v", missing)
	}
	if n := w.count(`SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name NOT LIKE '%\_search\_%' ESCAPE '\' AND name NOT LIKE 'sqlite\_%' ESCAPE '\'`); n != 11 {
		t.Errorf("the schema has %d tables; the list of tables here was written for 11", n)
	}
}

// Decided with the design owner: every stored text can be read back with query, whose
// values, and the whole rows it sorts, are at most store.QueryValueLimit (1 MiB), so
// that SELECT * on any view works whatever was written. A multi-line field holds at
// most 256 KiB, which leaves room for a row of several; one over that is a usage error
// that names the field and the limit. Single-line fields had no limit before; they hold at most 1000 characters.
// What the engine derives from such texts (a merge note, an event's data) is cut to the
// limit, with the cut mark, and the operation goes through.

// atLimit returns a multi-line text of exactly n bytes, with line breaks and tabs in it
// so that its JSON encoding is longer than the text.
func atLimit(n int) string {
	body := strings.Repeat("a\n\tb", n/4+1)
	return "x" + body[:n-2] + "x"
}

// lineAtLimit is a single-line text of n characters, each two bytes long: the limit
// counts characters.
func lineAtLimit(n int) string { return strings.Repeat("é", n) }

func TestEveryStoredTextFieldHasASizeLimit(t *testing.T) {
	tw := newTextWorld(t)
	before := tw.w.snapshot()
	types := argumentTypes(t)
	checked := map[string]int{}
	for _, op := range api.Ops {
		typ := types[op]
		base := tw.valid(op)
		for _, f := range textFields(t, typ) {
			key := typ.Name() + "." + f.Name
			rule := argumentFields[key]
			var text, limit string
			switch rule.kind {
			case singleLine:
				text, limit = lineAtLimit(maxLineChars+1), "1000"
			case manyLines:
				text, limit = atLimit(storedTextLimit+1), "256 KiB"
			case word:
				text = strings.Repeat("w", maxLineChars+1)
			default:
				continue
			}
			checked[rule.kind]++
			e := tw.refuse(t, op, withText(base, f, text), before)
			if e == nil {
				t.Errorf("  (%s over the limit)", key)
				continue
			}
			if rule.kind == word {
				continue
			}
			if !contains(e.Message, rule.name) || !contains(e.Message, limit) {
				t.Errorf("%s over the limit: the error %q does not name the field as %q and the limit %s", key, e.Message, rule.name, limit)
			}
			if len(e.Message)+len(strings.Join(e.Hints, "")) > 1000 {
				t.Errorf("%s over the limit: the error carries the text (%d bytes)", key, len(e.Message))
			}
		}
	}
	if checked[singleLine] < 20 || checked[manyLines] < 10 || checked[word] != 3 {
		t.Errorf("fields checked by kind: %v", checked)
	}
}

// Every operation goes through with each of its text fields at the limit, and what it
// stored, its own texts and the texts it derived, can all be read back with query.
func TestStoredTextAtTheLimitCanBeQueried(t *testing.T) {
	types := argumentTypes(t)
	for _, op := range api.Ops {
		tw := newTextWorld(t)
		args := tw.valid(op)
		for _, f := range textFields(t, types[op]) {
			switch argumentFields[types[op].Name()+"."+f.Name].kind {
			case singleLine:
				args = withText(args, f, lineAtLimit(maxLineChars))
			case manyLines:
				args = withText(args, f, atLimit(storedTextLimit))
			}
		}
		raw, err := json.Marshal(args)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := tw.w.hub.Dispatch(context.Background(), testProject, op, tw.agent.meta, raw); err != nil {
			t.Errorf("%s with every text at the limit: %v", op, err)
			continue
		}
		checkStoredSizes(t, tw.w, op)
	}
}

// What the engine writes on its own from texts at the limit is cut to fit, visibly.
func TestDerivedTextIsCutToTheLimit(t *testing.T) {
	w := newWorld(t)
	a := w.agent("s1")
	big := atLimit(storedTextLimit)

	// The note a merge writes on the survivor: "merged T-2: <title> — <why>".
	survivor := a.file("Fix the login test")
	merged := a.file("Login test fails randomly", withWhy(big))
	a.merge(merged, survivor)
	body := w.one(`SELECT body FROM note WHERE task_id = ? AND auto = 1 AND kind = 'progress'`, num(survivor))
	if len(body) > storedTextLimit || !strings.HasPrefix(body, "merged "+merged+": Login test fails randomly — x") || !strings.HasSuffix(body, cutMark) {
		t.Errorf("merge note: %d bytes, %q…%q", len(body), cut(body, 60), body[max(len(body)-20, 0):])
	}

	// The note add --dup-of writes: whom it was reported for stays when the why is cut.
	res := a.add(api.AddArgs{Title: "Login is flaky", Why: big, For: "maria", DupOf: survivor})
	body = w.one(`SELECT body FROM note WHERE id = ?`, res.Noted.NoteID)
	if len(body) > storedTextLimit || !strings.HasSuffix(body, cutMark+" (reported for maria)") {
		t.Errorf("folded report: %d bytes, ends %q", len(body), body[max(len(body)-40, 0):])
	}

	// Event data: an update that replaces a why at the limit and adds a criterion at the
	// limit records both, cut; the criterion numbers it records still read back.
	task := a.file("Rewrite the importer", withWhy(big))
	a.update(api.UpdateArgs{Task: task, Why: ptr(atLimit(storedTextLimit - 1)), AddDoneWhen: []string{big}})
	data := w.one(`SELECT data FROM event WHERE task_id = ? AND op = 'update'`, num(task))
	var d updateData
	if err := json.Unmarshal([]byte(data), &d); err != nil {
		t.Fatalf("update event data does not decode: %v", err)
	}
	if len(data) > storedTextLimit || !strings.Contains(data, cutMark) || !equal(d.Changed, []string{"why", "done-when"}) ||
		len(d.CriteriaAdded) != 1 || d.CriteriaAdded[0] != 2 {
		t.Errorf("update event: %d bytes, changed %v, criteria added %v", len(data), d.Changed, d.CriteriaAdded)
	}
	a.update(api.UpdateArgs{Task: task, DropDoneWhen: []int{2}})
	a.update(api.UpdateArgs{Task: task, DropDoneWhen: []int{2}}) // a retry: number 2 is known as dropped

	// Done with evidence at the limit, then reopen with a reason at the limit: each
	// event carries the long texts, cut.
	a.claim(task)
	ok[api.DoneResult](a, api.OpDone, api.DoneArgs{Task: task, Outcome: lineAtLimit(maxLineChars), Evidence: big})
	// A row with a why and an evidence at the limit still sorts whole.
	checkStoredSizes(t, w, "done with a long why and evidence")
	a.reopen(task, big)
	for _, op := range []string{"done", "reopen"} {
		data := w.one(`SELECT data FROM event WHERE task_id = ? AND op = ?`, num(task), op)
		if len(data) > storedTextLimit || !strings.Contains(data, cutMark) {
			t.Errorf("%s event: %d bytes", op, len(data))
		}
	}
	// The outcome, short beside the evidence, is kept whole.
	if got := w.one(`SELECT json_extract(data, '$.outcome') FROM event WHERE task_id = ? AND op = 'done'`, num(task)); got != lineAtLimit(maxLineChars) {
		t.Errorf("the outcome in the done event was cut to %d bytes", len(got))
	}
	checkStoredSizes(t, w, "the derived texts")
}

// checkStoredSizes holds a store to the limit: no text column holds more than query can
// read, every event's data is JSON, and every view and full-text table reads whole,
// ready too, whose ORDER BY sorts whole rows of tasks.
func checkStoredSizes(t *testing.T, w *world, after string) {
	t.Helper()
	for _, c := range storedTextColumns {
		if n := w.count(`SELECT count(*) FROM `+c.table+` WHERE length(CAST(`+c.column+` AS BLOB)) > ?`, storedTextLimit); n != 0 {
			t.Errorf("after %s: %s.%s holds %d values over the limit", after, c.table, c.column, n)
		}
	}
	if n := w.count(`SELECT count(*) FROM event WHERE NOT json_valid(data)`); n != 0 {
		t.Errorf("after %s: %d events whose data is not JSON", after, n)
	}
	a := w.agent("reader")
	views := strings.Split(strings.ReplaceAll(queryViews, " and ", ", "), ", ")
	var stmts []string
	for _, v := range append(views, "task_search", "lesson_search") {
		stmts = append(stmts, "SELECT * FROM "+v)
	}
	// Statements that sort whole rows, the widest ones included.
	stmts = append(stmts, "SELECT * FROM tasks ORDER BY title", "SELECT * FROM notes ORDER BY created_at, body",
		"SELECT * FROM events ORDER BY summary")
	for _, sql := range stmts {
		if _, e := call[api.QueryResult](a, api.OpQuery, api.QueryArgs{SQL: sql, Limit: 1000}); e != nil {
			t.Errorf("after %s: %s: %s", after, sql, e.Message)
		}
	}
}
