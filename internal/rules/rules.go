// Package rules reads the rules file: the committed file in the repository root that
// says what the repository does with what sessions leave behind. Its presence switches
// the repository to the loop; a repository without it uses the tracker as before.
//
// The file holds the kinds of item, each with its home and its lifetime, the paths of
// the Markdown homes, the buffer's age limit and when a session is asked to sort. None
// of that is written into the code: the program knows the ways an item can go home
// (the Home* constants) and learns every kind from the file. Preset is the file a
// repository starts from.
//
// The file is committed and may come from a repository the user does not control. It
// is read as such: a regular file of bounded size, with every key known and every value
// checked, and a path in it is never taken outside the repository.
package rules

import (
	_ "embed"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
	"github.com/ostrenkiy/tq/internal/home"
	"github.com/ostrenkiy/tq/internal/project"
)

// The ways a sorted item goes home, as the rules file names them.
const (
	HomeGitHub   = "github-issues" // an adapter makes an issue
	HomeMarkdown = "markdown"      // an adapter adds an entry to a file
	HomeAgent    = "agent"         // the agent puts it there with its own tools and records where
	HomeBuffer   = "buffer"        // it stays in the buffer until a person answers it

	// Nobody has said yet where such items go (choose.go). They stay in the buffer.
	HomeUndecided = "undecided"
)

// Homes lists them.
var Homes = []string{HomeGitHub, HomeMarkdown, HomeAgent, HomeBuffer, HomeUndecided}

// NeedDoneWhen is the one thing `needs` can ask of a kind today: an item of the kind
// says how to tell that it is done.
const NeedDoneWhen = "done-when"

// What becomes of a small detail, as `details` of [weight] says it: a leftover that is worth
// keeping and that nobody would act or decide differently for.
const (
	DetailsQuiet = "quiet" // one line under the larger item it belongs to
	DetailsDrop  = "drop"  // it is dropped
	DetailsEntry = "entry" // an entry of its own, like every other leftover
)

// Details lists them.
var Details = []string{DetailsQuiet, DetailsDrop, DetailsEntry}

// Which changes name an item, as `changes` of [links] says it.
const (
	ChangesItem   = "item"   // a change names its item when the work has one
	ChangesAlways = "always" // every change has an item: where there is none, one is made
	ChangesOff    = "off"    // nothing is said about it
)

// Changes lists them.
var Changes = []string{ChangesItem, ChangesAlways, ChangesOff}

// Defaults for a file that leaves a setting out. A file from before `details` and `changes`
// goes on as it was: the preset, which a new repository starts from, says "quiet" and "item".
const (
	DefaultAgeLimit = 3 * 24 * time.Hour
	DefaultAskAfter = 1
	DefaultDetails  = DetailsEntry
	DefaultChanges  = ChangesOff
)

// MaxFileBytes is the largest rules file that is read. The preset is about 4 KiB. The
// bound is low for the reason the project file's is: every command reads the file, the
// Stop hook after every turn, and what the TOML parser spends on a hostile text grows
// faster than the text.
const MaxFileBytes = 8 << 10

//go:embed preset.toml
var preset string

// Preset is the rules file a repository starts from: the eight kinds with their lifetimes,
// and with a home where that does not depend on the tools a project uses.
func Preset() string { return strings.ReplaceAll(preset, "{cmd}", brand.Name) }

// Kind is one kind of item.
type Kind struct {
	Name      string   `json:"name"`
	Is        string   `json:"is,omitempty"`         // what it is, in a few words
	Home      string   `json:"home"`                 // one of Homes
	Path      string   `json:"path,omitempty"`       // markdown: the file, with an optional #Heading
	Place     string   `json:"place,omitempty"`      // agent: where such an item usually goes, in words
	Label     string   `json:"label,omitempty"`      // github-issues: a label for the new issue
	Type      string   `json:"type,omitempty"`       // github-issues: the type of the new issue
	LookAgain int      `json:"look_again,omitempty"` // github-issues: after how many days somebody looks at the issue again; 0 for never
	Needs     []string `json:"needs,omitempty"`      // what an item of the kind has to say
	Lifetime  string   `json:"lifetime,omitempty"`   // kept for later checks
}

// NeedsDoneWhen reports whether an item of the kind has to say when it is done.
func (k Kind) NeedsDoneWhen() bool {
	for _, n := range k.Needs {
		if n == NeedDoneWhen {
			return true
		}
	}
	return false
}

// Rules is a rules file, read and checked.
type Rules struct {
	File     string        // the path of the file
	Root     string        // the repository root: the file's directory
	AgeLimit time.Duration // an unsorted item older than this is flagged
	AskAfter int           // a session is asked once it has this many items it was not asked about
	Details  string        // what becomes of a small detail: one of Details
	Changes  string        // which changes name an item: one of Changes
	Kinds    []Kind        // in the order of the file

	instead map[string]string
}

// Path returns where the rules file of a repository root is.
func Path(root string) string { return filepath.Join(root, brand.RulesFile()) }

// Exists reports whether a repository root has a rules file: whether the repository is
// on the loop. Whatever bears the name counts, a file that cannot be read included:
// the switch is on, and Load says what is wrong with the file.
func Exists(root string) bool {
	_, err := os.Lstat(Path(root))
	return err == nil
}

var kindName = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// file is the rules file as TOML spells it.
type file struct {
	Buffer struct {
		AgeLimit string `toml:"age_limit"`
		AskAfter *int   `toml:"ask_after"`
	} `toml:"buffer"`
	Weight struct {
		Details string `toml:"details"`
	} `toml:"weight"`
	Links struct {
		Changes string `toml:"changes"`
	} `toml:"links"`
	Kinds map[string]struct {
		Is        string   `toml:"is"`
		Home      string   `toml:"home"`
		Path      string   `toml:"path"`
		Place     string   `toml:"place"`
		Label     string   `toml:"label"`
		Type      string   `toml:"type"`
		LookAgain string   `toml:"look_again"`
		Needs     []string `toml:"needs"`
		Lifetime  string   `toml:"lifetime"`
	} `toml:"kinds"`
	Instead map[string]string `toml:"instead"`
}

// Load reads the rules file of a repository root.
func Load(root string) (*Rules, error) {
	p := Path(root)
	data, err := readSmall(p)
	if err != nil {
		return nil, err
	}
	r, err := Parse(string(data), p)
	if err != nil {
		return nil, err
	}
	r.Root = root
	return r, nil
}

// Parse reads rules from text. name is what messages call the file.
func Parse(text, name string) (*Rules, error) {
	shown := showPath(name)
	var f file
	md, err := toml.Decode(text, &f)
	if err != nil {
		msg := err.Error()
		var pe toml.ParseError
		if errors.As(err, &pe) {
			msg = strings.TrimPrefix(pe.Error(), "toml: ")
		}
		return nil, bad(shown, "is not valid TOML: %s", oneLine(msg))
	}
	if unknown := md.Undecoded(); len(unknown) > 0 {
		// A table nobody knows is reported by what stands in it, not once more by itself.
		var keys []string
		for _, k := range unknown {
			inner := false
			for _, other := range unknown {
				inner = inner || strings.HasPrefix(other.String(), k.String()+".")
			}
			if !inner {
				keys = append(keys, showKey(k.String()))
			}
		}
		sort.Strings(keys)
		n := len(keys)
		if n > 5 {
			keys = append(keys[:5], fmt.Sprintf("%d more", n-5))
		}
		return nil, bad(shown, "has %s it does not know: %s", plural(n, "a key", "keys"), strings.Join(keys, ", ")).
			Hint("a kind takes is, home, path, place, label, type, look_again, needs and lifetime; [buffer] takes age_limit and ask_after; [weight] takes details; [links] takes changes")
	}

	r := &Rules{File: name, AgeLimit: DefaultAgeLimit, AskAfter: DefaultAskAfter, Details: DefaultDetails, Changes: DefaultChanges, instead: map[string]string{}}
	if s := strings.TrimSpace(f.Buffer.AgeLimit); s != "" {
		d, err := project.ParseDuration(s)
		if err != nil || d < time.Minute {
			return nil, bad(shown, "age_limit is %q, which is no length of time of a minute or more", s).
				Hint("write it as age_limit = \"3d\"; h and m work too")
		}
		r.AgeLimit = d
	}
	if f.Buffer.AskAfter != nil {
		if *f.Buffer.AskAfter < 1 || *f.Buffer.AskAfter > 1000 {
			return nil, bad(shown, "ask_after is %d: it is the number of new items after which a session is asked, 1 or more", *f.Buffer.AskAfter).
				Hint("write it as ask_after = 1")
		}
		r.AskAfter = *f.Buffer.AskAfter
	}

	for _, one := range []struct {
		table, key, says, usual string
		known                   []string
		to                      *string
	}{
		{"weight", "details", f.Weight.Details, DetailsQuiet, Details, &r.Details},
		{"links", "changes", f.Links.Changes, ChangesItem, Changes, &r.Changes},
	} {
		if !md.IsDefined(one.table, one.key) {
			continue
		}
		*one.to = strings.TrimSpace(one.says)
		if !contains(one.known, *one.to) {
			return nil, bad(shown, "says %s = %q under [%s], which is none of %s", one.key, oneLine(*one.to), one.table, list(one.known)).
				Hint("write it as %s = %q", one.key, one.usual)
		}
	}

	// The kinds in the order of the file, which is the order they are listed in.
	var names []string
	for _, key := range md.Keys() {
		if len(key) >= 2 && key[0] == "kinds" && !contains(names, key[1]) {
			names = append(names, key[1])
		}
	}
	for _, name := range names {
		k := f.Kinds[name]
		if !kindName.MatchString(name) {
			return nil, bad(shown, "names a kind %s: a kind is a lower-case word such as task", showKey(name))
		}
		kind := Kind{
			Name: name, Is: oneLine(k.Is), Home: strings.TrimSpace(k.Home), Path: strings.TrimSpace(k.Path),
			Place: oneLine(k.Place), Label: strings.TrimSpace(k.Label), Type: strings.TrimSpace(k.Type), Lifetime: oneLine(k.Lifetime),
		}
		lookAgain := strings.TrimSpace(k.LookAgain)
		where := "the kind " + name
		switch {
		case kind.Home == "":
			return nil, bad(shown, "gives %s no home", where).Hint("a home is one of %s", strings.Join(Homes, ", "))
		case !contains(Homes, kind.Home):
			return nil, bad(shown, "gives %s the home %s, which is none", where, showKey(kind.Home)).
				Hint("a home is one of %s", strings.Join(Homes, ", "))
		case kind.Path != "" && kind.Home != HomeMarkdown:
			return nil, bad(shown, "gives %s a path, which only the home %s takes", where, HomeMarkdown)
		case kind.Label != "" && kind.Home != HomeGitHub:
			return nil, bad(shown, "gives %s a label, which only the home %s takes", where, HomeGitHub)
		case kind.Type != "" && kind.Home != HomeGitHub:
			return nil, bad(shown, "gives %s a type, which only the home %s takes", where, HomeGitHub)
		case lookAgain != "" && kind.Home != HomeGitHub:
			return nil, bad(shown, "gives %s a look_again, which only the home %s takes", where, HomeGitHub)
		case kind.Place != "" && kind.Home != HomeAgent:
			return nil, bad(shown, "gives %s a place, which only the home %s takes", where, HomeAgent)
		case strings.ContainsAny(kind.Label, "\r\n\t") || len(kind.Label) > 50:
			return nil, bad(shown, "gives %s a label that is no label: one line of at most 50 bytes", where)
		case strings.ContainsAny(kind.Type, "\r\n\t") || len(kind.Type) > 100:
			return nil, bad(shown, "gives %s a type that is none: it is one line of at most 100 bytes", where)
		}
		if lookAgain != "" {
			// The field on GitHub holds a date, so only whole days make sense.
			const day = 24 * time.Hour
			d, err := project.ParseDuration(lookAgain)
			if err != nil || d < day || d%day != 0 {
				return nil, bad(shown, "gives %s look_again = %q, which is no number of days", where, lookAgain).
					Hint("write it as look_again = \"30d\"")
			}
			kind.LookAgain = int(d / day)
		}
		if kind.Path != "" {
			if why := CheckTarget(kind.Path); why != "" {
				return nil, bad(shown, "gives %s the path %s, %s", where, showKey(kind.Path), why).
					Hint("a path is relative to the repository root and stays inside it, such as docs/decisions.md")
			}
		}
		for _, need := range k.Needs {
			if need != NeedDoneWhen {
				return nil, bad(shown, "says %s needs %s: the one thing a kind can need is %s", where, showKey(need), NeedDoneWhen)
			}
			if !kind.NeedsDoneWhen() {
				kind.Needs = append(kind.Needs, need)
			}
		}
		r.Kinds = append(r.Kinds, kind)
	}
	if len(r.Kinds) == 0 {
		return nil, bad(shown, "names no kind of item, so nothing could be noted or sorted").
			Hint("start from the preset: it has a [kinds.NAME] table for each of eight kinds")
	}
	for word, becomes := range f.Instead {
		w := strings.ToLower(strings.TrimSpace(word))
		if _, isKind := f.Kinds[w]; isKind {
			return nil, bad(shown, "lists %s both as a kind and under [instead]", showKey(word))
		}
		if becomes = oneLine(becomes); w != "" && becomes != "" {
			r.instead[w] = becomes
		}
	}
	return r, nil
}

// Kind returns the kind of that name. The name is taken in any case.
func (r *Rules) Kind(name string) (Kind, bool) {
	name = strings.ToLower(strings.TrimSpace(name))
	for _, k := range r.Kinds {
		if k.Name == name {
			return k, true
		}
	}
	return Kind{}, false
}

// KindNames lists the kinds in the order of the file.
func (r *Rules) KindNames() []string {
	names := make([]string, len(r.Kinds))
	for i, k := range r.Kinds {
		names[i] = k.Name
	}
	return names
}

// Instead says what a word that is not a kind becomes, when the file knows the word:
// "a task, a question, or a decision to accept it". A plural is taken for its singular.
func (r *Rules) Instead(word string) (string, bool) {
	w := strings.ToLower(strings.TrimSpace(word))
	if s, ok := r.instead[w]; ok {
		return s, true
	}
	if s, ok := r.instead[strings.TrimSuffix(w, "s")]; ok && strings.HasSuffix(w, "s") {
		return s, true
	}
	return "", false
}

// NotAKind is the refusal of a word that is given as a kind and is none. It names what
// the thing becomes instead, where the file says so, and always the kinds there are.
func (r *Rules) NotAKind(word string) *api.Error {
	shown := showKey(strings.TrimSpace(word))
	e := api.Errorf(api.CodeUsage, "%s is not a kind of item", shown)
	if becomes, ok := r.Instead(word); ok {
		e = api.Errorf(api.CodeUsage, "%s is not a kind of item: it becomes %s", shown, Shown(becomes))
	}
	return e.Hint("the kinds are %s", list(r.KindNames()))
}

// CheckTarget says what is wrong with the place a Markdown item is to go, "file.md" or
// "file.md#Heading", or "" when nothing is (home.CheckDoc).
func CheckTarget(target string) string { return home.CheckDoc(target) }

// readSmall returns the content of the rules file at p, or says why it is not one to read.
func readSmall(p string) ([]byte, error) {
	shown := showPath(p)
	unreadable := func(err error) error {
		var pe *fs.PathError
		if errors.As(err, &pe) {
			err = pe.Err
		}
		return api.Errorf(api.CodeUsage, "cannot read %s: %v", shown, err).
			Hint("check that the file can be read by the user who runs the command")
	}
	// Stat follows a link and opens nothing: a device or a pipe behind the name is
	// recognised without touching it.
	info, err := os.Stat(p)
	if err != nil {
		return nil, unreadable(err)
	}
	if !info.Mode().IsRegular() {
		return nil, api.Errorf(api.CodeUsage, "%s is not a regular file, so it was not read", shown).
			Hint("replace it with a plain text file; the preset is a place to start from")
	}
	tooLarge := api.Errorf(api.CodeUsage, "%s is larger than a rules file may be (%d KiB), so it was not read", shown, MaxFileBytes>>10).
		Hint("it holds the kinds and a few settings: move everything else out of it")
	if info.Size() > MaxFileBytes {
		return nil, tooLarge
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, unreadable(err)
	}
	defer f.Close()
	if info, err = f.Stat(); err != nil {
		return nil, unreadable(err)
	}
	if !info.Mode().IsRegular() {
		return nil, api.Errorf(api.CodeUsage, "%s is not a regular file, so it was not read", shown).
			Hint("replace it with a plain text file; the preset is a place to start from")
	}
	data, err := io.ReadAll(io.LimitReader(f, MaxFileBytes+1))
	switch {
	case err != nil:
		return nil, unreadable(err)
	case len(data) > MaxFileBytes:
		return nil, tooLarge
	}
	return data, nil
}

// bad is the error of a rules file that cannot be used. While the file is there the
// repository is on the loop, so nothing falls back to the tracker: the file is fixed.
func bad(shown, format string, args ...any) *api.Error {
	return api.Errorf(api.CodeUsage, "%s %s", shown, fmt.Sprintf(format, args...))
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// list joins words into a phrase: "a", "a and b", "a, b and c".
func list(words []string) string {
	if len(words) < 2 {
		return strings.Join(words, "")
	}
	return strings.Join(words[:len(words)-1], ", ") + " and " + words[len(words)-1]
}

// oneLine puts text from the file on one line: the file may be someone else's, and what
// it says is repeated in messages and in the brief.
func oneLine(s string) string { return strings.Join(strings.Fields(s), " ") }

// showPath renders a path for a message: one with a line break or a tab in it in quotes.
func showPath(p string) string {
	if strings.ContainsAny(p, "\n\r\t") {
		return fmt.Sprintf("%q", p)
	}
	return p
}

// showKey renders a word from the file for a message: a plain word as it is, anything
// else in quotes with its odd characters escaped, and never more than a line of it.
func showKey(key string) string {
	if len(key) > 60 {
		key = key[:60] + "…"
	}
	for _, r := range key {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == '.' || r == '/') {
			return fmt.Sprintf("%q", key)
		}
	}
	if key == "" {
		return `""`
	}
	return key
}
