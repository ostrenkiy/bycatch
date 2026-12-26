// Package rules reads the rules file: the committed file in the repository root that
// says what the repository does with what sessions leave behind. Its presence switches
// the inbox on; a repository without it has none.
//
// The file holds the kinds of item, each with its home and its lifetime, the settings
// of the homes, the buffer's age limit and when a session is asked to sort. None
// of that is written into the code: the program knows the ways an item can go home
// (the Home* constants, and the list of homes) and learns every kind from the file. Preset is the file a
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
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/BurntSushi/toml"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/homes"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// The ways of an item that are no matter of one home. Every other value of `home` is the key of
// an adapter in the list of homes (package homes).
const (
	HomeAgent  = "agent"  // the agent puts it there with its own tools and records where
	HomeBuffer = "buffer" // it stays in the buffer until a person answers it

	// Nobody has said yet where such items go (choose.go). They stay in the buffer.
	HomeUndecided = "undecided"
)

// keyPlace is the setting of HomeAgent: the tool or the place, in words.
const keyPlace = "place"

// Homes lists the values of `home`.
func Homes() []string {
	var out []string
	for _, a := range homes.Adapters() {
		out = append(out, a.Key)
	}
	return append(out, HomeAgent, HomeBuffer, HomeUndecided)
}

// settings lists the keys that belong to one home, each with that home. A home with fewer
// comes first, so that a kind is explained from the simple to the special, and those of a home that
// Bycatch once sent to itself come last.
func settings() (keys []string, of map[string]string) {
	of = map[string]string{}
	adapters := homes.Adapters()
	sort.SliceStable(adapters, func(i, j int) bool { return len(adapters[i].Settings) < len(adapters[j].Settings) })
	add := func(key, home string) {
		keys = append(keys, key)
		of[key] = home
	}
	for i, a := range adapters {
		if i == 1 { // the agent's own has one as well
			add(keyPlace, HomeAgent)
		}
		for _, set := range a.Settings {
			add(set.Key, a.Key)
		}
	}
	if len(adapters) < 2 {
		add(keyPlace, HomeAgent)
	}
	for _, h := range homes.Formers() {
		for _, key := range h.Former.Settings {
			add(key, h.Former.Key)
		}
	}
	return keys, of
}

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

// What is noted about where a leftover came from, as `origin` of [buffer] says it.
const (
	OriginLines = "lines" // the branch, the commit, the files, and a few lines from around it
	OriginFacts = "facts" // without the lines
	OriginOff   = "off"   // nothing
)

// Origins lists them.
var Origins = []string{OriginLines, OriginFacts, OriginOff}

// Which entries the comment on a change names, as `left_behind` of [links] says it.
const (
	LeftBehindOff        = "off"        // there is no such comment
	LeftBehindRepository = "repository" // those in the files and the tracker of the repository
	LeftBehindAll        = "all"        // those in any tool on the web too: who reads the changes reads it as well
)

// LeftBehinds lists them.
var LeftBehinds = []string{LeftBehindOff, LeftBehindRepository, LeftBehindAll}

// When a fresh agent reads a change, as `second_look` of [review] says it.
const (
	LookOff      = "off"      // only when a person asks for it
	LookFinished = "finished" // once, when the change is finished: pushed, or on the main branch
)

// Looks lists them.
var Looks = []string{LookOff, LookFinished}

// Defaults for a file that leaves a setting out. A file from before `details`, `changes`
// and `origin` goes on as it was: the preset, which a new repository starts from, says "quiet",
// "item" and "lines".
const (
	DefaultAgeLimit = 3 * 24 * time.Hour
	DefaultInView   = 20
	DefaultAskAfter = 1
	DefaultDetails  = DetailsEntry
	DefaultChanges  = ChangesOff
	DefaultLeft     = LeftBehindOff
	DefaultOrigin   = OriginOff
	DefaultLook     = LookOff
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
func Preset() string {
	var docs strings.Builder
	for _, a := range homes.Adapters() {
		for i, line := range strings.Split(a.Doc, "\n") {
			key := ""
			if i == 0 {
				key = a.Key
			}
			fmt.Fprintf(&docs, "#   %-13s  %s\n", key, line)
		}
	}
	return strings.NewReplacer("{cmd}", brand.Name, "{name}", brand.Title, "{homes}", docs.String()).Replace(preset)
}

// formerHome returns the home that Bycatch once sent to itself and that key names.
func formerHome(key string) (homes.Home, bool) {
	for _, h := range homes.Formers() {
		if h.Former.Key == key {
			return h, true
		}
	}
	return homes.Home{}, false
}

// Kind is one kind of item.
type Kind struct {
	Name  string        `json:"name"`
	Is    string        `json:"is,omitempty"`    // what it is, in a few words
	Home  string        `json:"home"`            // one of Homes
	Place string        `json:"place,omitempty"` // agent: where such an item usually goes, in words
	Set   home.Settings `json:"set,omitempty"`   // the settings of the home; nil when there are none

	// Of a home that Bycatch once sent to itself (homes.Former): what an entry is to have there,
	// how to set it, and what the marks of the entries mean.
	With  string `json:"with,omitempty"`
	How   string `json:"how,omitempty"`
	Marks string `json:"marks,omitempty"`

	Needs    []string `json:"needs,omitempty"`    // what an item of the kind has to say
	Lifetime string   `json:"lifetime,omitempty"` // kept for later checks

	// AskFirst says that a person says yes to an item of the kind before it goes home.
	AskFirst bool `json:"ask_first,omitempty"`
}

// Adapter returns the adapter of the kind's home, or nil when Bycatch does not send there itself.
func (k Kind) Adapter() *home.Adapter {
	h, _ := homes.ByKey(k.Home)
	return h.Adapter
}

// Always returns a kind without a name for each home that every project has, whether the rules
// name it or not.
func Always() []Kind {
	var out []Kind
	for _, h := range homes.All() {
		if h.Always {
			out = append(out, Kind{Home: h.Adapter.Key})
		}
	}
	return out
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

// TellsReaders reports whether a comment on a change says what it left behind.
func (r *Rules) TellsReaders() bool {
	return r.LeftBehind == LeftBehindRepository || r.LeftBehind == LeftBehindAll
}

// Rules is a rules file, read and checked.
type Rules struct {
	File     string        // the path of the file
	Root     string        // the repository root, usually the file's directory
	Personal bool          // the file is a person's own, for all their projects or for one, and lies in no repository
	AgeLimit time.Duration // an unsorted item older than this is flagged
	InView   int           // how many items the lists show, the newest first; 0 for all
	AskAfter int           // a session is asked once it has this many items it was not asked about
	AskTold  bool          // a session is asked once what it told the person and did not note
	LinesOut bool          // with "lines", the lines go along to an inbox on a server too
	ShowFit  bool          // a session is shown the one note that fits the file it works on
	Origin   string        // what is noted about where a leftover came from: one of Origins
	Details  string        // what becomes of a small detail: one of Details
	Changes  string        // which changes name an item: one of Changes

	LeftBehind string // which entries the comment on a change names: one of LeftBehinds

	SecondLook string // when a fresh agent reads a change: one of Looks

	// OfferAfter is after how many items that went home a grooming is offered; 0 for never, as
	// in a file that does not say it.
	OfferAfter int

	// Every is how long after a grooming the next one is prepared by a scheduled run; 0 for
	// never. The schedule itself belongs to the agent app of one person (every.go).
	Every time.Duration

	// NightItems is how many items a night shift works on at most in one night, and NightTime how
	// long; 0 for never. The schedule belongs to the agent app here too (night.go).
	NightItems int
	NightTime  time.Duration

	Kinds []Kind // in the order of the file

	instead map[string]string
}

// Path returns where the rules file of a repository root is.
func Path(root string) string {
	return brand.Settled(filepath.Join(root, brand.RulesFile()), filepath.Join(root, brand.FormerRulesFile()))
}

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
		InView   *int   `toml:"in_view"`
		AskAfter *int   `toml:"ask_after"`
		AskTold  bool   `toml:"ask_told"`
		Origin   string `toml:"origin"`
		OnServer bool   `toml:"lines_on_server"`
		ShowFit  bool   `toml:"show_fitting"`
	} `toml:"buffer"`
	Weight struct {
		Details string `toml:"details"`
	} `toml:"weight"`
	Links struct {
		Changes    string `toml:"changes"`
		LeftBehind string `toml:"left_behind"`
	} `toml:"links"`
	Review struct {
		SecondLook string `toml:"second_look"`
	} `toml:"review"`
	Groom struct {
		OfferAfter int    `toml:"offer_after"`
		Every      string `toml:"every"`
	} `toml:"groom"`
	Night struct {
		Items   int  `toml:"items"`
		Minutes *int `toml:"minutes"`
	} `toml:"night"`
	// Which keys a kind can have is said by the list of homes, so they are read one by one.
	Kinds   map[string]map[string]toml.Primitive `toml:"kinds"`
	Instead map[string]string                    `toml:"instead"`
}

// table is a kind as TOML spells it.
type table struct {
	text  map[string]string
	needs []string
	ask   bool
}

// keyAsk is the setting of a kind that a person is asked about first.
const keyAsk = "ask_first"

// tables reads the keys that a kind can have, and returns the others, which nobody knows: the
// library takes a key for read that it has put into a map. A key is taken in any case, as the
// library does it for the rest of the file; of two spellings the exact one counts.
func tables(md toml.MetaData, kinds map[string]map[string]toml.Primitive) (map[string]table, []toml.Key, error) {
	var unknown []toml.Key
	keys, _ := settings()
	keys = append(keys, "is", "home", "lifetime")
	out := map[string]table{}
	for name, raw := range kinds {
		t := table{text: map[string]string{}}
		for written, value := range raw {
			key := strings.ToLower(written)
			if _, exact := raw[key]; exact && written != key {
				md.PrimitiveDecode(value, new(any))
				continue
			}
			if key == "needs" {
				if err := md.PrimitiveDecode(value, &t.needs); err != nil {
					return nil, nil, err
				}
			} else if key == keyAsk {
				if err := md.PrimitiveDecode(value, &t.ask); err != nil {
					return nil, nil, err
				}
			} else if contains(keys, key) {
				var text string
				if err := md.PrimitiveDecode(value, &text); err != nil {
					return nil, nil, err
				}
				t.text[key] = text
			} else {
				unknown = append(unknown, toml.Key{"kinds", name, written})
			}
		}
		out[name] = t
	}
	return out, unknown, nil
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

// LoadPersonal reads the rules file in a directory of a person's own, for work in the
// repository at root.
func LoadPersonal(dir, root string) (*Rules, error) {
	r, err := Load(dir)
	if err != nil {
		return nil, err
	}
	r.Root, r.Personal = root, true
	// Others read the changes, so the project says it in its own file, and nobody for them.
	r.LeftBehind = LeftBehindOff
	return r, nil
}

// Parse reads rules from text. name is what messages call the file.
func Parse(text, name string) (*Rules, error) {
	shown := showPath(name)
	var f file
	md, err := toml.Decode(text, &f)
	var kinds map[string]table
	var unknown []toml.Key
	if err == nil {
		kinds, unknown, err = tables(md, f.Kinds)
	}
	if err != nil {
		msg := err.Error()
		var pe toml.ParseError
		if errors.As(err, &pe) {
			msg = strings.TrimPrefix(pe.Error(), "toml: ")
		}
		return nil, bad(shown, "is not valid TOML: %s", oneLine(msg))
	}
	settingKeys, homeOf := settings()
	for _, key := range md.Keys() {
		// The library takes anything else for an empty table.
		if len(key) == 2 && strings.EqualFold(key[0], "kinds") {
			if is := md.Type(key...); is != "" && is != "Hash" {
				return nil, bad(shown, "has %s, which is no table", showKey(key.String())).
					Hint("a kind is a table: the line [kinds.NAME], and its keys below it")
			}
		}
	}
	if unknown = append(unknown, md.Undecoded()...); len(unknown) > 0 {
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
		// What only a home of older files has is read and not advised.
		takes := slices.DeleteFunc(slices.Clone(settingKeys), func(key string) bool { _, former := formerHome(homeOf[key]); return former })
		n := len(keys)
		if n > 5 {
			keys = append(keys[:5], fmt.Sprintf("%d more", n-5))
		}
		return nil, bad(shown, "has %s it does not know: %s", plural(n, "a key", "keys"), strings.Join(keys, ", ")).
			Hint("a kind takes is, home, %s, needs, ask_first and lifetime; [buffer] takes age_limit, in_view, ask_after, ask_told, origin, lines_on_server and show_fitting; [weight] takes details; [links] takes changes and left_behind; [review] takes second_look; [groom] takes offer_after and every; [night] takes items and minutes", strings.Join(takes, ", "))
	}

	r := &Rules{File: name, AgeLimit: DefaultAgeLimit, InView: DefaultInView, AskAfter: DefaultAskAfter, AskTold: f.Buffer.AskTold, ShowFit: f.Buffer.ShowFit, LinesOut: f.Buffer.OnServer, Origin: DefaultOrigin, Details: DefaultDetails, Changes: DefaultChanges, LeftBehind: DefaultLeft, SecondLook: DefaultLook, instead: map[string]string{}}
	if s := strings.TrimSpace(f.Buffer.AgeLimit); s != "" {
		d, err := project.ParseDuration(s)
		if err != nil || d < time.Minute {
			return nil, bad(shown, "age_limit is %q, which is no length of time of a minute or more", s).
				Hint("write it as age_limit = \"3d\"; h and m work too")
		}
		r.AgeLimit = d
	}
	if f.Buffer.InView != nil {
		if *f.Buffer.InView < 0 || *f.Buffer.InView > 1000 {
			return nil, bad(shown, "in_view is %d: it is how many items the lists show, up to 1000, or 0 for all", *f.Buffer.InView).
				Hint("write it as in_view = %d", DefaultInView)
		}
		r.InView = *f.Buffer.InView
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
		{"buffer", "origin", f.Buffer.Origin, OriginLines, Origins, &r.Origin},
		{"weight", "details", f.Weight.Details, DetailsQuiet, Details, &r.Details},
		{"links", "changes", f.Links.Changes, ChangesItem, Changes, &r.Changes},
		{"links", "left_behind", f.Links.LeftBehind, LeftBehindRepository, LeftBehinds, &r.LeftBehind},
		{"review", "second_look", f.Review.SecondLook, LookFinished, Looks, &r.SecondLook},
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

	if n := f.Groom.OfferAfter; n < 0 || n > 10000 {
		return nil, bad(shown, "offer_after is %d: it is the number of items that went home after which a grooming is offered, or 0 for never", n).
			Hint("write it as offer_after = 20")
	}
	r.OfferAfter = f.Groom.OfferAfter
	if md.IsDefined("groom", "every") {
		every, why := ParseEvery(f.Groom.Every)
		if why != "" {
			return nil, bad(shown, "every is %q under [groom], %s", oneLine(f.Groom.Every), why).Hint("write it as every = \"7d\", or every = \"off\"")
		}
		r.Every = every
	}
	minutes := DefaultNightMinutes
	if f.Night.Minutes != nil {
		minutes = *f.Night.Minutes
	}
	if why := CheckNight(f.Night.Items, minutes); why != "" {
		return nil, bad(shown, "says under [night] that %s", why).Hint("write it as items = %d and minutes = %d; items = 0 is off", MostNightItems, DefaultNightMinutes)
	}
	r.NightItems, r.NightTime = f.Night.Items, time.Duration(minutes)*time.Minute

	// The kinds in the order of the file, which is the order they are listed in.
	var names []string
	for _, key := range md.Keys() {
		if len(key) >= 2 && key[0] == "kinds" && !contains(names, key[1]) {
			names = append(names, key[1])
		}
	}
	for _, name := range names {
		k := kinds[name]
		if !kindName.MatchString(name) {
			return nil, bad(shown, "names a kind %s: a kind is a lower-case word such as task", showKey(name))
		}
		kind := Kind{
			Name: name, Is: oneLine(k.text["is"]), Home: strings.TrimSpace(k.text["home"]),
			Place: oneLine(k.text[keyPlace]), Lifetime: oneLine(k.text["lifetime"]), AskFirst: k.ask,
		}
		where := "the kind " + name
		homeName := kind.Home
		former, wasOurs := formerHome(kind.Home)
		if wasOurs {
			set := home.Settings{}
			for _, key := range former.Former.Settings {
				if v := oneLine(k.text[key]); v != "" {
					set[key] = Shown(v)
				}
			}
			kind.Home, kind.Place = HomeAgent, former.Place
			kind.With, kind.How, kind.Marks = former.Former.With(set), former.Former.How(set), former.Former.Marks(set)
		}
		switch {
		case kind.Home == "":
			return nil, bad(shown, "gives %s no home", where).Hint("a home is one of %s", strings.Join(Homes(), ", "))
		case !contains(Homes(), kind.Home):
			return nil, bad(shown, "gives %s the home %s, which is none", where, showKey(kind.Home)).
				Hint("a home is one of %s", strings.Join(Homes(), ", "))
		}
		if kind.AskFirst && kind.Home == HomeBuffer {
			return nil, bad(shown, "says ask_first of %s, which waits for a person anyway", where).Hint("take that line out")
		}
		for _, key := range settingKeys {
			if strings.TrimSpace(k.text[key]) != "" && homeOf[key] != homeName {
				return nil, bad(shown, "gives %s %s, which only the home %s takes", where, home.WithArticle(key), homeOf[key])
			}
		}
		if a := kind.Adapter(); a != nil {
			for _, set := range a.Settings {
				value := strings.TrimSpace(k.text[set.Key])
				if value == "" {
					continue
				}
				if why, hint := set.Check(value); why != "" {
					e := bad(shown, "gives %s %s", where, why)
					if hint != "" {
						e.Hint("%s", hint)
					}
					return nil, e
				}
				if kind.Set == nil {
					kind.Set = home.Settings{}
				}
				kind.Set[set.Key] = value
			}
		}
		for _, need := range k.needs {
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

// AsksFirst lists the kinds that a person says yes to before an item goes home.
func (r *Rules) AsksFirst() []string {
	var out []string
	for _, k := range r.Kinds {
		if k.AskFirst {
			out = append(out, k.Name)
		}
	}
	return out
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

// CheckTarget says what is wrong with the place an item is to go to, "file.md",
// "file.md#Heading" or "folder/", or "" when nothing is (home.CheckPlace).
func CheckTarget(target string) string { return home.CheckPlace(target) }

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

// bad is the error of a rules file that cannot be used.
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

// showKey renders a word from the file for a message.
func showKey(key string) string { return home.ShowWord(key) }
