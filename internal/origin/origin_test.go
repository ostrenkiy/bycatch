package origin

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const tip = "1a2b3c4d5e6f708192a3b4c5d6e7f8091a2b3c4d"

func write(t *testing.T, root, name, text string) string {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// repository is one on the branch fix/login, without git.
func repository(t *testing.T) string {
	root := t.TempDir()
	write(t, root, ".git/HEAD", "ref: refs/heads/fix/login\n")
	write(t, root, ".git/refs/heads/fix/login", tip+"\n")
	write(t, root, ".git/objects/x", "")
	write(t, root, ".git/refs/x", "")
	write(t, root, "a/form.go", "package a\n\nfunc Form() {\n\tif ok {\n\t\treturn\n\t}\n}\n")
	write(t, root, "README.md", "# A\n")
	return root
}

func TestTheBranchAndTheFiles(t *testing.T) {
	root := repository(t)
	outside := write(t, t.TempDir(), "x.go", "package x\n")
	for _, c := range []struct {
		name, dir, text string
		named           []string
		files, unknown  string
	}{
		{name: "nothing is named"},
		{name: "from the root", named: []string{"a/form.go"}, files: "a/form.go"},
		{name: "from the working directory", dir: "a", named: []string{"form.go:4"}, files: "a/form.go:4"},
		{name: "from the root, while in a directory", dir: "a", named: []string{"a/form.go:4"}, files: "a/form.go:4"},
		{name: "absolute", named: []string{filepath.Join(root, "a", "form.go") + ":4"}, files: "a/form.go:4"},
		{name: "as a compiler writes it", named: []string{"./a/form.go:4:2"}, files: "a/form.go:4"},
		{name: "as an address has it", named: []string{"a/form.go#L4-L6"}, files: "a/form.go:4"},
		{name: "a range", named: []string{"a/form.go:4-6"}, files: "a/form.go:4"},
		{name: "a folder", named: []string{"a/"}, files: "a"},
		{name: "twice, once with a line", named: []string{"a/form.go", "a/form.go:4"}, files: "a/form.go:4"},
		{name: "one that is not there", named: []string{"nope.go", "README.md"}, files: "README.md", unknown: "nope.go"},
		{name: "one outside", named: []string{outside, "../x.go"}, unknown: outside + "\n../x.go"},
		{name: "git's own", named: []string{".git/HEAD"}, unknown: ".git/HEAD"},
		{name: "in the text", text: "The form (a/form.go:4) and `README.md`. See https://example.com/a and and/or.", files: "a/form.go:4\nREADME.md"},
		{name: "a word that is a folder is no file", text: "a form"},
	} {
		t.Run(c.name, func(t *testing.T) {
			o, unknown := Read(Moment{Root: root, Dir: filepath.Join(root, c.dir), Named: c.named, Text: c.text})
			if o.Branch != "fix/login" || o.Commit != tip {
				t.Errorf("on %q at %q", o.Branch, o.Commit)
			}
			if string(o.Files) != c.files {
				t.Errorf("files %q, want %q", o.Files, c.files)
			}
			if got := strings.Join(unknown, "\n"); got != c.unknown {
				t.Errorf("unknown %q, want %q", got, c.unknown)
			}
			if o.Lines != "" {
				t.Errorf("lines nobody asked for: %q", o.Lines)
			}
		})
	}
	t.Run("a link that leads out of the repository", func(t *testing.T) {
		if err := os.Symlink(outside, filepath.Join(root, "out.go")); err != nil {
			t.Skip(err)
		}
		if o, _ := Read(Moment{Root: root, Dir: root, Named: []string{"out.go:1"}, Lines: true}); o.Files != "" || o.Lines != "" {
			t.Errorf("it was followed: %+v", o)
		}
	})
	t.Run("no more than a few", func(t *testing.T) {
		var text, named []string
		for _, n := range strings.Split("abcdefghijklmnop", "") {
			write(t, root, "m/"+n+".go", "")
			text, named = append(text, "m/"+n+".go"), append(named, "m/"+n+".go")
		}
		if o, _ := Read(Moment{Root: root, Dir: root, Text: strings.Join(text, " ")}); len(o.Files.List()) != maxMentioned {
			t.Errorf("found %d in the text", len(o.Files.List()))
		}
		if o, _ := Read(Moment{Root: root, Dir: root, Named: named}); len(o.Files.List()) != maxNamed {
			t.Errorf("took %d", len(o.Files.List()))
		}
	})
}

// A name from a text is never followed to where it leads. On Windows that alone could reach another
// computer.
func TestANameIsNotFollowed(t *testing.T) {
	top := repository(t)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(top, link); err != nil {
		link = top // Windows without the right to make one
	}
	var asked []string
	follow = func(p string) (string, error) {
		asked = append(asked, p)
		return filepath.EvalSymlinks(p)
	}
	t.Cleanup(func() { follow = filepath.EvalSymlinks })

	for _, name := range []string{
		`\\server\share\x.go`, `//server/share/x.go`, `\\?\UNC\server\share\x.go`, `\\.\pipe\x`, `\??\UNC\server\share\x.go`,
		`//?/UNC/server/share/x.go`, `\/server/share/x.go`, `Z:\x.go`, `Z:x.go`, `..\..\x.go`, `/net/server/x.go`,
	} {
		for _, m := range []Moment{{Named: []string{name + ":1"}}, {Text: "see " + name + ":1 please"}} {
			m.Root, m.Dir, m.Lines = link, filepath.Join(link, "a"), true
			if o, _ := Read(m); o.Files != "" || o.Lines != "" {
				t.Errorf("%s was found: %+v", name, o)
			}
		}
	}
	for _, p := range asked {
		if p != link && p != filepath.Join(link, "a") {
			t.Errorf("%s was followed", p)
		}
	}

	// Every spelling of a file that does lie in the repository is still found.
	real, err := filepath.EvalSymlinks(top)
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{top, link, real} {
		for _, root := range []string{top, link, real} {
			for _, name := range []string{filepath.Join(dir, "a", "form.go"), filepath.Join(real, "a", "form.go"), "a/form.go", "form.go"} {
				if o, unknown := Read(Moment{Root: root, Dir: filepath.Join(dir, "a"), Named: []string{name}}); o.Files != "a/form.go" {
					t.Errorf("root %s, in %s: %s gives %q, unknown %v", root, dir, name, o.Files, unknown)
				}
			}
		}
	}
}

func TestWithoutARepository(t *testing.T) {
	if o, _ := Read(Moment{Root: filepath.Join(t.TempDir(), "gone"), Text: "x", Lines: true}); o.Files != "" || o.Lines != "" {
		t.Errorf("%+v", o)
	}
}

const claude = `{"type":"user","message":{"role":"user","content":"An older request that is long enough"}}
{"type":"user","message":{"role":"user","content":"Keep what somebody typed in the form"}}
{"type":"assistant","message":{"role":"assistant","content":[{"type":"text","text":"The form tries three\ntimes."},{"type":"tool_use","name":"Bash"}]}}
{"type":"user","message":{"role":"user","content":"yes"}}
{"type":"user","message":{"role":"user","content":[{"type":"tool_result","content":"no person said this"}]}}
{"type":"user","isMeta":true,"message":{"role":"user","content":"no person said this, the program did"}}
{"type":"user","isSidechain":true,"message":{"role":"user","content":"no person said this, an agent did"}}
{"type":"user","isCompactSummary":true,"message":{"role":"user","content":"no person said this, it is a summary"}}
{"type":"user","message":{"role":"user","content":"This session is being continued from a previous conversation"}}
{"type":"user","message":{"role":"user","content":"[Request interrupted by user]"}}
{"type":"user","message":{"role":"user","content":"<command-name>/clear</command-name>"}}
{"type":"assistant","message":{"role":"assistant","model":"<synthetic>","content":[{"type":"text","text":"API Error"}]}}
not json
`

func TestTheLines(t *testing.T) {
	root := repository(t)
	read := func(t *testing.T, record string, named ...string) string {
		t.Helper()
		m := Moment{Root: root, Dir: root, Named: named, Lines: true}
		if record != "" {
			m.Record = write(t, t.TempDir(), "s.jsonl", record)
		}
		o, _ := Read(m)
		return o.Lines
	}
	user := func(text string) string {
		return `{"type":"user","message":{"role":"user","content":"` + text + `"}}` + "\n"
	}
	for _, c := range []struct{ name, record, want string }{
		{"no record", "", ""},
		{"Claude Code", claude, "asked: Keep what somebody typed in the form\nsaid: The form tries three times."},
		{"only a short word", user("go on"), "asked: go on"},
		{"what the app adds is taken out", user(`<artifact-view-context a='1'>x</artifact-view-context>Keep what was typed<system-reminder>y</system-reminder>`), "asked: Keep what was typed"},
		{"a paste is not what they said", user(`Look at this error please <pasted_content id='1'>secret things</pasted_content>`), "asked: Look at this error please"},
		{"Codex, for the screen", `{"type":"event_msg","payload":{"type":"user_message","message":"Keep what somebody typed"}}
{"type":"event_msg","payload":{"type":"agent_message","message":"It tries three times."}}
`, "asked: Keep what somebody typed\nsaid: It tries three times."},
		{"Codex, for the model", `{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"Keep what somebody typed"}]}}
{"type":"response_item","payload":{"type":"message","role":"assistant","content":[{"type":"output_text","text":"It tries three times."}]}}
{"type":"response_item","payload":{"type":"message","role":"user","content":[{"type":"input_text","text":"<environment_context>x</environment_context>"}]}}
{"type":"response_item","payload":{"type":"message","role":"developer","content":[{"type":"input_text","text":"Follow the rules"}]}}
`, "asked: Keep what somebody typed\nsaid: It tries three times."},
		{"a long one is cut", user(strings.Repeat("word ", 100)), "asked: " + strings.TrimSpace(strings.Repeat("word ", 32)) + "…"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := read(t, c.record); got != c.want {
				t.Errorf("%q\nwant %q", got, c.want)
			}
		})
	}

	t.Run("the code around a line", func(t *testing.T) {
		want := "a/form.go\n2\n3  func Form() {\n4    if ok {\n5      return\n6    }"
		if got := read(t, "", "a/form.go:4"); got != want {
			t.Errorf("%q\nwant %q", got, want)
		}
		if got := read(t, "", "a/form.go"); got != "" {
			t.Errorf("without a line there is no place to show: %q", got)
		}
		if got := read(t, "", "a/form.go:400"); got != "" {
			t.Errorf("behind the end: %q", got)
		}
	})

	// The examples are made up. The words around them are what may not be in the way.
	t.Run("nothing that looks like a password or a key", func(t *testing.T) {
		secrets := []string{
			"the password is hunter2horse",
			"DB_PASSWORD=Tr0ub4dor",
			"ghp_abcdefghijklmnopqrstuvwxyz0123456789",
			"AKIAIOSFODNN7EXAMPLE",
			"sk-ant-api03-abcdefghijklmnop",
			"postgres://ana:letmein@db/x",
			"Authorization: Bearer abcdefghijkl0123",
			"пароль: корова123",
		}
		for i, s := range secrets {
			record := user("Please connect to the server, "+s+" and try again") +
				`{"type":"assistant","message":{"content":[{"type":"text","text":"I use ` + s + ` for it now"}]}}` + "\n"
			if got := read(t, record); got != "" {
				t.Errorf("%q was copied: %q", s, got)
			}
			// Two lines away it is out of the piece; six away nobody would see it.
			for _, far := range []int{0, 2, 6} {
				name := "s/c" + string(rune('a'+i)) + string(rune('0'+far)) + ".go"
				write(t, root, name, "package s\n// here\n"+strings.Repeat("//\n", far)+"// "+s+"\n")
				if got := read(t, "", name+":2"); got != "" {
					t.Errorf("%q, %d lines on, let the piece through: %q", s, far, got)
				}
			}
		}
		write(t, root, ".env", "COLOR=red\n")
		if got := read(t, "", ".env:1"); got != "" {
			t.Errorf("a line of .env: %q", got)
		}
		// Cutting comes after the look, or half a key would pass.
		if got := read(t, user(strings.Repeat("word ", 46)+"ghp_abcdefghijklmnopqrstuvwxyz0123456789")); got != "" {
			t.Errorf("the start of a key: %q", got)
		}
	})
	t.Run("what is no text", func(t *testing.T) {
		write(t, root, "b.bin", "a\x00b\n")
		if got := read(t, "", "b.bin:1"); got != "" {
			t.Errorf("%q", got)
		}
	})
}
