package setup

import (
	"fmt"
	"math/rand"
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// plainTOML turns what a reader made of a document into maps, lists and text, with
// "(value)" for everything that is neither: the shape init looks at. It takes the
// values of init's reader and those of the TOML library alike.
func plainTOML(v any) any {
	switch v := v.(type) {
	case *tomlTable:
		out := map[string]any{}
		for key, value := range v.vals {
			out[key] = plainTOML(value)
		}
		return out
	case *tomlTables:
		out := make([]any, len(v.items))
		for i, item := range v.items {
			out[i] = plainTOML(item)
		}
		return out
	case map[string]any:
		out := map[string]any{}
		for key, value := range v {
			out[key] = plainTOML(value)
		}
		return out
	case []map[string]any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = plainTOML(item)
		}
		return out
	case []any:
		out := make([]any, len(v))
		for i, item := range v {
			out[i] = plainTOML(item)
		}
		return out
	case string:
		return v
	}
	return "(value)"
}

// byTheLibrary reads a document with the TOML library, the reader that the rest of the
// program uses.
func byTheLibrary(src string) (any, error) {
	var doc map[string]any
	if err := toml.Unmarshal([]byte(src), &doc); err != nil {
		return nil, err
	}
	if doc == nil {
		doc = map[string]any{}
	}
	return plainTOML(doc), nil
}

// init reads TOML itself, so what it reads has to be what the library reads: for the
// files init writes, for configuration as people write it, and for the corners of the
// syntax.
func TestTOMLReaderAgreesWithTheLibrary(t *testing.T) {
	valid := []string{
		"",
		"\n\n# nothing but a comment\n",
		projectFileText("team-backlog"),
		inlineHooksSnippet(harnessHooks(Codex)),
		codexInlineHooksConfig,
		"model = \"gpt-5\"\n\n[shell_environment_policy]\ninherit = \"core\"\nset = { BYCATCH_SERVER = \"https://backlog.example.net\", CI = \"1\", PATH = \"./bin:/usr/bin\" }\n",
		"a = 1\nb = -17\nc = +0\nd = 1_000\ne = 0xDEAD_beef\nf = 0o755\ng = 0b1101\n",
		"a = 1.5\nb = -0.01\nc = 5e+22\nd = 6.626e-34\ne = 1_0.0_1\nf = inf\ng = -inf\nh = nan\ni = +nan\n",
		"a = true\nb = false\n",
		"a = 1979-05-27T07:32:00Z\nb = 1979-05-27 07:32:00-07:00\nc = 1979-05-27T00:32:00.999999\nd = 1979-05-27\ne = 07:32:00\nf = 00:32:00.5\n",
		"a = \"text with \\\"quotes\\\", a tab\\t, \\u00e9 and \\U0001F600\"\nb = 'C:\\Users\\x'\nc = \"\"\nd = ''\n",
		"a = \"\"\"\nline one\nline two\\\n      joined\"\"\"\nb = '''\nraw \\n text\n'''\nc = \"\"\"two \"\" quotes\"\"\"\nd = \"\"\"ends with one\"\"\"\"\ne = '''it's'''\nf = \"\"\"\"\"\"\n",
		"bare-key_1 = 1\n\"quoted key\" = 2\n'literal.key' = 3\n\"\" = 4\n1234 = 5\n",
		"a.b.c = 1\na.b.d = 2\na.e = 3\n\"x\".'y' . z = 4\n",
		"[a]\nx = 1\n[a.b]\ny = 2\n[c.d.e]\nz = 3\n[c]\nw = 4\n[c.d]\nv = 5\n",
		"[fruit]\napple.color = \"red\"\napple.taste.sweet = true\n[fruit.apple.texture]\nsmooth = true\n",
		"[[a]]\nx = 1\n[[a]]\nx = 2\n[a.b]\ny = 3\n[[a.c]]\nz = 4\n[[a.c]]\nz = 5\n[[a]]\n",
		"a = [1, 2, 3]\nb = [\n  \"x\",  # why\n  \"y\",\n]\nc = [[1, 2], [\"a\"], []]\nd = [ { x = 1 }, { x = 2, y = { z = \"deep\" } } ]\ne = []\n",
		"a = { b = 1, c.d = \"two\", \"e f\" = [1, { g = true }] }\nh = {}\n",
		"a = {\n  b = 1,\n  c = 2, # the last comma is TOML 1.1\n}\n",
		"   [ a . b ]   # spaces\n\t x \t=\t 1 \t# and tabs\n",
		"a = 1\r\nb = \"two\"\r\n[c]\r\nd = '''\r\nx\r\n'''\r\n",
		"\ufeffa = 1\n",
		"# " + strings.Repeat(".", 500) + "\nhosts = [" + strings.Repeat(`"a.example.com", `, 60) + "]\n# " + strings.Repeat("[{", 20000) + "\n",
		"a = 1 # no line ending at the end",
		"apple.type = \"fruit\"\norange.type = \"fruit\"\napple.skin = \"thin\"\n[x.y.z.w]\n[x]\n[a]\nb.c = 1\n[a.d]\n[a.b.e]\n",
		"[[a]]\n[[a.b]]\n[a.b.c]\n[[a.b]]\n[a.b.c]\n[[a]]\n",
		"a = 1e5\nb = 1E-2\nc = 1979-05-27t07:32:00z\nd = 07:32\ne = 1979-05-27T07:32Z\nf = 0e0\ng = \"\\e\\x41\"\n",
		"a = {b.c = 1, b.d = 2}\nb = {\n}\n",
	}
	for _, src := range valid {
		want, err := byTheLibrary(src)
		if err != nil {
			t.Fatalf("the library does not read this: %v\n%s", err, src)
		}
		doc, err := decodeTOML([]byte(src))
		if err != nil {
			t.Errorf("%v\n%s", err, src)
			continue
		}
		if got := plainTOML(doc); !reflect.DeepEqual(got, want) {
			t.Errorf("read as\n%v\nthe library reads\n%v\nfrom\n%s", got, want, src)
		}
	}

	// What neither reads.
	for _, src := range []string{
		"a = \n", "a\n", "= 1\n", "a = 1 b = 2\n", "a = 1\na = 2\n", "a = 1\na.b = 2\n",
		"[a]\n[a]\n", "[a]\nb = 1\n[a.b]\n", "[[a]]\n[a]\n", "a = 1\n[a]\n", "a = 1\n[a.b]\n", "[a.b]\n[[a]]\n",
		"a = { b = 1, b = 2 }\n", "a = [1]\n[a.b]\n", "a = [{b=1}]\n[[a]]\n", "[a]\n[a.b]\n[a]\n",
		"a = \"\"\"\"\"\"\"\"\"\n", "a = 0xFF_\n", "a = +0x1\n",
		"[a\n", "[a]]\n", "[[a]\n", "[]\n", "[a.]\n", "a. = 1\n", "a..b = 1\n",
		"a = [1, 2\n", "a = [1 2]\n", "a = { b = 1\n", "a = { b }\n",
		"a = \"x\n", "a = 'x\n", "a = \"\"\"x\n", "a = \"\\q\"\n", "a = \"\\u12\"\n", "a = \"\\ud800\"\n", "a = \"x\" y\n",
		"a = 01\n", "a = 1_\n", "a = 1__0\n", "a = 0x\n", "a = 1.\n", "a = .5\n", "a = truth\n", "a = 1979-05-27T\n", "a = +\n",
		"a = \"\x01\"\n", "# a \x00 comment\n", "a = 1\rb = 2\n", "a = \"\xff\"\n", "\"\"\"a\"\"\" = 1\n",
	} {
		if _, err := byTheLibrary(src); err == nil {
			t.Fatalf("the library reads this: %q", src)
		}
		if doc, err := decodeTOML([]byte(src)); err == nil {
			t.Errorf("read %q as %v", src, plainTOML(doc))
		} else if unreadTOML(err) || !strings.HasPrefix(err.Error(), "line ") || len(err.Error()) > 120 {
			t.Errorf("%q: %v", src, err)
		}
	}

	// And what TOML does not allow and the library lets pass: a table or a key that is
	// defined a second time in one of the ways below. The reader Codex uses refuses these
	// as the specification does, and so does init's.
	for src, why := range map[string]string{
		"a.b = 1\na = 2\n":             "line 2: a key is defined twice",
		"a = { b = 1 }\na.c = 2\n":     "line 2: a key reaches into a table that is defined elsewhere",
		"a = {b = {c = 1}, b.d = 2}\n": "line 1: a key reaches into a table that is defined elsewhere",
		"[a.b]\n[a]\nb.c = 1\n":        "line 3: a key reaches into a table that is defined elsewhere",
		"a = [1]\na.b = 1\n":           "line 2: a key leads through a key that is not a table",
		"[a]\nb.c = 1\n[a.b]\n":        "line 3: a table is defined twice",
		"a = { b = 1 }\n[a.c]\n":       "line 2: a table name leads into a table that was written out as a value",
	} {
		if _, err := decodeTOML([]byte(src)); err == nil || err.Error() != why {
			t.Errorf("%q: %v, want %s", src, err, why)
		}
	}
}

// redefined reports whether the reader refused a document for a table or a key that is
// defined a second time, which is where the TOML library is more lenient than TOML.
func redefined(err error) bool {
	for _, what := range []string{
		"a key is defined twice", "a key reaches into a table that is defined elsewhere", "a key leads through a key that is not a table",
		"a table is defined twice", "a table name leads into a table that was written out as a value",
		"a table name leads through a key that is not a table", "a table has the name of an array of tables", "a table has the name of a key that is not a table",
	} {
		if strings.HasSuffix(err.Error(), ": "+what) {
			return true
		}
	}
	return false
}

// Numbers, dates and times are kept as they are written, and init uses none of them, but
// what has the form of one decides whether a file is TOML. The forms, one by one.
func TestTOMLValuesThatAreNotText(t *testing.T) {
	for _, v := range []string{
		"true", "false", "0", "-0", "+7", "24", "9_223", "1_2.3_4e5_6", "3.14", "+0.0", "0.0", "0.5e-3", "1e06", "1E5", "1e+5", "0e0",
		"0xdead_BEEF", "0o17", "0b1_0", "inf", "+inf", "-inf", "nan", "-nan",
		"1979-05-27", "1979-05-27T07:32:00Z", "1979-05-27T07:32:00+01:00", "1979-05-27T07:32-08:00", "1979-05-27 07:32", "1979-05-27t07:32:00.5z",
		"1979-05-27T00:32:00.999999", "07:32", "07:32:00", "07:32:00.123",
	} {
		src := "a = " + v + " # so\nb = [" + v + ", " + v + "]\nc = { d = " + v + " }\n"
		if _, err := byTheLibrary(src); err != nil {
			t.Fatalf("the library does not read %s: %v", v, err)
		}
		doc, err := decodeTOML([]byte(src))
		if err != nil {
			t.Errorf("%s: %v", v, err)
			continue
		}
		if got := doc.vals["a"]; got != tomlScalar(v) {
			t.Errorf("%s read as %#v", v, got)
		}
		if _, isText := doc.text("a"); isText || len(doc.list("b")) != 2 || !doc.table("c").has("d") {
			t.Errorf("%s: read as %v", v, plainTOML(doc))
		}
	}
	for _, v := range []string{
		"TRUE", "true1", "truth", "+", "-", "--1", "00", "-01", "0_", "_1", "0_0", "1__2", "1_000_", ".5", "5.", "1.", "1.2.3", "1._5", "1.5_", "1.e5",
		"1e", "0e", "e5", "1_e5", "1e_5", "1e5.5", "0x", "0X1F", "0x_1", "0x1G", "0xFF_", "+0x1", "0o", "0o8", "-0o7", "0b", "0b2", "Inf", "NaN", "+inf2", "nan1",
		"1979-5-27", "1979-05-27T", "1979-05-27T07", "1979-05-27T07:32:00.", "1979-05-27T07:32:00+01", "1979-05-27T07:32:00+0100",
		"07:32:", "07:32:00Z", "07:32:00+01:00", strings.Repeat("1", 200),
	} {
		src := "a = " + v + "\n"
		if _, err := byTheLibrary(src); err == nil {
			t.Fatalf("the library reads %s", v)
		}
		if _, err := decodeTOML([]byte(src)); err == nil || err.Error() != "line 1: a value is neither text nor a number, a date, an array or a table" {
			t.Errorf("%s: %v", v, err)
		}
	}
}

// And on documents nobody wrote by hand: tables, arrays of tables, dotted keys and
// values inside one another, put together at random.
func TestTOMLReaderAgreesWithTheLibraryOnRandomDocuments(t *testing.T) {
	rnd := rand.New(rand.NewSource(20261211))
	names := []string{"a", "b", "c", "hooks", "set", "x-1", "\"q r\"", "'s.t'"}
	name := func() string { return names[rnd.Intn(len(names))] }
	var value func(depth int) string
	value = func(depth int) string {
		switch n := rnd.Intn(9); {
		case n < 2:
			return fmt.Sprintf("%q", []string{"text", "bycatch hook session-start", "a.b", "#no", "[x]"}[rnd.Intn(5)])
		case n == 2:
			return []string{"1", "-2.5", "true", "1979-05-27", "0x1F", "'lit'"}[rnd.Intn(6)]
		case n < 5 && depth < 3:
			var items []string
			for range rnd.Intn(4) {
				items = append(items, value(depth+1))
			}
			return "[" + strings.Join(items, []string{", ", ",\n  ", " , "}[rnd.Intn(3)]) + "]"
		case n < 7 && depth < 3:
			var members []string
			for range rnd.Intn(4) {
				key := name()
				if rnd.Intn(4) == 0 {
					key += "." + name()
				}
				members = append(members, key+" = "+value(depth+1))
			}
			return "{ " + strings.Join(members, ", ") + " }"
		}
		return "\"\"\"\nmore\ntext\"\"\""
	}
	agreed, refused, twice, lenient := 0, 0, 0, 0
	for i := range 4000 {
		var b strings.Builder
		for range 1 + rnd.Intn(8) {
			switch rnd.Intn(6) {
			case 0:
				b.WriteString("[" + name() + "]\n")
			case 1:
				b.WriteString("[" + name() + "." + name() + "]\n")
			case 2:
				b.WriteString("[[" + name() + "]]\n")
			case 3:
				b.WriteString("[[" + name() + "." + name() + "]]\n")
			case 4:
				b.WriteString(name() + "." + name() + " = " + value(0) + "\n")
			default:
				b.WriteString(name() + " = " + value(0) + " # so\n")
			}
		}
		src := b.String()
		want, wantErr := byTheLibrary(src)
		doc, err := decodeTOML([]byte(src))
		switch {
		case wantErr != nil && err == nil:
			lenient++
		case wantErr != nil:
			// Where init's reader is unsure whether TOML allows something it allows it
			// (toml.go), so it may read what the library refuses. It must not be the other
			// way round, with one exception: the library lets some tables and keys be
			// defined a second time, which TOML does not.
			refused++
		case err != nil && redefined(err):
			twice++
		case err != nil:
			t.Fatalf("document %d: %v, and the library reads it as %v\n%s", i, err, want, src)
		default:
			agreed++
			if got := plainTOML(doc); !reflect.DeepEqual(got, want) {
				t.Fatalf("document %d read as\n%v\nthe library reads\n%v\nfrom\n%s", i, got, want, src)
			}
		}
	}
	// The generator has to produce both kinds, or the test says little.
	if agreed < 500 || refused < 500 || twice > agreed {
		t.Errorf("%d documents agreed on, %d refused by both, %d by init for a second definition", agreed, refused, twice)
	}
	t.Logf("%d documents agreed on, %d refused by both, %d by init for a second definition, %d by the library alone", agreed, refused, twice, lenient)
}

// cost measures what reading a document takes.
func cost(read func()) (took time.Duration, megabytes uint64) {
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	start := time.Now()
	read()
	took = time.Since(start)
	runtime.ReadMemStats(&after)
	return took, (after.TotalAlloc - before.TotalAlloc) >> 20
}

// The TOML library takes time and memory that grow with the square of several things a
// file can have: inline tables inside one another, the parts of a key, and the length of
// a table's name times the keys under it. Twenty kilobytes of the first cost it three
// gigabytes, and no bound that ordinary files pass keeps such files out. So init reads
// the two TOML files itself, in time and memory that grow with the size of the file, and
// these are the files that showed the difference. Each is far smaller than the megabyte
// init reads.
func TestTOMLReaderCostsWhatTheFileWeighs(t *testing.T) {
	key := strings.TrimSuffix(strings.Repeat("a.", 100), ".")
	var keys strings.Builder
	for i := range 80000 {
		fmt.Fprintf(&keys, "k%d=1\n", i)
	}
	var dotted strings.Builder
	for i := range 4800 {
		fmt.Fprintf(&dotted, "%sk%d = 1\n", strings.Repeat("a.", 98), i)
	}
	files := map[string]string{
		"5,000 inline tables on one line":       "x = " + strings.Repeat("{a=", 5000) + "1" + strings.Repeat("}", 5000) + "\n",
		"9,999 inline tables on one line":       "x = " + strings.Repeat("{a=", 9999) + "1" + strings.Repeat("}", 9999) + "\n",
		"100 inline tables with 100-part keys":  "x = " + strings.Repeat("{\n"+key+" = ", 100) + "1" + strings.Repeat("\n}", 100) + "\n",
		"1,000 inline tables with such keys":    "x = " + strings.Repeat("{\n"+key+" = ", 1000) + "1" + strings.Repeat("\n}", 1000) + "\n",
		"a key of 40,000 parts":                 strings.Repeat("a.", 40000) + "a = 1\n",
		"a table of 400,000 parts":              "[" + strings.Repeat("a.", 400000) + "a]\nx = 1\n",
		"half a million nested arrays":          "x = " + strings.Repeat("[", 500000) + strings.Repeat("]", 500000) + "\n",
		"arrays that are not closed":            "x = " + strings.Repeat("[", 1000000) + "\n",
		"a long table name over 80,000 keys":    "[" + strings.Repeat("a", 200000) + "]\n" + keys.String(),
		"80,000 keys under 99 parts":            "[" + strings.TrimSuffix(strings.Repeat("abc.", 99), ".") + "]\n" + keys.String(),
		"100,000 tables":                        strings.Repeat("[[t]]\nv = { a = 1 }\n", 50000),
		"a megabyte of empty inline tables":     "x = [" + strings.Repeat("{},", 340000) + "]\n",
		"a megabyte of keys with 99 parts":      dotted.String(),
		"a megabyte of text that is never shut": "x = \"\"\"" + strings.Repeat("\"\" ", 250000),
		"a number of a megabyte":                "x = " + strings.Repeat("1", 1<<20-10) + "\n",
	}
	for name, src := range files {
		if len(src) > maxFileSize {
			t.Fatalf("%s: %d bytes", name, len(src))
		}
		took, mb := cost(func() { decodeTOML([]byte(src)) })
		if mb > 100 || took > 5*time.Second {
			t.Errorf("%s: %d bytes cost %d MB and %v", name, len(src), mb, took)
		}
		t.Logf("%s: %d bytes cost %d MB and %v", name, len(src), mb, took)
	}

	// The same holds for a whole run, where the file is the project file or the Codex
	// config file, in an install and in a removal.
	deep := files["9,999 inline tables on one line"]
	for _, p := range []string{".bycatch.toml", ".codex/config.toml"} {
		dir := repo(t, map[string]string{p: deep})
		took, mb := cost(func() {
			Install(Options{Root: dir, Rand: suffix()})
			Remove(Options{Root: dir})
		})
		if mb > 100 || took > 5*time.Second {
			t.Errorf("%s with 9,999 inline tables: install and remove cost %d MB and %v", p, mb, took)
		}
	}
}

// Two things are bounded, because the reader calls itself for a value inside another
// and makes a table for every part of a key: how deep values stand inside one another,
// and how many parts a key has. A file beyond either is not read to the end, which is
// said as what it is and not as a mistake in the file. Nothing else about a file is
// counted: dots and brackets in comments and in text are comments and text.
func TestTOMLBounds(t *testing.T) {
	const project = "project = \"team-backlog\"\n"
	nest := func(open, shut string, levels int) string {
		return "x = " + strings.Repeat(open, levels) + "1" + strings.Repeat(shut, levels) + "\n"
	}
	parts := func(n int) string { return strings.TrimSuffix(strings.Repeat("a.", n), ".") }

	for name, rest := range map[string]string{
		"arrays as deep as the bound":        nest("[", "]", tomlMaxDepth),
		"inline tables as deep as the bound": nest("{a=", "}", tomlMaxDepth),
		"a key of as many parts":             parts(tomlMaxParts) + " = 1\n[" + parts(tomlMaxParts-1) + ".b]\n",
		"dots in a comment":                  "# " + strings.Repeat(".", 100000) + "\n",
		"dots in text":                       "s = \"" + strings.Repeat(".", 100000) + "\"\n",
		"brackets in a comment":              "# " + strings.Repeat("[{", 100000) + "\n",
		"brackets in text":                   "s = '" + strings.Repeat("[{", 100000) + "'\n",
		"host names on one line":             "hosts = [" + strings.Repeat(`"a.example.com", `, 5000) + "]\n",
		"many arrays, none in another":       strings.Repeat("[[t]]\nv = [[1], [2], { a = [3] }]\n", 5000),
	} {
		pf, err := parseProjectFile([]byte(project + rest))
		if err != nil || pf.Project != "team-backlog" {
			t.Errorf("%s: %+v, %v", name, pf, err)
		}
	}
	for name, tt := range map[string]struct {
		toml string
		want error
	}{
		"one array more":        {nest("[", "]", tomlMaxDepth+1), errTOMLDepth},
		"one inline table more": {nest("{a=", "}", tomlMaxDepth+1), errTOMLDepth},
		"both, in turn":         {nest("[{a=", "}]", tomlMaxDepth/2+1), errTOMLDepth},
		"one part more":         {parts(tomlMaxParts+1) + " = 1\n", errTOMLParts},
		"in a table name":       {"[" + parts(tomlMaxParts+1) + "]\n", errTOMLParts},
		"in an inline table":    {"x = { " + parts(tomlMaxParts+1) + " = 1 }\n", errTOMLParts},
	} {
		if _, err := parseProjectFile([]byte(project + tt.toml)); err != tt.want || !unreadTOML(err) {
			t.Errorf("%s: %v, want %v", name, err, tt.want)
		}
	}
	if _, err := parseProjectFile([]byte("project = \n")); err == nil || unreadTOML(err) {
		t.Errorf("a file that is not TOML: %v, want where it stops being TOML", err)
	}

	// A large configuration as people write it is read as ever.
	var wide strings.Builder
	wide.WriteString("model = \"gpt-5\"\n")
	for i := range 500 {
		wide.WriteString("\n[mcp_servers.s" + strings.Repeat("x", i%7) + string(rune('a'+i%26)) + string(rune('a'+i/26)) + "]\ncommand = \"run\"\nargs = [\"--flag\", \"{value}\", \"https://example.com/a.b.c\"]\n")
	}
	wide.WriteString("\n" + inlineHooksSnippet(harnessHooks(Codex)))
	if cfg := readCodexConfig([]byte(wide.String())); cfg.err != nil || !cfg.inline || !cfg.hasOurs {
		t.Errorf("a configuration with 500 tables: %+v", cfg)
	}
}

// What a run makes of a TOML file beyond the bounds, or of one that is not TOML: the
// project file stops an install, since nothing can be named after a project that was not
// read, and the Codex config file, which init only looks into, is passed over with a note.
func TestTOMLThatIsNotRead(t *testing.T) {
	const deep = "it holds values more than 100 deep inside one another"
	const long = "it has a key of more than 100 parts"
	nest := func(open, shut string, levels int) string {
		return "x = " + strings.Repeat(open, levels) + "1" + strings.Repeat(shut, levels) + "\n"
	}
	hostile := []struct{ name, toml, why string }{
		{"half a million nested arrays", nest("[", "]", 500000), deep},
		{"nested inline tables", nest("{a=", "}", 200000), deep},
		{"both, nested in turn", nest("[{a=", "}]", 150000), deep},
		{"arrays that are not closed", "x = " + strings.Repeat("[", 1000000) + "\n", deep},
		{"a key of 40,000 parts", strings.Repeat("a.", 40000) + "a = 1\n", long},
		{"a table of 40,000 parts", "[" + strings.Repeat("a.", 40000) + "a]\nx = 1\n", long},
		{"a key of 400,000 parts", strings.Repeat("a.", 400000) + "a = 1\n", long},
	}
	for _, tt := range hostile {
		t.Run("a project file with "+tt.name, func(t *testing.T) {
			dir := repo(t, map[string]string{".bycatch.toml": "project = \"p\"\n" + tt.toml, "README.md": "hello\n"})
			before := tree(t, dir)
			_, err := Install(Options{Root: dir, Rand: suffix()})
			if err == nil {
				t.Fatal("install: no error")
			}
			e := apiError(t, err, api.CodeConflict)
			if !strings.Contains(e.Message, ".bycatch.toml exists but was not read: "+tt.why) || !strings.Contains(e.Hints[0], "fix .bycatch.toml, or delete it") {
				t.Errorf("install: %s / %q", e.Message, e.Hints)
			}
			sameTree(t, "after the refused install", tree(t, dir), before)

			// Removal does not need what the file says: it goes, like any project file.
			res := remove(t, Options{Root: dir})
			if a := action(t, res, ".bycatch.toml"); a.Action != ActionRemoved || res.Project != "" {
				t.Errorf("remove reports %+v and project %q", a, res.Project)
			}
			sameTree(t, "after remove", tree(t, dir), map[string]string{"README.md": "hello\n"})
		})

		t.Run("a Codex config file with "+tt.name, func(t *testing.T) {
			dir := repo(t, map[string]string{".codex/config.toml": tt.toml})
			before := tree(t, dir)
			res := install(t, Options{Root: dir})
			a := action(t, res, ".codex/hooks.json")
			if a.Action != ActionCreated || !strings.Contains(a.Note, ".codex/config.toml was not read ("+tt.why) || !strings.Contains(a.Note, "could not be checked for hooks of its own") {
				t.Errorf(".codex/hooks.json reported as %+v, want created with a note that the config file was not read", a)
			}
			if again := action(t, install(t, Options{Root: dir}), ".codex/hooks.json"); again.Action != ActionUnchanged || again.Note != a.Note {
				t.Errorf("second install reports %+v", again)
			}
			remove(t, Options{Root: dir})
			sameTree(t, "after remove", tree(t, dir), before)
		})
	}

	t.Run("a project file that is not TOML", func(t *testing.T) {
		dir := repo(t, map[string]string{".bycatch.toml": "project = \"p\"\nserver = " + strings.Repeat("Z", 900000) + "\n"})
		_, err := Install(Options{Root: dir, Rand: suffix()})
		if err == nil {
			t.Fatal("install: no error")
		}
		if e := apiError(t, err, api.CodeConflict); e.Message != ".bycatch.toml exists but could not be read as TOML (line 2: a value is neither text nor a number, a date, an array or a table)" {
			t.Errorf("install: %s", e.Message)
		}
	})

	// A config file that is not read may still spell the hooks; removal says so.
	t.Run("a config file that is not read and names the hooks", func(t *testing.T) {
		dir := repo(t, map[string]string{".codex/config.toml": inlineHooksSnippet(harnessHooks(Codex)) + hostile[0].toml})
		a := action(t, remove(t, Options{Root: dir}), ".codex/config.toml")
		if a.Action != ActionSkipped || !strings.Contains(a.Note, "could not be read as TOML and names the hooks") || !strings.Contains(a.Note, "`bycatch hook`") {
			t.Errorf(".codex/config.toml reported as %+v", a)
		}
		// The same for one that is simply not TOML.
		dir = repo(t, map[string]string{".codex/config.toml": inlineHooksSnippet(harnessHooks(Codex)) + "model = \n"})
		if a := action(t, remove(t, Options{Root: dir}), ".codex/config.toml"); a.Action != ActionSkipped {
			t.Errorf(".codex/config.toml reported as %+v", a)
		}
		// And nothing is said about a broken file that does not name them.
		dir = repo(t, map[string]string{".codex/config.toml": "model = \n"})
		if _, ok := actions(remove(t, Options{Root: dir}))[".codex/config.toml"]; ok {
			t.Error("remove reports a config file that has nothing of init's")
		}
	})
}
