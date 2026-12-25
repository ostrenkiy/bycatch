package setup

import (
	"encoding/json"
	"fmt"
	"math/rand"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"
)

// The reader accepts exactly what encoding/json accepts and rejects what it rejects. A
// settings file is "left alone" on the strength of this, so the two must agree.
func TestParseJSONAgreesWithTheStandardLibrary(t *testing.T) {
	docs := []string{
		`{}`, `[]`, `"x"`, `0`, `-0`, `1.5`, `-1.5E-3`, `1e10`, `true`, `false`, `null`,
		` { "a" : [ 1 , 2 , { "b" : null } ] } `,
		"{\r\n\t\"a\": \"\\u00e9\\n\\\"\\\\\\/\\b\\f\\r\\t\",\r\n\t\"b\": \"\\ud83d\\ude00\"\r\n}\r\n",
		`{"a":{"a":{"a":{"a":[[[[{}]]]]}}}}`,
		`{"a":1,"a":2}`,
		claudeSettingsBefore, claudeSettingsAfter, codexHooksBefore,
		// not JSON
		``, ` `, `{`, `}`, `{"a"}`, `{"a":}`, `{"a":1,}`, `[1,]`, `[1 2]`, `{a:1}`, `{'a':1}`,
		`{"a":1} x`, `{"a":1}{}`, `01`, `1.`, `.5`, `1e`, `+1`, `-`, `tru`, `nul`, `"abc`, `"\x"`, `"\u12"`, `"\u12g4"`,
		"\"a\nb\"", "\"a\tb\"", `// c` + "\n{}", `{} // c`, `{"a": /* c */ 1}`, `{"a":1,,"b":2}`, `[,]`, `{,}`,
		"\ufeff{}", `NaN`, `Infinity`, `{"a":1 "b":2}`, `["a" "b"]`, `{"a"::1}`,
	}
	check := func(doc string) {
		t.Helper()
		_, err := parseJSON([]byte(doc))
		if valid := json.Valid([]byte(doc)); valid != (err == nil) {
			t.Errorf("%q: encoding/json says valid=%v, parseJSON says %v", doc, valid, err)
		}
	}
	for _, doc := range docs {
		check(doc)
	}
	// And on damaged copies of real documents: drop, double or replace one byte.
	rnd := rand.New(rand.NewSource(1))
	alphabet := []byte(`{}[]":,\ntx0-. /`)
	for _, doc := range []string{claudeSettingsBefore, codexHooksBefore, `{"a":[1,2.5e3,"x\n",true,null,{"b":{}}]}`} {
		for range 2000 {
			b := []byte(doc)
			i := rnd.Intn(len(b))
			switch rnd.Intn(3) {
			case 0:
				b = append(b[:i], b[i+1:]...)
			case 1:
				b = append(b[:i+1], b[i:]...)
			default:
				b[i] = alphabet[rnd.Intn(len(alphabet))]
			}
			check(string(b))
		}
	}
}

func TestParseJSONDecodesStrings(t *testing.T) {
	for _, src := range []string{
		`"plain"`, `"caf\u00e9"`, `"a\nb\tc"`, `"q\"q\\q\/q"`, `"\ud83d\ude00 ok"`, `"\ud83d"`, `"\ud83dx"`, `"\ude00"`,
		`"command -v bycatch >/dev/null 2>&1 && bycatch hook session-start --harness codex || true"`,
		`"command -v bycatch \u003e/dev/null 2\u003e\u00261 \u0026\u0026 bycatch hook"`,
	} {
		var want string
		if err := json.Unmarshal([]byte(src), &want); err != nil {
			t.Fatal(err)
		}
		n, err := parseJSON([]byte(src))
		if err != nil {
			t.Errorf("%s: %v", src, err)
			continue
		}
		if n.text != want {
			t.Errorf("%s decodes to %q, encoding/json says %q", src, n.text, want)
		}
	}
}

func TestParseJSONSaysWhere(t *testing.T) {
	tests := []struct{ src, want string }{
		{"{\n  // note\n}", "line 2, column 3: comments are not part of JSON"},
		{"{\n  \"a\": 1,\n}", "line 3, column 1: a comma before '}' is not JSON"},
		{"{\"a\": [1, 2,]}", "line 1, column 13: a comma before ']' is not JSON"},
		{"", "line 1, column 1: the file is empty"},
		{"\ufeff{}", "line 1, column 1: the file starts with a byte-order mark"},
		{"{\"a\": 1", "line 1, column 8: the file ends where ',' or '}' was expected"},
		{"{\"a\" 1}", "line 1, column 6: found '1' where ':' was expected"},
		{strings.Repeat("[", 300), "nested too deeply"},
	}
	for _, tt := range tests {
		_, err := parseJSON([]byte(tt.src))
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("%q: error %v, want %q", tt.src, err, tt.want)
		}
	}
}

// quoteJSON escapes only what JSON requires, and what it writes reads back as the same
// string. The hook commands depend on the first half: their shell operators stay legible.
func TestQuoteJSON(t *testing.T) {
	cmd := "command -v bycatch >/dev/null 2>&1 && bycatch hook session-start --harness codex || true"
	if got := quoteJSON(cmd); got != `"`+cmd+`"` {
		t.Errorf("quoteJSON escaped something in %s", got)
	}
	for _, s := range []string{cmd, "", "a\"b\\c", "tab\there\nnew\rline", "\x00\x1f", "é 😀 <&>", "~/Library/Application Support/bycatch/repo-3fa9", "Bash(bycatch prime *)"} {
		var back string
		if err := json.Unmarshal([]byte(quoteJSON(s)), &back); err != nil || back != s {
			t.Errorf("quoteJSON(%q) = %s reads back as %q (%v)", s, quoteJSON(s), back, err)
		}
	}
}

// styles is one document written the ways people and tools write JSON.
var styles = []struct{ name, src string }{
	{"two spaces", "{\n  \"model\": \"opus\",\n  \"hooks\": {\n    \"Stop\": [\n      {\n        \"hooks\": [\n          {\n            \"type\": \"command\",\n            \"command\": \"x\"\n          }\n        ]\n      }\n    ]\n  }\n}\n"},
	{"four spaces", "{\n    \"model\": \"opus\",\n    \"hooks\": {\n        \"Stop\": [\n            {\n                \"hooks\": [\n                    {\n                        \"type\": \"command\",\n                        \"command\": \"x\"\n                    }\n                ]\n            }\n        ]\n    }\n}\n"},
	{"tabs", "{\n\t\"model\": \"opus\",\n\t\"hooks\": {\n\t\t\"Stop\": [\n\t\t\t{\n\t\t\t\t\"hooks\": [\n\t\t\t\t\t{\n\t\t\t\t\t\t\"type\": \"command\",\n\t\t\t\t\t\t\"command\": \"x\"\n\t\t\t\t\t}\n\t\t\t\t]\n\t\t\t}\n\t\t]\n\t}\n}\n"},
	{"windows line endings", "{\r\n  \"model\": \"opus\",\r\n  \"hooks\": {\r\n    \"Stop\": [\r\n      {\r\n        \"hooks\": [\r\n          {\r\n            \"type\": \"command\",\r\n            \"command\": \"x\"\r\n          }\r\n        ]\r\n      }\r\n    ]\r\n  }\r\n}\r\n"},
	{"one line", `{"model":"opus","hooks":{"Stop":[{"hooks":[{"type":"command","command":"x"}]}]}}`},
	{"one line with spaces", `{ "model": "opus", "hooks": { "Stop": [ { "hooks": [ { "type": "command", "command": "x" } ] } ] } }` + "\n"},
	{"no final newline", "{\n  \"model\": \"opus\",\n  \"hooks\": {\n    \"Stop\": [{\"hooks\": [{\"type\": \"command\", \"command\": \"x\"}]}]\n  }\n}"},
	{"untidy", "{ \"model\" : \"opus\" ,\n\n     \"hooks\":{\"Stop\"\n:[ {\"hooks\":[{\"type\":\"command\",\"command\":\"x\"}]}\n ]   }   \n\n}\n\n"},
	{"hooks last on the line", "{\"model\": \"opus\",\n \"hooks\": {\n  \"Stop\": [{\"hooks\": [{\"type\": \"command\", \"command\": \"x\"}]}]}}\n"},
}

// However a file is laid out, adding our entries keeps every byte of it, adds them in
// that file's own layout, is a no-op the second time, and removing them gives the
// original bytes back.
func TestEntriesInEveryStyle(t *testing.T) {
	for _, e := range []struct {
		name string
		e    entries
	}{{"claude", claudeEntries(true, "repo-3fa9")}, {"claude without a project", claudeEntries(true, "")}, {"claude without allow", claudeEntries(false, "repo-3fa9")}, {"codex", codexEntries()}} {
		for _, st := range styles {
			t.Run(e.name+"/"+st.name, func(t *testing.T) {
				roundTrip(t, st.src, e.e)
			})
		}
	}
}

// roundTrip runs add, add again and remove on one document and checks all three.
func roundTrip(t *testing.T, src string, e entries) {
	t.Helper()
	out, added, err := addEntries([]byte(src), e)
	if err != nil {
		t.Fatalf("add: %v\n%s", err, src)
	}
	if !added {
		t.Fatalf("add reports nothing added\n%s", src)
	}
	want := decode(t, src)
	addTo(want, e)
	if got := decode(t, string(out)); !reflect.DeepEqual(got, want) {
		t.Errorf("after add the document means\n%v\nwant\n%v\n%s", got, want, out)
	}
	if strings.Contains(src, "\r\n") && strings.Contains(strings.ReplaceAll(string(out), "\r\n", ""), "\n") {
		t.Errorf("a bare newline was written into a file with Windows line endings:\n%q", out)
	}

	again, added, err := addEntries(out, e)
	if err != nil || added || string(again) != string(out) {
		t.Errorf("second add: added=%v err=%v, bytes changed=%v", added, err, string(again) != string(out))
	}

	back, removed, emptied, err := removeEntries(out, everything())
	if err != nil || !removed || emptied {
		t.Fatalf("remove: removed=%v emptied=%v err=%v", removed, emptied, err)
	}
	if string(back) != src {
		t.Errorf("remove did not give the original back:\n%q\nwant\n%q\nafter add it was\n%s", back, src, out)
	}
}

// addTo applies the entries to a decoded document: what addEntries should have done, by
// the obvious route.
func addTo(doc map[string]any, e entries) {
	list := func(path []string) (map[string]any, string) {
		m := doc
		for _, key := range path[:len(path)-1] {
			next, ok := m[key].(map[string]any)
			if !ok {
				next = map[string]any{}
				m[key] = next
			}
			m = next
		}
		return m, path[len(path)-1]
	}
	for _, h := range e.hooks {
		m, key := list([]string{"hooks", h.event})
		handler := map[string]any{"type": "command", "command": h.command, "timeout": float64(h.timeout)}
		if h.windows != "" {
			handler["commandWindows"] = h.windows
		}
		group := map[string]any{"hooks": []any{handler}}
		if h.matcher != "" {
			group["matcher"] = h.matcher
		}
		items, _ := m[key].([]any)
		m[key] = append(items, group)
	}
	for _, l := range e.lists {
		m, key := list(l.path)
		items, _ := m[key].([]any)
		m[key] = append(items, l.value)
	}
}

// A new file is the entries and nothing else, and removing them leaves nothing.
func TestEntriesInANewFile(t *testing.T) {
	out, added, err := addEntries(emptyJSON, claudeEntries(true, "repo-3fa9"))
	if err != nil || !added {
		t.Fatalf("added=%v err=%v", added, err)
	}
	if string(out) != claudeSettingsNew || string(out) != formatJSON(claudeEntries(true, "repo-3fa9").value()) {
		t.Errorf("new file:\n%s", out)
	}
	if _, removed, emptied, err := removeEntries(out, everything()); err != nil || !removed || !emptied {
		t.Errorf("remove: removed=%v emptied=%v err=%v, want the file emptied", removed, emptied, err)
	}
}

func TestAddEntries(t *testing.T) {
	start, end := hookCommand(hookStart, Claude), hookCommand(hookEnd, Claude)
	group := func(cmd string) string {
		return `{"hooks": [{"type": "command", "command": ` + quoteJSON(cmd) + `}]}`
	}
	// The allow rules and the store directories of the project, as one-line lists.
	rules := `"` + strings.Join(allowRulesWant, `", "`) + `"`
	const dirs = `"~/Library/Application Support/bycatch/repo-3fa9", "~/.local/share/bycatch/repo-3fa9"`
	lists := `"permissions": {"allow": [` + rules + `]}, "sandbox": {"filesystem": {"allowWrite": [` + dirs + `]}}`
	tests := []struct {
		name string
		src  string
		want string // "" means: nothing to add, bytes unchanged
	}{
		{
			name: "all there already, under other keys and with other fields",
			src: `{"hooks": {"SessionEnd": [` + group(end) + `], "SessionStart": [{"matcher": "startup", "hooks": [{"type": "command", "command": "echo"}, {"type": "command", "command": ` + quoteJSON(start) + `, "timeout": 60}]}]},` +
				` "permissions": {"allow": ["Bash(ls)", ` + rules + `]}, "sandbox": {"filesystem": {"allowWrite": ["~/.local/share/bycatch/repo-3fa9", "/tmp", "~/Library/Application Support/bycatch/repo-3fa9"]}}}`,
		},
		{
			name: "one hook missing",
			src:  `{"hooks": {"SessionStart": [` + group(start) + `]}, ` + lists + `}`,
			want: `{"hooks": {"SessionStart": [` + group(start) + `], "SessionEnd": [{"hooks": [{"type": "command", "command": ` + quoteJSON(end) + `, "timeout": 5}]}]}, ` + lists + `}`,
		},
		{
			name: "one rule missing, and the rule for the whole command does not stand in for it",
			src:  `{"hooks": {"SessionStart": [` + group(start) + `], "SessionEnd": [` + group(end) + `]}, "permissions": {"allow": ["Bash(bycatch *)", ` + strings.Replace(rules, `, "Bash(bycatch groom *)"`, "", 1) + `]}, "sandbox": {"filesystem": {"allowWrite": [` + dirs + `]}}}`,
			want: `{"hooks": {"SessionStart": [` + group(start) + `], "SessionEnd": [` + group(end) + `]}, "permissions": {"allow": ["Bash(bycatch *)", ` + strings.Replace(rules, `, "Bash(bycatch groom *)"`, "", 1) + `, "Bash(bycatch groom *)"]}, "sandbox": {"filesystem": {"allowWrite": [` + dirs + `]}}}`,
		},
		{
			name: "the store of another project and the data directory as a whole do not stand in for this project's",
			src:  `{"hooks": {"SessionStart": [` + group(start) + `], "SessionEnd": [` + group(end) + `]}, "permissions": {"allow": [` + rules + `]}, "sandbox": {"filesystem": {"allowWrite": ["~/.local/share/bycatch/other-1a2b", "~/.local/share/bycatch", "~/Library/Application Support/bycatch/repo-3fa9"]}}}`,
			want: `{"hooks": {"SessionStart": [` + group(start) + `], "SessionEnd": [` + group(end) + `]}, "permissions": {"allow": [` + rules + `]}, "sandbox": {"filesystem": {"allowWrite": ["~/.local/share/bycatch/other-1a2b", "~/.local/share/bycatch", "~/Library/Application Support/bycatch/repo-3fa9", "~/.local/share/bycatch/repo-3fa9"]}}}`,
		},
		{
			name: "empty containers on the way are filled",
			src:  "{\n  \"hooks\": {},\n  \"permissions\": {\"allow\": []},\n  \"sandbox\": {\n    \"filesystem\": {\n    }\n  }\n}\n",
			want: claudeSettingsNew,
		},
		{
			name: "a command of ours under another event does not count for this one",
			src:  `{"hooks": {"Stop": [` + group(start) + `]}}`,
			want: `{"hooks": {"Stop": [` + group(start) + `], "SessionStart": [{"hooks": [{"type": "command", "command": ` + quoteJSON(start) + `, "timeout": 10}]}], "SessionEnd": [{"hooks": [{"type": "command", "command": ` + quoteJSON(end) + `, "timeout": 5}]}]}, ` + lists + `}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			e := claudeEntries(true, "repo-3fa9")
			if tt.want != claudeSettingsNew {
				e.hooks = []hookEntry{e.hooks[0], e.hooks[3]} // two are enough to see where one goes
			}
			out, added, err := addEntries([]byte(tt.src), e)
			if err != nil {
				t.Fatal(err)
			}
			want := tt.want
			if want == "" {
				want = tt.src
			}
			if added != (tt.want != "") {
				t.Errorf("added=%v", added)
			}
			if tt.name == "empty containers on the way are filled" {
				// Layout differs from a new file only in what was there; compare meaning.
				if !reflect.DeepEqual(decode(t, string(out)), decode(t, want)) {
					t.Errorf("got\n%s\nwant the meaning of\n%s", out, want)
				}
				return
			}
			if string(out) != want {
				t.Errorf("got\n%s\nwant\n%s", out, want)
			}
		})
	}
}

// A file that is JSON but not shaped like a settings file is not edited: the error says
// what is in the way, and init reports the file as skipped.
func TestAddEntriesRefusesOddShapes(t *testing.T) {
	tests := []struct{ src, want string }{
		{`[]`, "the top level is not an object"},
		{`"settings"`, "the top level is not an object"},
		{`{"hooks": []}`, `"hooks" is not an object`},
		{`{"hooks": {"SessionStart": {}}}`, `"hooks.SessionStart" is not a list`},
		{`{"hooks": {}, "permissions": "ask"}`, `"permissions" is not an object`},
		{`{"permissions": {"allow": "Bash(ls)"}}`, `"permissions.allow" is not a list`},
		{`{"sandbox": {"filesystem": null}}`, `"sandbox.filesystem" is not an object`},
		{`{"hooks": {}, "hooks": {}}`, `the key "hooks" appears twice`},
	}
	for _, tt := range tests {
		out, _, err := addEntries([]byte(tt.src), claudeEntries(true, "repo-3fa9"))
		if err == nil || !strings.Contains(err.Error(), tt.want) || out != nil {
			t.Errorf("%s: err %v, want %q and no output", tt.src, err, tt.want)
		}
		// Nothing of ours is in such a file, so removal has nothing to do there.
		if _, removed, _, err := removeEntries([]byte(tt.src), everything()); removed || (err != nil && !strings.Contains(err.Error(), "top level")) {
			t.Errorf("%s: remove: removed=%v err=%v", tt.src, removed, err)
		}
	}

	dir := repo(t, map[string]string{".claude/settings.json": `{"hooks": []}` + "\n"})
	res := install(t, Options{Root: dir})
	a := action(t, res, ".claude/settings.json")
	if a.Action != ActionSkipped || !strings.HasPrefix(a.Note, `"hooks" is not an object, so it was left as it is`) || !strings.HasSuffix(a.Note, strings.TrimSuffix(claudeSettingsNew, "\n")) {
		t.Errorf("install reports %+v, want skipped with the reason and the snippet", a)
	}
}

func TestRemoveEntries(t *testing.T) {
	cs, ce := hookCommand(hookStart, Claude), hookCommand(hookEnd, Claude)
	xs := hookCommand(hookStart, Codex)
	handler := func(cmd string) string { return `{"type": "command", "command": ` + quoteJSON(cmd) + `}` }
	tests := []struct {
		name    string
		src     string
		want    string
		emptied bool
	}{
		{
			name: "a handler next to someone else's goes alone",
			src:  `{"hooks": {"SessionStart": [{"matcher": "startup", "hooks": [` + handler("echo") + `, ` + handler(cs) + `]}]}}`,
			want: `{"hooks": {"SessionStart": [{"matcher": "startup", "hooks": [` + handler("echo") + `]}]}}`,
		},
		{
			name: "a group with nothing else goes whole, matcher and all",
			src:  `{"hooks": {"SessionStart": [{"hooks": [` + handler("echo") + `]}, {"matcher": "startup", "hooks": [` + handler(cs) + `]}]}}`,
			want: `{"hooks": {"SessionStart": [{"hooks": [` + handler("echo") + `]}]}}`,
		},
		{
			name: "entries added after ours stay",
			src:  `{"hooks": {"SessionStart": [{"hooks": [` + handler(cs) + `]}, {"hooks": [` + handler("later") + `]}], "SessionEnd": [{"hooks": [` + handler(ce) + `]}], "Stop": []}, "x": 1}`,
			want: `{"hooks": {"SessionStart": [{"hooks": [` + handler("later") + `]}], "Stop": []}, "x": 1}`,
		},
		{
			name: "under any event, twice, and for any harness",
			src:  `{"hooks": {"Stop": [{"hooks": [` + handler(cs) + `]}, {"hooks": [` + handler("keep") + `]}, {"hooks": [` + handler(cs) + `, ` + handler(xs) + `]}]}}`,
			want: `{"hooks": {"Stop": [{"hooks": [` + handler("keep") + `]}]}}`,
		},
		{
			name: "list entries, wherever they stand",
			src:  `{"permissions": {"allow": ["Bash(bycatch query *)", "Bash(ls)", "Bash(bycatch prime *)", "Bash(bycatch add *)"], "deny": []}, "sandbox": {"filesystem": {"allowWrite": ["~/.local/share/bycatch/repo-3fa9", "/tmp", "~/Library/Application Support/bycatch/repo-3fa9"]}}}`,
			want: `{"permissions": {"allow": ["Bash(ls)"], "deny": []}, "sandbox": {"filesystem": {"allowWrite": ["/tmp"]}}}`,
		},
		{
			name: "every rule of ours, and no other",
			src:  `{"permissions": {"allow": ["Bash(bycatch *)", "` + strings.Join(allowRulesWant, `", "`) + `", "Bash(bycatch serve *)", "Bash(bycatch init *)", "Bash(bycatch digest *)", "Bash(bycatch export *)", "Bash(bycatch hook *)", "Bash(bycatch version *)", "Bash(bycatch prime)", "Bash(bycatch prime:*)", "bash(bycatch prime *)", "Bash(bycatch  prime *)"]}}`,
			want: `{"permissions": {"allow": ["Bash(bycatch *)", "Bash(bycatch serve *)", "Bash(bycatch init *)", "Bash(bycatch digest *)", "Bash(bycatch export *)", "Bash(bycatch hook *)", "Bash(bycatch version *)", "Bash(bycatch prime)", "Bash(bycatch prime:*)", "bash(bycatch prime *)", "Bash(bycatch  prime *)"]}}`,
		},
		{
			name: "a rule of ours in a list that is not the allow list stays",
			src:  `{"permissions": {"deny": ["Bash(bycatch query *)"], "ask": ["Bash(bycatch cancel *)"], "allow": ["Bash(bycatch query *)", "Bash(ls)"]}}`,
			want: `{"permissions": {"deny": ["Bash(bycatch query *)"], "ask": ["Bash(bycatch cancel *)"], "allow": ["Bash(ls)"]}}`,
		},
		{
			name: "the store of any project under a default data directory, and nothing wider or deeper",
			src: `{"sandbox": {"filesystem": {"allowWrite": ["~/Library/Application Support/bycatch/repo-3fa9", "~/.local/share/bycatch/other-1a2b", "~/.local/share/bycatch/x", "~/.local/share/bycatch/a.b_c-d", ` +
				`"~/.local/share/bycatch", "~/.local/share/bycatch/", "~/Library/Application Support/bycatch", "~/.local/share/bycatch/repo-3fa9/", "~/.local/share/bycatch/repo-3fa9/bycatch.db", "~/.local/share/bycatch/Repo", "~/.local/share/bycatch/.hidden", "~/.local/share/bycatch/..", ` +
				`"~/.local/share/bycatchx/repo-3fa9", "~/.local/share/repo-3fa9", "/home/dev/.local/share/bycatch/repo-3fa9", "$HOME/.local/share/bycatch/repo-3fa9", "~/.config/bycatch/repo-3fa9", "~/.local/share/bycatch/` + strings.Repeat("a", 65) + `"], ` +
				`"denyRead": ["~/.local/share/bycatch/repo-3fa9"]}}}`,
			want: `{"sandbox": {"filesystem": {"allowWrite": [` +
				`"~/.local/share/bycatch", "~/.local/share/bycatch/", "~/Library/Application Support/bycatch", "~/.local/share/bycatch/repo-3fa9/", "~/.local/share/bycatch/repo-3fa9/bycatch.db", "~/.local/share/bycatch/Repo", "~/.local/share/bycatch/.hidden", "~/.local/share/bycatch/..", ` +
				`"~/.local/share/bycatchx/repo-3fa9", "~/.local/share/repo-3fa9", "/home/dev/.local/share/bycatch/repo-3fa9", "$HOME/.local/share/bycatch/repo-3fa9", "~/.config/bycatch/repo-3fa9", "~/.local/share/bycatch/` + strings.Repeat("a", 65) + `"], ` +
				`"denyRead": ["~/.local/share/bycatch/repo-3fa9"]}}}`,
		},
		{
			name: "containers left empty go too",
			src:  `{"model": "opus", "permissions": {"allow": ["Bash(bycatch prime *)", "Bash(bycatch claim *)"]}, "sandbox": {"filesystem": {"allowWrite": ["~/.local/share/bycatch/repo-3fa9"]}, "enabled": true}}`,
			want: `{"model": "opus", "sandbox": {"enabled": true}}`,
		},
		{
			name:    "nothing else in the file",
			src:     `{"hooks": {"SessionStart": [{"hooks": [` + handler(cs) + `]}]}}`,
			emptied: true,
		},
		{
			name: "nothing of ours",
			src:  `{"hooks": {"SessionStart": [{"hooks": [` + handler("command -v bycatch && bycatch prime") + `]}]}, "permissions": {"allow": ["Bash(bycatch:*)", "Bash(bycatch *)"]}, "sandbox": {"filesystem": {"allowWrite": ["~/.local/share/bycatch"]}}, "empty": {}}`,
			want: `{"hooks": {"SessionStart": [{"hooks": [` + handler("command -v bycatch && bycatch prime") + `]}]}, "permissions": {"allow": ["Bash(bycatch:*)", "Bash(bycatch *)"]}, "sandbox": {"filesystem": {"allowWrite": ["~/.local/share/bycatch"]}}, "empty": {}}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out, removed, emptied, err := removeEntries([]byte(tt.src), everything())
			if err != nil {
				t.Fatal(err)
			}
			if emptied != tt.emptied {
				t.Fatalf("emptied=%v, want %v", emptied, tt.emptied)
			}
			if tt.emptied {
				return
			}
			if string(out) != tt.want {
				t.Errorf("got\n%s\nwant\n%s", out, tt.want)
			}
			if removed != (tt.want != tt.src) {
				t.Errorf("removed=%v", removed)
			}
		})
	}
}

// docWriter writes random documents in random layouts for the property test below.
type docWriter struct {
	r      *rand.Rand
	b      strings.Builder
	unit   string
	nl     string
	untidy bool
	serial int
}

func (w *docWriter) gap() {
	if w.untidy && w.r.Intn(3) == 0 {
		w.b.WriteString(strings.Repeat(" ", 1+w.r.Intn(3)))
	}
}

// member is a key with a function that writes its value at the given indentation.
type member struct {
	key   string
	value func(indent string)
}

func (w *docWriter) container(open, close byte, indent string, n int, item func(i int, indent string)) {
	w.b.WriteByte(open)
	spread := n > 0 && w.r.Intn(10) < 7
	for i := range n {
		if i > 0 {
			w.gap()
			w.b.WriteByte(',')
		}
		if spread {
			w.gap()
			w.b.WriteString(w.nl)
			w.b.WriteString(indent + w.unit)
		} else if i > 0 || w.r.Intn(2) == 0 {
			w.b.WriteByte(' ')
		}
		item(i, indent+w.unit)
	}
	w.gap()
	if spread {
		w.b.WriteString(w.nl)
		w.b.WriteString(indent)
	}
	w.b.WriteByte(close)
}

func (w *docWriter) object(indent string, members []member) {
	w.container('{', '}', indent, len(members), func(i int, indent string) {
		w.b.WriteString(quoteJSON(members[i].key))
		w.gap()
		w.b.WriteByte(':')
		if !w.untidy || w.r.Intn(2) == 0 {
			w.b.WriteByte(' ')
		}
		members[i].value(indent)
	})
}

func (w *docWriter) list(indent string, items []func(indent string)) {
	w.container('[', ']', indent, len(items), func(i int, indent string) { items[i](indent) })
}

func (w *docWriter) str(s string) func(string) {
	return func(string) { w.b.WriteString(quoteJSON(s)) }
}

func (w *docWriter) name() string {
	w.serial++
	return fmt.Sprintf("k%d", w.serial)
}

// anything writes a random value that has nothing to do with our entries.
func (w *docWriter) anything(depth int) func(string) {
	switch k := w.r.Intn(8); {
	case k == 0 && depth < 3:
		return func(indent string) {
			var ms []member
			for range w.r.Intn(4) {
				ms = append(ms, member{w.name(), w.anything(depth + 1)})
			}
			w.object(indent, ms)
		}
	case k == 1 && depth < 3:
		return func(indent string) {
			var items []func(string)
			for range w.r.Intn(4) {
				items = append(items, w.anything(depth+1))
			}
			w.list(indent, items)
		}
	case k == 2:
		return func(string) {
			w.b.WriteString([]string{"true", "false", "null", "0", "-12", "3.25", "1e-9"}[w.r.Intn(7)])
		}
	default:
		return w.str([]string{"x", "a b", "é", "say \"hi\"", "C:\\path", "Bash(npm run *)", "~/src", ""}[w.r.Intn(8)])
	}
}

func (w *docWriter) some(n int, f func() func(string)) func(string) {
	return func(indent string) {
		var items []func(string)
		for range n {
			items = append(items, f())
		}
		w.list(indent, items)
	}
}

func (w *docWriter) foreignGroup() func(string) {
	return func(indent string) {
		ms := []member{{"hooks", w.some(1+w.r.Intn(2), func() func(string) {
			return func(indent string) {
				w.object(indent, []member{{"type", w.str("command")}, {"command", w.str("echo " + w.name())}})
			}
		})}}
		if w.r.Intn(2) == 0 {
			ms = append([]member{{"matcher", w.str("startup")}}, ms...)
		}
		w.object(indent, ms)
	}
}

// settings writes a random settings file. Containers on the way to our entries are
// present or absent at random, but never present and empty: that is the one case where
// removal cannot know what was there before, and it has its own test.
func (w *docWriter) settings() string {
	var ms []member
	maybe := func(m member) {
		if w.r.Intn(2) == 0 {
			ms = append(ms, m)
		}
	}
	for range w.r.Intn(3) {
		ms = append(ms, member{w.name(), w.anything(0)})
	}
	maybe(member{"hooks", func(indent string) {
		events := []member{{[]string{"Stop", "PreToolUse", "SessionStart", "SessionEnd"}[w.r.Intn(4)], w.some(1+w.r.Intn(2), w.foreignGroup)}}
		if w.r.Intn(2) == 0 && events[0].key != "SessionStart" {
			events = append(events, member{"SessionStart", w.some(1, w.foreignGroup)})
		}
		w.object(indent, events)
	}})
	for range w.r.Intn(2) {
		ms = append(ms, member{w.name(), w.anything(0)})
	}
	maybe(member{"permissions", func(indent string) {
		inner := []member{{[]string{"allow", "deny", "ask"}[w.r.Intn(3)], w.some(1+w.r.Intn(3), func() func(string) { return w.str("Bash(" + w.name() + " *)") })}}
		w.object(indent, inner)
	}})
	maybe(member{"sandbox", func(indent string) {
		inner := []member{{"enabled", func(string) { w.b.WriteString("true") }}}
		if w.r.Intn(2) == 0 {
			inner = []member{{"filesystem", func(indent string) {
				w.object(indent, []member{{[]string{"allowWrite", "denyRead"}[w.r.Intn(2)], w.some(1+w.r.Intn(2), func() func(string) { return w.str("/" + w.name()) })}})
			}}}
		}
		w.object(indent, inner)
	}})
	for range w.r.Intn(2) {
		ms = append(ms, member{w.name(), w.anything(0)})
	}
	if len(ms) == 0 {
		ms = append(ms, member{w.name(), w.anything(0)})
	}
	w.object("", ms)
	if w.r.Intn(4) > 0 {
		w.b.WriteString(w.nl)
	}
	return w.b.String()
}

// The round trip holds on documents nobody wrote by hand: a thousand random settings
// files in random layouts.
func TestEntriesOnRandomDocuments(t *testing.T) {
	rnd := rand.New(rand.NewSource(20261210))
	for i := range 1000 {
		w := &docWriter{
			r:      rnd,
			unit:   []string{"  ", "    ", "\t", " "}[rnd.Intn(4)],
			nl:     []string{"\n", "\n", "\r\n"}[rnd.Intn(3)],
			untidy: rnd.Intn(4) == 0,
		}
		src := w.settings()
		if !json.Valid([]byte(src)) {
			t.Fatalf("document %d: the generator wrote invalid JSON:\n%s", i, src)
		}
		e := []entries{claudeEntries(true, "repo-3fa9"), claudeEntries(false, ""), codexEntries(), claudeEntries(true, "")}[rnd.Intn(4)]
		roundTrip(t, src, e)
		if t.Failed() {
			t.Fatalf("document %d:\n%s", i, src)
		}
	}
}

// pruned is a decoded document without its empty lists and objects, and without the
// members that this leaves empty: what a settings file means to a harness.
func pruned(v any) any {
	switch v := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for key, value := range v {
			if p := pruned(value); p != nil {
				out[key] = p
			}
		}
		if len(out) == 0 {
			return nil
		}
		return out
	case []any:
		if len(v) == 0 {
			return nil
		}
		return v
	}
	return v
}

// Removal gives a settings file back byte for byte, with one exception that it cannot
// help: a list or an object that stood empty on the way to init's entries, and a file
// that held nothing but such things. init fills what is there and creates what is not,
// and nothing in the file it leaves says which of the two it did: a file that was "{}"
// and a file that was not there come out as the same bytes. So removal has one answer
// for both, and it is the one that is right for a file init created: what its entries
// leave empty goes, up to the file itself. An empty list means to a harness what a
// missing one means, so the settings are the same either way; the bytes are not, and this
// test says exactly where.
func TestRemoveCannotTellAnEmptyContainerFromAMissingOne(t *testing.T) {
	tests := []struct {
		name   string
		before string
		after  string // what install and remove leave; "" means no file
	}{
		{"an empty object", "{}\n", ""},
		{"an empty hooks object", "{\"hooks\": {}}\n", ""},
		{"an empty hooks object on lines of its own", "{\n  \"hooks\": {}\n}\n", ""},
		{"an empty allow list beside a deny list",
			"{\n  \"permissions\": {\n    \"allow\": [],\n    \"deny\": [\"Read(./.env)\"]\n  }\n}\n",
			"{\n  \"permissions\": {\n    \"deny\": [\"Read(./.env)\"]\n  }\n}\n"},
		{"empty lists all the way",
			"{\n  \"model\": \"opus\",\n  \"hooks\": {\"SessionStart\": [], \"SessionEnd\": []},\n  \"permissions\": {\"allow\": []},\n  \"sandbox\": {\"filesystem\": {\"allowWrite\": []}}\n}\n",
			"{\n  \"model\": \"opus\"\n}\n"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := repo(t, map[string]string{".claude/settings.json": tt.before, ".claude/keep": ""})
			install(t, Options{Root: dir, Harnesses: []Harness{Claude}})
			res := remove(t, Options{Root: dir, Harnesses: []Harness{Claude}})
			got, err := os.ReadFile(filepath.Join(dir, ".claude/settings.json"))
			a := action(t, res, ".claude/settings.json")
			if tt.after == "" {
				// Nothing was left in it, so it went, and the report says so.
				if !os.IsNotExist(err) || a.Action != ActionRemoved {
					t.Fatalf("after install and remove the file is %q (%v), reported as %+v; want it removed", got, err, a)
				}
				if pruned(decode(t, tt.before)) != nil {
					t.Errorf("the file that went meant something: %s", tt.before)
				}
				return
			}
			if err != nil || string(got) != tt.after || a.Action != ActionUpdated {
				t.Fatalf("after install and remove the file is %q (%v), reported as %+v; want %q", got, err, a, tt.after)
			}
			// What it means is what it meant.
			if !reflect.DeepEqual(pruned(decode(t, string(got))), pruned(decode(t, tt.before))) {
				t.Errorf("the file means something else now:\n%s\nbefore:\n%s", got, tt.before)
			}
		})
	}

	// Why removal cannot do better: with and without the empty container, install
	// leaves the same bytes, so whatever removal makes of them is wrong for one of the two.
	for _, twins := range [][2]string{
		{"{}\n", ""},
		{"{\n  \"hooks\": {}\n}\n", ""},
		{"{\n  \"model\": \"opus\",\n  \"permissions\": {\n    \"deny\": [],\n    \"allow\": []\n  }\n}\n", "{\n  \"model\": \"opus\",\n  \"permissions\": {\n    \"deny\": []\n  }\n}\n"},
	} {
		var installed [2]string
		for i, before := range twins {
			files := map[string]string{}
			if before != "" {
				files[".claude/settings.json"] = before
			}
			dir := repo(t, files)
			install(t, Options{Root: dir, Harnesses: []Harness{Claude}})
			installed[i] = readFile(t, dir, ".claude/settings.json")
		}
		if installed[0] != installed[1] {
			t.Errorf("install tells %q from %q after all:\n%s\n---\n%s", twins[0], twins[1], installed[0], installed[1])
		}
	}

	// The one case where the answer is known: behind a link the file was someone's
	// before init came, so it stays, as the empty object.
	dir := repo(t, map[string]string{"config/claude.json": "{}\n"})
	link(t, dir, "../config/claude.json", ".claude/settings.json")
	before := tree(t, dir)
	install(t, Options{Root: dir, Harnesses: []Harness{Claude}})
	remove(t, Options{Root: dir, Harnesses: []Harness{Claude}})
	sameTree(t, "after install and remove behind a link", tree(t, dir), before)
}

// Taking entries out is one pass that finds them, one that cuts them and one that reads
// the result, however often the file holds them. (It was once a pass per entry, which
// took the square of that: a megabyte of settings with a few hundred copies of the hooks
// kept --remove busy for eight seconds, and one with tens of thousands for an hour.)
func TestRemoveCleansAFileThatHoldsTheEntriesManyTimes(t *testing.T) {
	settings := func(copies int) string {
		return `{"permissions": {"allow": [` + strings.Repeat(`"Bash(bycatch prime *)", `, copies) + `"Bash(ls)"]}}` + "\n"
	}
	const cleaned = `{"permissions": {"allow": ["Bash(ls)"]}}` + "\n"
	for _, copies := range []int{1, 2000, 45000} {
		started := time.Now()
		out, removed, emptied, err := removeEntries([]byte(settings(copies)), everything())
		if err != nil || !removed || emptied || string(out) != cleaned {
			t.Errorf("%d copies: removed=%v emptied=%v err=%v, %d bytes left", copies, removed, emptied, err, len(out))
		}
		if took := time.Since(started); took > 5*time.Second {
			t.Errorf("%d copies took %v", copies, took)
		}
	}

	// The two files that took eight seconds: a megabyte each, mostly someone's, with
	// three hundred copies of a hook among it.
	hook := `{"hooks": [{"type": "command", "command": "` + hookCommand(hookStart, Claude) + `"}]}`
	const copies = 300
	src := `{"x": [` + strings.Repeat("0,", (1<<20-(len(hook)+1)*copies-200)/2) + `0], "hooks": {"SessionStart": [` +
		strings.TrimSuffix(strings.Repeat(hook+",", copies), ",") + `]}}`
	if len(src) > maxFileSize || len(src) < maxFileSize-1000 {
		t.Fatalf("the file is %d bytes", len(src))
	}
	dir := repo(t, map[string]string{".claude/settings.json": src, ".codex/hooks.json": src})
	started := time.Now()
	res := remove(t, Options{Root: dir})
	took := time.Since(started)
	for _, p := range []string{".claude/settings.json", ".codex/hooks.json"} {
		if a := action(t, res, p); a.Action != ActionUpdated {
			t.Errorf("%s reported as %+v, want updated", p, a)
		}
		if got := readFile(t, dir, p); strings.Contains(got, "bycatch hook") || !strings.HasPrefix(got, `{"x": [0,0,`) || !strings.HasSuffix(got, `0,0]}`) {
			t.Errorf("%s is %d bytes and ends with %q", p, len(got), got[max(0, len(got)-40):])
		}
	}
	// The race detector makes everything several times slower; without it this is a
	// fraction of a second.
	if took > 5*time.Second {
		t.Errorf("taking the hooks out of two files took %v", took)
	}
}

// removeEntriesOneByOne is removal as it was first written: find one entry, cut it out
// with every container that this leaves empty, read the file again, and so on until
// nothing is found. It is slow and plainly right, and the removal that does it all at
// once has to give the same bytes.
func removeEntriesOneByOne(src []byte, k known) (out []byte, removed, emptied bool, err error) {
	d, err := openJSON(src)
	if err != nil {
		return nil, false, false, err
	}
	for {
		n, err := d.ours(k)
		if err != nil {
			return nil, false, false, &leftError{err}
		}
		if n == nil {
			return d.src, removed, false, nil
		}
		// With n goes every container that it leaves empty, but never the top level.
		for n.parent != nil && len(n.parent.kids) == 1 {
			n = n.parent
		}
		c := n.parent
		if c == nil {
			if err := d.splice(d.root.start+1, d.root.end-1, ""); err != nil {
				return nil, false, false, &leftError{err}
			}
			return d.src, true, true, nil
		}
		// The last child goes together with the comma and the space before it; any other
		// child goes together with the comma and the space after it.
		if n.index == len(c.kids)-1 {
			err = d.splice(c.kids[n.index-1].end, n.end, "")
		} else {
			err = d.splice(c.childStart(n.index), c.childStart(n.index+1), "")
		}
		if err != nil {
			return nil, false, false, &leftError{err}
		}
		removed = true
	}
}

func TestRemoveAtOnceIsRemoveOneByOne(t *testing.T) {
	same := func(t *testing.T, src string) {
		t.Helper()
		out, removed, emptied, err := removeEntries([]byte(src), everything())
		wantOut, wantRemoved, wantEmptied, wantErr := removeEntriesOneByOne([]byte(src), everything())
		if (err == nil) != (wantErr == nil) || (err != nil && err.Error() != wantErr.Error()) {
			t.Fatalf("err %v, one by one %v\n%s", err, wantErr, src)
		}
		if string(out) != string(wantOut) || removed != wantRemoved || emptied != wantEmptied {
			t.Fatalf("removed=%v emptied=%v\n%s\none by one: removed=%v emptied=%v\n%s\nfrom:\n%s", removed, emptied, out, wantRemoved, wantEmptied, wantOut, src)
		}
	}
	start, end := hookCommand(hookStart, Claude), hookCommand(hookEnd, Codex)
	h := func(command string) string { return `{"type": "command", "command": "` + command + `"}` }
	for _, src := range []string{
		`{}`,
		`{"hooks": {"SessionStart": [{"hooks": [` + h(start) + `]}]}}`,
		`{"a": 1, "hooks": {"SessionStart": [{"hooks": [` + h(start) + `]}]}, "b": 2}`,
		`{"hooks": {"SessionStart": [{"matcher": "x", "hooks": [` + h(start) + `, ` + h(end) + `]}, {"hooks": [` + h("other") + `]}]}}`,
		`{"hooks": {"SessionStart": [{"hooks": [` + h(start) + `, ` + h("other") + `, ` + h(start) + `, ` + h(end) + `]}]}}`,
		`{"hooks": {"SessionStart": [{"hooks": [` + h("other") + `, ` + h(start) + `, ` + h(end) + `]}], "SessionEnd": [{"hooks": [` + h(end) + `]}]}, "z": 0}`,
		`{"hooks": {"A": [{"hooks": [` + h(start) + `]}], "A": [{"hooks": [` + h(end) + `]}]}}`,
		`{"hooks": {"A": [{"hooks": [` + h(start) + `], "hooks": []}]}}`,
		`{"hooks": {"A": [{"hooks": [{"command": "` + start + `", "command": "x"}]}]}}`,
		`{"hooks": {"A": [{"hooks": [` + h(start) + `]}]}, "hooks": {}}`,
		`{"permissions": {"allow": ["Bash(bycatch prime *)", "x", "Bash(bycatch add *)", "Bash(bycatch claim *)", "y", "Bash(bycatch show *)"]}}`,
		`{"permissions": {"allow": ["x", "Bash(bycatch prime *)", "Bash(bycatch add *)"], "deny": []}, "sandbox": {"filesystem": {"allowWrite": ["~/.local/share/bycatch/a-1"]}}}`,
		`{"sandbox": {"filesystem": {"allowWrite": ["~/.local/share/bycatch/a-1"]}, "filesystem": {"allowWrite": ["~/.local/share/bycatch/a-1"]}}}`,
		`{"permissions": {"allow": ["Bash(bycatch prime *)"]}, "hooks": {"SessionStart": [{"hooks": [` + h(start) + `]}]}}`,
		"{\n  \"hooks\": {\n    \"SessionEnd\": [\n      {\n        \"hooks\": [\n          " + h(end) + "\n        ]\n      },\n      {\"hooks\": [" + h("x") + "]}\n    ]\n  }\n}\n",
	} {
		same(t, src)
	}

	// And on documents nobody wrote by hand, with the entries added in the ways init
	// adds them, for one harness, for both, and more than once.
	rnd := rand.New(rand.NewSource(20261211))
	for i := range 600 {
		w := &docWriter{
			r:      rnd,
			unit:   []string{"  ", "    ", "\t", " "}[rnd.Intn(4)],
			nl:     []string{"\n", "\n", "\r\n"}[rnd.Intn(3)],
			untidy: rnd.Intn(4) == 0,
		}
		src := []byte(w.settings())
		for range rnd.Intn(4) {
			e := []entries{claudeEntries(true, "repo-3fa9"), claudeEntries(true, "other-0001"), codexEntries(), claudeEntries(false, "")}[rnd.Intn(4)]
			if out, _, err := addEntries(src, e); err == nil {
				src = out
			}
		}
		// A second copy of what is there, as a merge of two branches leaves it.
		if rnd.Intn(3) == 0 {
			twice := strings.Replace(string(src), `"Bash(bycatch show *)"`, `"Bash(bycatch show *)", "Bash(bycatch show *)", "Bash(ls)", "Bash(bycatch done *)"`, 1)
			if json.Valid([]byte(twice)) {
				src = []byte(twice)
			}
		}
		same(t, string(src))
		if t.Failed() {
			t.Fatalf("document %d", i)
		}
	}
}
