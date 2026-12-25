package homes

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/home"
)

// Every entry says what the packages that read the list rely on.
func TestEveryEntryIsWhole(t *testing.T) {
	taken := map[string]string{"is": "every kind", "home": "every kind", "place": "every kind", "needs": "every kind", "lifetime": "every kind"}
	keys := map[string]bool{"agent": true, "buffer": true, "undecided": true, "later": true}
	names := map[string]bool{}
	for _, h := range All() {
		if h.Name == "" || names[h.Name] || h.Offer.Name == "" || h.Offer.Reaches == 0 || h.Offer.Asks == "" || h.Offer.OpenTo == "" {
			t.Errorf("%q: the name or what it offers is missing, or the name is taken: %+v", h.Name, h.Offer)
		}
		names[h.Name] = true
		a := h.Adapter
		if a == nil {
			if (h.Item == "") == (h.Place == "") {
				t.Errorf("%s: an entry without an adapter says what an item becomes there, or where it goes", h.Name)
			}
			if h.Always {
				t.Errorf("%s: only what bycatch does itself is there in every project", h.Name)
			}
			if f := h.Former; f != nil {
				// A former home is read into the words that every entry of a place has.
				if keys[f.Key] || len(f.Answers) == 0 || f.With == nil || f.How == nil || f.Marks == nil || !Each(h.Place) || strings.Contains(h.Place, "{") {
					t.Errorf("%s: the key %q is taken, or a part is missing", h.Name, f.Key)
				}
				for _, key := range append([]string{f.Key}, f.Answers...) {
					if keys[key] {
						t.Errorf("%s: the answer %q belongs to another home", h.Name, key)
					}
					keys[key] = true
				}
				for _, key := range f.Settings {
					if taken[key] != "" {
						t.Errorf("%s: the setting %s belongs to %s already", h.Name, key, taken[key])
					}
					taken[key] = h.Name
				}
			}
			continue
		}
		if !regexp.MustCompile(`^[a-z][a-z-]*$`).MatchString(a.Key) || keys[a.Key] || len(a.Answers) == 0 || a.Goes == nil || a.Doc == "" {
			t.Errorf("%s: the key %q is taken or no word, or a part is missing", h.Name, a.Key)
		}
		for _, word := range append([]string{a.Key}, a.Answers...) {
			if keys[word] {
				t.Errorf("%s: the answer %q belongs to another home", h.Name, word)
			}
			keys[word] = true
		}
		for _, set := range a.Settings {
			if taken[set.Key] != "" || set.Check == nil {
				t.Errorf("%s: the setting %s belongs to %s already, or nothing checks it", h.Name, set.Key, taken[set.Key])
			}
			taken[set.Key] = h.Name
		}
		if a.Default != nil && len(a.Settings) == 0 || (a.Takes == nil) != (a.Form == "") || (a.Takes == nil) != (a.Example == "") {
			t.Errorf("%s: a default needs a setting, and an answer of its own needs a form and an example", h.Name)
		}
		// What the entry claims is what the adapter says of itself.
		made := a.New(home.Place{Root: t.TempDir()})
		if made.Safety() != h.Offer.Safe {
			t.Errorf("%s: the list says safety %v, the home %v", h.Name, h.Offer.Safe, made.Safety())
		}
		if a.Together != h.Offer.Together {
			t.Errorf("%s: whether two can add at once is said in two ways", h.Name)
		}
	}
}

func TestHosts(t *testing.T) {
	got := Hosts([]string{"git@github.com:a/b", "ssh://git@ssh.github.com:443/a/b", "https://www.github.com/a", "https://u:p@GitLab.com/x", "work:a/b", "/srv/git/x", `C:\git\x`, "file:///x", "https://evil\x1b.test/", "../up"})
	if want := []string{"github.com", "gitlab.com"}; !reflect.DeepEqual(got, want) {
		t.Errorf("hosts %q, want %q", got, want)
	}
}

// speaksOfTools are the places that name a tool for a reason of their own.
var speaksOfTools = map[string]string{
	"internal/account/web":        "the service people sign in with, which is no home for items",
	"internal/service":            "the settings of that service",
	"internal/project/address.go": "hosts of Git repositories, for the address one was cloned from",
	"internal/rank":               "words that mean the same, for finding duplicates",
	"internal/seed":               "made-up tasks for tests and measurements",
	"internal/rules/rulestest":    "a rules file for tests",
	"internal/setup/setup.go":     "an example of where a sent item can be read by others",
	"internal/secret":             "what the keys of well-known services look like",
}

// A home is described in one place. General code that needs the name of one, or its package,
// would have to be changed for the next home as well.
func TestNoHomeIsNamedOutsideTheList(t *testing.T) {
	root := filepath.Join("..", "..")
	var names, keys []string
	for _, h := range All() {
		names = append(names, h.Words...)
		if h.Adapter != nil {
			// A key can be an ordinary word, such as the name of a format: it counts where it
			// is used as one.
			keys = append(keys, h.Adapter.Key)
		}
		if h.Former != nil {
			names = append(names, h.Former.Key)
		}
	}
	used := map[string]bool{}
	files := 0
	check := func(file, text string) {
		in := words(text)
		for _, name := range append(slices.Clone(names), keys...) {
			as := strings.Contains(in, "-"+name+"-")
			if slices.Contains(keys, name) {
				as = text == name || strings.Contains(text, strconv.Quote(name))
			}
			if !as {
				continue
			}
			for place := range speaksOfTools {
				if file == place || strings.HasPrefix(file, place+"/") {
					used[place] = true
					return
				}
			}
			t.Errorf("%s names the home %s: %q\nwhat has to be known about a home belongs in its entry (internal/homes) or its adapter", file, name, text)
		}
	}
	for _, top := range []string{"cmd", "internal"} {
		err := filepath.WalkDir(filepath.Join(root, top), func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			rel, _ := filepath.Rel(root, p)
			rel = filepath.ToSlash(rel)
			if d.IsDir() {
				// The list, and the packages of the adapters. What is general in the contract
				// for homes is read like everything else.
				if rel == "internal/homes" || filepath.ToSlash(filepath.Dir(rel)) == "internal/home" {
					return filepath.SkipDir
				}
				return nil
			}
			if strings.HasSuffix(rel, ".tmpl") || strings.HasSuffix(rel, "preset.toml") {
				data, err := os.ReadFile(p)
				files++
				check(rel, string(data))
				return err
			}
			if !strings.HasSuffix(rel, ".go") || strings.HasSuffix(rel, "_test.go") {
				return nil
			}
			parsed, err := parser.ParseFile(token.NewFileSet(), p, nil, 0)
			if err != nil {
				return err
			}
			files++
			skip := map[*ast.BasicLit]bool{}
			for _, imp := range parsed.Imports {
				skip[imp.Path] = true
				path, _ := strconv.Unquote(imp.Path.Value)
				if _, below, ok := strings.Cut(path, "/internal/home/"); ok && !slices.Contains([]string{"run", "watch", "hometest"}, below) {
					check(rel, below)
				}
			}
			ast.Inspect(parsed, func(n ast.Node) bool {
				if lit, ok := n.(*ast.BasicLit); ok && lit.Kind == token.STRING && !skip[lit] {
					if text, err := strconv.Unquote(lit.Value); err == nil {
						check(rel, text)
					}
				}
				if sel, ok := n.(*ast.SelectorExpr); ok && sel.Sel.Name == "Extend" && rel != "internal/rules/rulestest/rulestest.go" {
					if pkg, ok := sel.X.(*ast.Ident); ok && pkg.Name == "homes" {
						t.Errorf("%s adds a home while it runs; Extend is for tests", rel)
					}
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if files < 100 {
		t.Errorf("only %d files were read", files)
	}
	for place, why := range speaksOfTools {
		if !used[place] {
			t.Errorf("%s no longer names a tool (%s): take it out of the exceptions", place, why)
		}
	}
}

// What a rules file up to v0.5.1 could set is told in words, and nothing where nothing was set.
func TestAFormerHomeInWords(t *testing.T) {
	f := Formers()[0].Former
	set := home.Settings{"type": "Idea", "label": "triage", "look_again": "30d", "waits_label": "needs-decision"}
	if got, want := f.With(set), `the type "Idea", the label "triage", the day 30 days from now in the date field "Look again on"`; got != want {
		t.Errorf("with %q, want %q", got, want)
	}
	if got, want := f.Marks(set), `"waits": true for the label "needs-decision", "look_on" from the date field "Look again on"`; got != want {
		t.Errorf("marks %q, want %q", got, want)
	}
	how := f.How(home.Settings{"type": `Idea"; true`, "look_again": "30d"})
	if !strings.Contains(how, `-f "type=TYPE"`) || !strings.Contains(how, "issue_field_values[][value]=YYYY-MM-DD") || strings.Contains(how, "true") {
		t.Errorf("how to set them, without a word of the file in a command: %q", how)
	}
	for _, none := range []home.Settings{nil, {"label": "triage"}, {"look_again": "soon"}} {
		if got := f.How(none); got != "" {
			t.Errorf("%v is set with %q", none, got)
		}
	}
	for _, none := range []home.Settings{nil, {"look_again": "soon"}} {
		if got := f.With(none); got != "" {
			t.Errorf("%v says %q", none, got)
		}
	}
	if Each("GitHub Issues of acme/backlog") {
		t.Error("one place for all is taken for one that every repository has")
	}
}
