package rules

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// The preset is the eight kinds of the master doc. The four whose home depends on the tools
// of a project have none: nobody but a person of the project can say it. They are in the file and not in the code: this test is the one place
// that spells them.
func TestPresetIsTheEightKinds(t *testing.T) {
	r, err := Parse(Preset(), "preset")
	if err != nil {
		t.Fatalf("the preset does not parse: %v", err)
	}
	want := []struct {
		name, home, path string
		doneWhen         bool
	}{
		{"task", HomeUndecided, "", true},
		{"question", HomeBuffer, "", false},
		{"idea", HomeUndecided, "", false},
		{"decision", HomeUndecided, "", false},
		{"rule", HomeAgent, "", false},
		{"procedure", HomeAgent, "", false},
		{"fact", HomeUndecided, "", false},
		{"plan", HomeAgent, "", false},
	}
	if len(r.Kinds) != len(want) {
		t.Fatalf("the preset has %d kinds: %v", len(r.Kinds), r.KindNames())
	}
	for i, w := range want {
		k := r.Kinds[i]
		if k.Name != w.name || k.Home != w.home || k.Set["path"] != w.path || k.NeedsDoneWhen() != w.doneWhen {
			t.Errorf("kind %d is %+v, want %+v", i, k, w)
		}
		if k.Is == "" || k.Lifetime == "" {
			t.Errorf("%s says not what it is or how long it lives: %+v", k.Name, k)
		}
		if (k.Home == HomeAgent) != (k.Place != "") {
			t.Errorf("%s: a kind the agent places says where, and no other does: %+v", k.Name, k)
		}
	}
	if r.AgeLimit != 3*24*time.Hour || r.InView != 20 || r.AskAfter != 1 {
		t.Errorf("age limit %v, ask after %d; want three days and 1", r.AgeLimit, r.AskAfter)
	}
	if !r.AskTold {
		t.Error("in a new repository a session is not asked what it told the person")
	}
	if r.Details != DetailsQuiet {
		t.Errorf("a new repository keeps details %q, want quietly", r.Details)
	}
	if r.Changes != ChangesItem {
		t.Errorf("in a new repository changes name an item %q, want when the work has one", r.Changes)
	}
	if r.Origin != OriginLines {
		t.Errorf("a new repository keeps of where an item was noticed %q, want the lines too", r.Origin)
	}
	if len(Preset()) > MaxFileBytes*2/3 {
		t.Errorf("the preset is %d bytes; a repository needs room to add to it under the limit of %d", len(Preset()), MaxFileBytes)
	}
	if strings.Contains(Preset(), "{cmd}") || !strings.Contains(Preset(), "`"+brand.Cmd("sort")+"`") {
		t.Error("the preset names the commands by the product's name")
	}
	for i, line := range strings.Split(Preset(), "\n") {
		if len(line) > 100 {
			t.Errorf("line %d of the preset is %d columns wide", i+1, len(line))
		}
	}
}

func TestKindLookup(t *testing.T) {
	r, _ := Parse(Preset(), "preset")
	for _, name := range []string{"task", "Task", " TASK "} {
		if k, ok := r.Kind(name); !ok || k.Name != "task" {
			t.Errorf("Kind(%q) = %+v, %v", name, k, ok)
		}
	}
	if _, ok := r.Kind("lesson"); ok {
		t.Error("lesson is a kind")
	}
}

// The handoff: "Things that are not kinds are not accepted. A problem, a lesson, a
// status note or a report must become one of the eight kinds or be dropped." The plan:
// refused "with a message that names the kinds it could become".
func TestNotAKind(t *testing.T) {
	r, _ := Parse(Preset(), "preset")
	for word, becomes := range map[string]string{
		"problem": "a task, a question, or a decision to accept it",
		"lesson":  "a rule, a fact, or a task to add a test",
		"Lessons": "a rule, a fact, or a task to add a test",
		"bug":     "a task",
		"status":  "nothing to keep",
		"report":  "nothing to keep",
	} {
		e := r.NotAKind(word)
		if e.Code != api.CodeUsage || !strings.Contains(e.Message, "is not a kind of item: it becomes "+becomes) {
			t.Errorf("NotAKind(%q): %s", word, e.Message)
		}
		if len(e.Hints) != 1 || e.Hints[0] != "the kinds are task, question, idea, decision, rule, procedure, fact and plan" {
			t.Errorf("NotAKind(%q) hints: %q", word, e.Hints)
		}
	}
	// A word the file does not know is refused too, with the kinds there are.
	e := r.NotAKind("wisdom")
	if e.Message != "wisdom is not a kind of item" || len(e.Hints) != 1 {
		t.Errorf("an unknown word: %+v", e)
	}
	// What a session typed is repeated on one line, whatever it holds.
	if e := r.NotAKind("a\nb"); strings.Contains(e.Message, "\n") {
		t.Errorf("a word with a line break: %q", e.Message)
	}
}

func TestAFileOfItsOwn(t *testing.T) {
	r, err := Parse(`
[buffer]
age_limit = "12h"
in_view = 0
ask_after = 3

[kinds.decision]
home = "markdown"
path = "DECISIONS.md#From sessions"

[kinds.task]
home = "github-issues"
label = "triage"
needs = ["done-when", "done-when"]

[instead]
Wish = "a task"
`, ".x.rules.toml")
	if err != nil {
		t.Fatal(err)
	}
	if got := strings.Join(r.KindNames(), " "); got != "decision task" {
		t.Errorf("kinds %q, want them in the order of the file", got)
	}
	if r.AgeLimit != 12*time.Hour || r.InView != 0 || r.AskAfter != 3 {
		t.Errorf("age limit %v, ask after %d", r.AgeLimit, r.AskAfter)
	}
	task, _ := r.Kind("task")
	if task.With != `the label "triage"` || len(task.Needs) != 1 || !task.NeedsDoneWhen() {
		t.Errorf("task: %+v", task)
	}
	if d, _ := r.Kind("decision"); d.Set["path"] != "DECISIONS.md#From sessions" {
		t.Errorf("decision: %+v", d)
	}
	if s, ok := r.Instead("wish"); !ok || s != "a task" {
		t.Errorf("Instead(wish) = %q, %v", s, ok)
	}

	// Without [buffer] the defaults hold.
	r, err = Parse("[kinds.task]\nhome = \"agent\"\n", "f")
	if err != nil || r.AgeLimit != DefaultAgeLimit || r.InView != DefaultInView || r.AskAfter != DefaultAskAfter || r.AskTold {
		t.Errorf("defaults: %+v, %v", r, err)
	}
}

// Issue 208: a file from before the agent made the issues is read as it stands. The agent is told
// what the settings asked for.
func TestAFileThatSentToGitHubItself(t *testing.T) {
	r, err := Parse(`
[kinds.task]
home = "github-issues"
type = " Task "
waits_label = "needs-decision"

[kinds.idea]
home = "github-issues"
type = "Idea"
look_again = "30d"

[kinds.plan]
home = "github-issues"
`, "f")
	if err != nil {
		t.Fatal(err)
	}
	for kind, want := range map[string]Kind{
		"task": {With: `the type "Task"`, Marks: `"waits": true for the label "needs-decision"`},
		"idea": {With: `the type "Idea", the day 30 days from now in the date field "Look again on"`, Marks: `"look_on" from the date field "Look again on"`},
		"plan": {},
	} {
		want.Name, want.Home, want.Place = kind, HomeAgent, ownIssues
		k, _ := r.Kind(kind)
		if (k.How == "") != (k.With == "") {
			t.Errorf("%s: a type or a day, and how to set it, come together: %+v", kind, k)
		}
		k.How = ""
		if !reflect.DeepEqual(k, want) {
			t.Errorf("%s is read as %+v, want %+v", kind, k, want)
		}
	}
	// Nobody is told to write what a file no longer needs.
	_, err = Parse("[kinds.task]\nhome = \"agent\"\ncolour = \"blue\"\n", "f")
	if e := api.AsError(err); len(e.Hints) != 1 || strings.Contains(e.Hints[0], "waits_label") || !strings.Contains(e.Hints[0], "is, home, place, path, needs") {
		t.Errorf("the keys that a kind takes: %q", e.Hints)
	}
	_, err = Parse("[kinds.task]\nhome = \"jira\"\n", "f")
	if e := api.AsError(err); len(e.Hints) != 1 || strings.Contains(e.Hints[0], "github") {
		t.Errorf("the homes there are: %q", e.Hints)
	}
}

func TestAFileThatCannotBeUsed(t *testing.T) {
	for name, tc := range map[string]struct{ text, want string }{
		"not TOML":              {"[kinds.task\nhome = 1", "is not valid TOML"},
		"an unknown key":        {"[kinds.task]\nhome = \"agent\"\ncolour = \"blue\"\n", "has a key it does not know: kinds.task.colour"},
		"an unknown section":    {"[kinds.task]\nhome = \"agent\"\n[server]\nurl = \"http://x\"\n", "has a key it does not know: server.url"},
		"no kinds":              {"[buffer]\nage_limit = \"3d\"\n", "names no kind of item"},
		"no home":               {"[kinds.task]\nis = \"work\"\n", "gives the kind task no home"},
		"a home that is none":   {"[kinds.task]\nhome = \"jira\"\n", "gives the kind task the home jira, which is none"},
		"a path for an issue":   {"[kinds.task]\nhome = \"github-issues\"\npath = \"x.md\"\n", "a path, which only the home markdown takes"},
		"a label for a file":    {"[kinds.fact]\nhome = \"markdown\"\nlabel = \"x\"\n", "a label, which only the home github-issues takes"},
		"a place for a file":    {"[kinds.fact]\nhome = \"markdown\"\nplace = \"x\"\n", "a place, which only the home agent takes"},
		"a type for a file":     {"[kinds.fact]\nhome = \"markdown\"\ntype = \"Task\"\n", "a type, which only the home github-issues takes"},
		"a day for a file":      {"[kinds.idea]\nhome = \"markdown\"\nlook_again = \"30d\"\n", "a look_again, which only the home github-issues takes"},
		"a path that leaves":    {"[kinds.fact]\nhome = \"markdown\"\npath = \"../x.md\"\n", "which leaves the repository"},
		"an absolute path":      {"[kinds.fact]\nhome = \"markdown\"\npath = \"/etc/x.md\"\n", "which is not relative to the repository root"},
		"a drive path":          {"[kinds.fact]\nhome = \"markdown\"\npath = \"C:/x.md\"\n", "which is not relative to the repository root"},
		"a need that is none":   {"[kinds.task]\nhome = \"agent\"\nneeds = [\"estimate\"]\n", "the one thing a kind can need is done-when"},
		"a kind in capitals":    {"[kinds.Task]\nhome = \"agent\"\n", "a kind is a lower-case word"},
		"an age that is none":   {"[buffer]\nage_limit = \"soon\"\n[kinds.task]\nhome = \"agent\"\n", "age_limit is \"soon\""},
		"an age of seconds":     {"[buffer]\nage_limit = \"5s\"\n[kinds.task]\nhome = \"agent\"\n", "a minute or more"},
		"fewer than none":       {"[buffer]\nin_view = -1\n[kinds.task]\nhome = \"agent\"\n", "in_view is -1"},
		"asking after nothing":  {"[buffer]\nask_after = 0\n[kinds.task]\nhome = \"agent\"\n", "ask_after is 0"},
		"a kind that is not":    {"[kinds.task]\nhome = \"agent\"\n[instead]\ntask = \"a task\"\n", "both as a kind and under [instead]"},
		"a wrong type":          {"[kinds.task]\nhome = 7\n", "is not valid TOML"},
		"kinds that is a value": {"kinds = 3\n", "names no kind of item"},
	} {
		_, err := Parse(tc.text, "the file")
		e := api.AsError(err)
		if err == nil || e.Code != api.CodeUsage || !strings.HasPrefix(e.Message, "the file ") || !strings.Contains(e.Message, tc.want) {
			t.Errorf("%s: %v\nwant a usage error about the file that says %q", name, err, tc.want)
		}
		if err != nil && strings.Contains(e.Message, "\n") {
			t.Errorf("%s: the message runs over several lines: %q", name, e.Message)
		}
	}
}

func TestCheckTarget(t *testing.T) {
	for _, ok := range []string{"DECISIONS.md", "docs/decisions.md", "docs/a b.md#Known limits", "PROBLEMS.md#Not verified", "docs/x.y/z.md", "docs/NOTES.MARKDOWN", "README.md", "docs/", "docs/adr/", "docs/a~b.md", "docs/~2 weeks.md"} {
		if why := CheckTarget(ok); why != "" {
			t.Errorf("CheckTarget(%q) = %q, want it taken", ok, why)
		}
	}
	for bad, want := range map[string]string{
		"":                 "names no file",
		"#Heading":         "names no file",
		"../x.md":          "leaves the repository",
		"docs/../../x.md":  "leaves the repository",
		"/x.md":            "not relative",
		`C:\x.md`:          "backslashes",
		"C:/x.md":          "not relative",
		`docs\x.md`:        "backslashes",
		"docs//x.md":       "not a plain path",
		"./x.md":           "not a plain path",
		"docs/#Heading":    "only a file has headings",
		"/docs/":           "not relative",
		"docs/../x/":       "leaves the repository",
		"docs//":           "not a plain path",
		".github/":         "hidden",
		"CLAUDE~1/rules/":  "short form",
		"GIT~1/x.md":       "short form",
		"docs/AGENTS~1.MD": "short form",
		".git/x/":          "inside .git",
		".git/config":      "inside .git",
		"docs/.git/x":      "inside .git",
		// A doc is a Markdown file that people read: not a script, not a settings file,
		// and not a file that sessions take their orders from.
		"Makefile":                   "not a Markdown file",
		"scripts/release.sh":         "not a Markdown file",
		"docs/notes.txt":             "not a Markdown file",
		".github/workflows/notes.md": "hidden",
		".claude/commands/deploy.md": "hidden",
		"docs/.drafts.md":            "hidden",
		"CLAUDE.md":                  "an instruction file",
		"AGENTS.md#Rules":            "an instruction file",
		"plugin/skills/x/SKILL.md":   "an instruction file",
		"docs/claude.md":             "an instruction file",
		"a\nb.md":                    "not one line",
		strings.Repeat("a", 500):     "longer than a path may be",
	} {
		if why := CheckTarget(bad); !strings.Contains(why, want) {
			t.Errorf("CheckTarget(%q) = %q, want it refused as %q", bad, why, want)
		}
	}
}

func TestLoadReadsTheFileOfTheRoot(t *testing.T) {
	root := t.TempDir()
	if Exists(root) {
		t.Fatal("a directory without the file is on the loop")
	}
	if filepath.Base(Path(root)) != "."+brand.Name+".rules.toml" {
		t.Errorf("the rules file is %s", filepath.Base(Path(root)))
	}
	if err := os.WriteFile(Path(root), []byte(Preset()), 0o644); err != nil {
		t.Fatal(err)
	}
	if !Exists(root) {
		t.Fatal("a directory with the file is not on the loop")
	}
	r, err := Load(root)
	if err != nil || len(r.Kinds) != 8 || r.Root != root || r.File != Path(root) {
		t.Fatalf("Load: %+v, %v", r, err)
	}

	// A file with CRLF line endings, as a Windows editor saves it, reads the same.
	if err := os.WriteFile(Path(root), []byte(strings.ReplaceAll(Preset(), "\n", "\r\n")), 0o644); err != nil {
		t.Fatal(err)
	}
	if r, err := Load(root); err != nil || len(r.Kinds) != 8 {
		t.Errorf("Load of a CRLF file: %v", err)
	}

	// Too large a file is not read.
	big := Preset() + strings.Repeat("# padding\n", MaxFileBytes/10+1)
	if err := os.WriteFile(Path(root), []byte(big), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root); err == nil || !strings.Contains(err.Error(), "larger than a rules file may be") {
		t.Errorf("Load of a large file: %v", err)
	}

	// A directory under the file's name switches the loop on, and Load says what is wrong.
	other := t.TempDir()
	if err := os.Mkdir(Path(other), 0o755); err != nil {
		t.Fatal(err)
	}
	if !Exists(other) {
		t.Error("a directory under the file's name is not taken for the switch")
	}
	if _, err := Load(other); err == nil || api.AsError(err).Code != api.CodeUsage || !strings.Contains(err.Error(), "not a regular file") {
		t.Errorf("Load of a directory: %v", err)
	}
	if _, err := Load(t.TempDir()); err == nil || api.AsError(err).Code != api.CodeUsage {
		t.Errorf("Load without a file: %v", err)
	}
}

// What becomes of a small detail is one value for the repository (issue 40). A file that does not
// have it was written before there was a choice, and goes on as it was.
func TestWhatBecomesOfDetails(t *testing.T) {
	const kind = "[kinds.task]\nhome = \"agent\"\n"
	for text, want := range map[string]string{
		kind:                                     DetailsEntry,
		"[weight]\ndetails = \"quiet\"\n" + kind: DetailsQuiet,
		"[weight]\ndetails = \"drop\"\n" + kind:  DetailsDrop,
		"[weight]\ndetails = \"entry\"\n" + kind: DetailsEntry,
	} {
		r, err := Parse(text, "rules")
		if err != nil || r.Details != want {
			t.Errorf("%q: %v, %v, want %q", text, r, err, want)
		}
	}
	for _, bad := range []string{`details = "loud"`, `details = ""`, `detail = "quiet"`} {
		if _, err := Parse("[weight]\n"+bad+"\n"+kind, "rules"); err == nil {
			t.Errorf("%s was taken", bad)
		}
	}
}

// Which changes name an item is one value too (issue 38), and a file without it stays silent.
func TestWhichChangesNameAnItem(t *testing.T) {
	const kind = "[kinds.task]\nhome = \"agent\"\n"
	if r, err := Parse(kind, "rules"); err != nil || r.Changes != ChangesOff {
		t.Errorf("without the setting: %+v, %v", r, err)
	}
	for _, want := range Changes {
		if r, err := Parse("[links]\nchanges = \""+want+"\"\n"+kind, "rules"); err != nil || r.Changes != want {
			t.Errorf("%s: %+v, %v", want, r, err)
		}
	}
	if _, err := Parse("[links]\nchanges = \"never\"\n"+kind, "rules"); err == nil {
		t.Error("changes = never was taken")
	}
}

// The comment on a change is read by others, so nothing but a plain yes switches it on (issue 135).
func TestTheCommentOnAChangeIsOffUntilSwitchedOn(t *testing.T) {
	const kind = "[kinds.task]\nhome = \"agent\"\n"
	for text, want := range map[string]string{
		kind:     LeftBehindOff,
		Preset(): LeftBehindOff,
		"[links]\nleft_behind = \"off\"\n" + kind:        LeftBehindOff,
		"[links]\nleft_behind = \"repository\"\n" + kind: LeftBehindRepository,
		"[links]\nleft_behind = \"all\"\n" + kind:        LeftBehindAll,
	} {
		if r, err := Parse(text, "rules"); err != nil || r.LeftBehind != want || r.TellsReaders() != (want != LeftBehindOff) {
			t.Errorf("%q: %+v, %v", text[:min(len(text), 40)], r, err)
		}
	}
	for _, bad := range []string{`"on"`, `""`, "true"} {
		if _, err := Parse("[links]\nleft_behind = "+bad+"\n"+kind, "rules"); err == nil {
			t.Errorf("left_behind = %s was taken", bad)
		}
	}
}

// A review uses up what the person pays for, so it is off until the file says so (issue 352).
func TestASecondLookIsOffUntilSwitchedOn(t *testing.T) {
	const kind = "[kinds.task]\nhome = \"agent\"\n"
	for text, want := range map[string]string{
		kind:     LookOff,
		Preset(): LookOff,
		"[review]\nsecond_look = \"off\"\n" + kind:      LookOff,
		"[review]\nsecond_look = \"finished\"\n" + kind: LookFinished,
		// The preset has it as a comment, for whoever takes the marks away.
		strings.NewReplacer("# [review]", "[review]", "# second_look", "second_look").Replace(Preset()): LookFinished,
	} {
		if r, err := Parse(text, "rules"); err != nil || r.SecondLook != want {
			t.Errorf("%q: %+v, %v", text[:min(len(text), 40)], r, err)
		}
	}
	for _, bad := range []string{`"on"`, `""`, "true"} {
		if _, err := Parse("[review]\nsecond_look = "+bad+"\n"+kind, "rules"); err == nil {
			t.Errorf("second_look = %s was taken", bad)
		}
	}
}

// Others read the changes of a project, so a file of a person's own does not switch the comment on.
func TestNoPersonSwitchesTheCommentOnForAProject(t *testing.T) {
	own, root := t.TempDir(), t.TempDir()
	text := strings.Replace(Preset(), `left_behind = "off"`, `left_behind = "all"`, 1)
	for _, dir := range []string{own, root} {
		if err := os.WriteFile(Path(dir), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if r, err := LoadPersonal(own, root); err != nil || r.TellsReaders() {
		t.Errorf("by a file of a person's own: %+v, %v", r, err)
	}
	if r, err := Load(root); err != nil || !r.TellsReaders() {
		t.Errorf("by the file of the project: %+v, %v", r, err)
	}
}
