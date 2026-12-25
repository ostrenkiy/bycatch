package cli

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/spf13/pflag"

	"github.com/ostrenkiy/bycatch/internal/advise"
	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/homes"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

func init() {
	register(&Command{
		Name:     "homes",
		Summary:  "where notes go, and whether each place works",
		Help:     homesHelp,
		Unlisted: true,
		Flags: func(f *pflag.FlagSet) {
			f.StringArray("with", nil, "")
			f.Bool("test", false, "")
			f.String("seen", "", "")
			f.String("read", "", "")
			f.String("site", "", "")
			f.String("left", "", "")
		},
		Run: runHomes,
	})
}

const homesHelp = `usage: {cmd} homes [--with TOOL]...
       {cmd} homes --test [KIND]...
       {cmd} homes --seen ADDRESS --read TITLE --site NAME [--left WORDS]
Shows where tasks, ideas, decisions and facts go once they are sorted, what
would suit those without a home, and which homes are known to work.

  --with TOOL      a tool that your agent reaches with a connector of its own
                   account, by name: {name} sees only the files of the project
  --test           try each home with a test note: write it, read it back, take
                   it out. {name} does it for files. For every other tool it
                   tells your agent how, because only the agent reaches it
  --seen ADDRESS   an agent records that it read its test note there
  --read TITLE     the title as it was read back, with its code
  --site NAME      the site, workspace or repository that was reached
  --left WORDS     what is left of the note where it could not be deleted, such
                   as "archived"

A home counts as working once its test note was read back from it. That is
remembered on this computer, for each agent, for the home as it is named now.
`

func runHomes(c *Context) error {
	var kinds []string
	for c.Args().More() {
		kinds = append(kinds, c.Args().take())
	}
	if err := c.Err(); err != nil {
		return err
	}
	for _, with := range []string{"read", "site", "left"} {
		if c.Has(with) && !c.Has("seen") {
			return usagef("--%s goes with --seen", with)
		}
	}
	if c.Bool("test") && (c.Has("seen") || c.Has("with")) || c.Has("seen") && c.Has("with") {
		return usagef("--with, --test and --seen are three things to do: give one")
	}
	if len(kinds) > 0 && !c.Bool("test") {
		return usagef("a kind goes with --test").Hint("%s", brand.Cmd("homes", "--test", kinds[0]))
	}
	cfg, err := c.Config()
	if err != nil {
		return err
	}
	r, err := rulesFor(cfg)
	if err != nil {
		return err
	}
	if r == nil {
		return loopOff(c)
	}
	for _, kind := range kinds {
		if _, ok := r.Kind(kind); !ok {
			return r.NotAKind(kind)
		}
	}
	h := &homesRun{c: c, cfg: cfg, rules: r}
	if cfg.DataDir != "" && project.OwnDataDir(cfg.DataDir) {
		h.file = proofPath(cfg.DataDir)
	}
	h.known = readProofs(h.file)
	switch {
	case c.Has("seen"):
		return h.seen()
	case c.Bool("test"):
		return h.test(kinds)
	}
	return h.show()
}

type homesRun struct {
	c     *Context
	cfg   *project.Config
	rules *rules.Rules
	file  string // where proofs are kept; empty where there is no place
	known proofs
}

// homeSpot is one place and the kinds that go there.
type homeSpot struct {
	Kinds []string `json:"kinds"`
	Goes  string   `json:"goes,omitempty"` // empty: nobody has chosen yet
	Proof *proof   `json:"proof,omitempty"`
	Other *proof   `json:"proof_of_another,omitempty"` // read back by another agent, with its own connectors

	kind rules.Kind
}

// spots lists the homes of what a person sorts: the kinds of the two questions, and those that a
// repository added itself. The home of a rule or a plan is a part of the repository that no tool holds.
func (h *homesRun) spots(only []string) (out []homeSpot) {
	for _, k := range h.rules.Kinds {
		if len(only) > 0 && !slices.Contains(only, k.Name) {
			continue
		}
		if len(only) == 0 && rules.TopicOf(k.Name).Flag == "" {
			if _, named := homes.Named(k.Place); k.Home == rules.HomeBuffer || k.Adapter() == nil && !named {
				continue
			}
		}
		if k.Home == rules.HomeBuffer {
			continue
		}
		goes := ""
		if k.Home != rules.HomeUndecided {
			goes = homesGoes(k)
		}
		i := slices.IndexFunc(out, func(s homeSpot) bool { return s.kind.Home == k.Home && s.kind.Spot() == k.Spot() })
		if i >= 0 {
			out[i].Kinds = append(out[i].Kinds, k.Name)
			continue
		}
		s := homeSpot{Kinds: []string{k.Name}, Goes: goes, kind: k}
		if goes != "" {
			if s.Proof = h.known.find(h.key(k)); s.Proof == nil {
				s.Other = h.known.byAnother(h.key(k))
			}
		}
		out = append(out, s)
	}
	return out
}

func homesGoes(k rules.Kind) string {
	if k.Adapter() == nil && k.Place != "" {
		return flat(rules.Shown(k.Place))
	}
	return loopGoes(k)
}

// key is what a proof is about. Files are a project's own. A tool in words is reached by an agent
// with the connectors it has, so what one agent proved says nothing about another.
func (h *homesRun) key(k rules.Kind) proofKey {
	key := proofKey{Home: k.Home, Spot: k.Spot()}
	if k.Adapter() != nil {
		key.Project = h.cfg.Project
	} else {
		key.Agent = h.cfg.Meta.Actor
		if homes.Each(k.Place) {
			key.Project = h.cfg.Project // the same words, and another place in every project
		}
	}
	return key
}

// name is what a person calls the project: the name of a derived one ends in a digest.
func (h *homesRun) name() string {
	if h.cfg.Derived {
		return flat(filepath.Base(h.cfg.Root))
	}
	return h.cfg.Project
}

func (h *homesRun) agent() bool { return h.cfg.Meta.Kind != api.KindPerson }

type homesResult struct {
	Project string          `json:"project"`
	Homes   []homeSpot      `json:"homes"`
	Found   []advise.Found  `json:"found,omitempty"`
	Advice  []advise.Advice `json:"advice,omitempty"`
	Untried []string        `json:"untried,omitempty"`
	Accept  string          `json:"accept,omitempty"` // the command that records all of the advice
	Choose  string          `json:"choose"`           // the one that records another answer
	Test    string          `json:"test,omitempty"`
}

func (h *homesRun) show() error {
	c := h.c
	res := homesResult{Project: h.cfg.Project, Homes: h.spots(nil), Choose: brand.Cmd(append(h.rules.Command(), "--home", "KIND=HOME")...)}
	var open []string
	chosen := false
	for _, s := range res.Homes {
		if s.Goes == "" {
			open = append(open, s.Kinds...)
		} else {
			chosen = true
		}
	}
	asked := open
	if c.Has("with") { // a person who has homes already can still get to know what else would suit
		asked = nil
		for _, s := range res.Homes {
			asked = append(asked, s.Kinds...)
		}
	}
	if len(asked) > 0 {
		report := advise.Look(h.cfg.Root, advise.Seen{Remotes: project.GitRemotes(h.cfg.Root), Tools: c.Strs("with"), Tried: true}, asked)
		res.Found, res.Advice, res.Untried = report.Found, report.Advice, report.Untried
		accept := h.rules.Command()
		for _, a := range res.Advice {
			accept = append(accept, "--home", shellQuote(a.Kind+"="+a.Home))
		}
		if len(res.Advice) > 0 {
			res.Accept = brand.Cmd(accept...)
		}
	}
	if chosen {
		res.Test = brand.Cmd("homes", "--test")
	}
	if c.JSON {
		return c.PrintJSON(res)
	}
	c.Printf("%s", h.text(res, len(open) > 0))
	return nil
}

func (h *homesRun) text(res homesResult, open bool) string {
	var b strings.Builder
	b.WriteString("Where the notes of " + h.name() + " go\n")
	var t table
	for _, s := range res.Homes {
		switch {
		case s.Goes == "":
			t.add(strings.Join(s.Kinds, ", "), "no home yet, so they stay in the inbox")
		case s.Other != nil:
			said := "works with " + agentName(s.Other.Key.Agent) + ": " + s.Other.said()
			if h.agent() {
				said = "not tested yet by you; " + said
			}
			t.add(strings.Join(s.Kinds, ", "), s.Goes, said)
		case s.Proof == nil:
			t.add(strings.Join(s.Kinds, ", "), s.Goes, "not tested yet")
		default:
			t.add(strings.Join(s.Kinds, ", "), s.Goes, "works: "+s.Proof.said())
		}
	}
	b.WriteString(loopIndent(t.String(), "  "))
	if len(res.Advice) > 0 {
		var found []string
		for _, f := range res.Found {
			found = append(found, flat(f.What))
		}
		if len(found) == 0 {
			found = []string{"nothing that says where things go"}
		}
		b.WriteString("\nFound: " + strings.Join(found, ", ") + "\n")
		b.WriteString("Suggested\n")
		for _, a := range joinAdvice(res.Advice) {
			b.WriteString("  " + a.Kind + ": " + flat(a.Home) + "\n      " + a.Why + "\n")
		}
		if len(res.Untried) > 0 {
			b.WriteString("Not suggested, because nobody has tried it with " + brand.Title + " yet: " + strings.Join(res.Untried, ", ") + "\n  It can be chosen all the same, and the test shows whether it works.\n")
		}
		b.WriteString("\n")
		if h.agent() {
			if !h.c.Has("with") {
				b.WriteString("First count the tools you reach with connectors of your own account, which are not in the\n" +
					"project's files: " + brand.Cmd("homes", "--with", "TOOL") + " adds each to the suggestion.\n")
			}
			b.WriteString("Then ask the person in one short message: what you found, and for each kind the home you\n" +
				"suggest and why. They answer in their own words, such as \"yes, but ideas to another tool\".\n" +
				"Name the place inside a tool as well, as in \"" + homes.Example + "\". Say too that you then try\n" +
				"each home with one test note and delete it again: some tools delete only with their yes.\n" +
				"This chat waits for the answer, so it is no leftover: do not note it.\n")
		}
		b.WriteString("All as suggested:  " + res.Accept + "\n")
	}
	b.WriteString("Something else:  " + res.Choose + "\n")
	if h.rules.Personal {
		b.WriteString("  This is for one project. Without --here it is for every project on this computer.\n")
	}
	if res.Test != "" || h.agent() && open {
		b.WriteString("Try the homes:  " + brand.Cmd("homes", "--test") + "\n")
	}
	return b.String()
}

// joinAdvice puts kinds with the same home and reason on one line.
func joinAdvice(list []advise.Advice) (out []advise.Advice) {
	for _, a := range list {
		if n := len(out); n > 0 && out[n-1].Home == a.Home && out[n-1].Why == a.Why {
			out[n-1].Kind += ", " + a.Kind
			continue
		}
		out = append(out, a)
	}
	return out
}

// homeTest is what came of one home in a run of --test.
type homeTest struct {
	Kinds []string   `json:"kinds"`
	Goes  string     `json:"goes"`
	Works bool       `json:"works"`
	Proof *proof     `json:"proof,omitempty"`
	Title string     `json:"title,omitempty"` // for the agent: the title of the test note it makes
	Error *api.Error `json:"error,omitempty"`
}

const homesTestTitle = "Test note"

func (h *homesRun) test(only []string) error {
	c := h.c
	out := []homeTest{}
	var open []string
	reach := c.app.homes(h.rules)
	failed := false
	for _, s := range h.spots(only) {
		if s.Goes == "" {
			open = append(open, s.Kinds...)
			continue
		}
		code := proofCode()
		title := homesTestTitle + " " + code + ", please ignore"
		t := homeTest{Kinds: s.Kinds, Goes: s.Goes}
		if s.kind.Adapter() == nil {
			if h.agent() {
				t.Title = title
				h.known.ask(asked{Key: h.key(s.kind), Code: code, At: c.Now()})
			}
			out = append(out, t)
			continue
		}
		p, err := tryHome(c.Context(), reach, s.kind, brand.Title+" "+strings.ToLower(title[:1])+title[1:])
		if err != nil {
			t.Error, failed = api.AsError(homesError(err)), true
			h.known.drop(h.key(s.kind))
		} else {
			p.Key, p.When = h.key(s.kind), c.Now()
			t.Works, t.Proof = true, &p
			h.known.add(p)
		}
		out = append(out, t)
	}
	if len(out) == 0 {
		return api.Errorf(api.CodeNotFound, "nobody has chosen a home yet for %s, so there is nothing to test", strings.Join(open, ", ")).
			Hint("%s shows what would suit", brand.Cmd("homes"))
	}
	if err := h.known.write(h.file); err != nil {
		return err
	}
	if c.JSON {
		if err := c.PrintJSON(map[string]any{"homes": out, "undecided": open}); err != nil {
			return err
		}
	} else {
		c.Printf("%s", h.testText(out, open))
	}
	if failed {
		return Exit(api.ExitFailure)
	}
	return nil
}

// tryHome sends a test note through an adapter.
func tryHome(ctx context.Context, reach loop.Homes, k rules.Kind, title string) (proof, error) {
	at, err := reach(k)
	if err != nil {
		return proof{}, err
	}
	tester, ok := at.(home.Tester)
	if !ok {
		return proof{}, home.Refuse("%s has no test yet", k.Home)
	}
	done, err := tester.Test(ctx, title)
	return proof{Site: done.Site, At: string(done.At), Left: done.Left}, err
}

func homesError(err error) error {
	var e *home.Error
	if !errors.As(err, &e) {
		return err
	}
	code := api.CodeUnavailable
	if e.Cause == home.Refused {
		code = api.CodeRefused
	}
	out := api.Errorf(code, "%s", e.Message)
	for _, hint := range e.Hints {
		out = out.Hint("%s", hint)
	}
	return out
}

func (h *homesRun) testText(list []homeTest, open []string) string {
	var b strings.Builder
	turn := 0
	for _, t := range list {
		name := strings.Join(t.Kinds, ", ") + ": " + t.Goes
		switch {
		case t.Works:
			b.WriteString("+ " + name + "\n  works: the test note was written, read back and " + t.Proof.gone() + " (" + flat(t.Proof.Site) + ")\n")
		case t.Error != nil:
			b.WriteString("! " + name + "\n  does not work: " + flat(t.Error.Message) + "\n")
			for _, hint := range t.Error.Hints {
				b.WriteString("  try: " + flat(hint) + "\n")
			}
			b.WriteString("  Notes for it stay in the inbox until it does.\n")
		case t.Title != "":
			turn++
			b.WriteString("> " + name + "\n  yours to test, with the title: " + t.Title + "\n")
		default:
			b.WriteString("> " + name + "\n  only your agent reaches it. Say to it: \"Test my " + brand.Title + " homes.\"\n")
		}
	}
	if len(open) > 0 {
		b.WriteString("No home yet: " + strings.Join(open, ", ") + "\n")
	}
	if turn > 0 {
		b.WriteString("\nFor each that is yours, with your own tools:\n" +
			"  1. Make an entry with exactly that title in the place named. Its text: a test, nothing to do.\n" +
			"  2. Read it back by its address. A search can miss a new entry for a minute.\n" +
			"  3. Delete it. Where the tool cannot, archive or close it, and say which with --left.\n" +
			"  4. Record it: " + brand.Cmd("homes", "--seen", "ADDRESS", "--read", "TITLE", "--site", "NAME") + "\n" +
			"     NAME is the site or workspace the tool says it reached, never what you expect it to be.\n" +
			"If a step fails, record nothing. Tell the person what the tool said and what they can do.\n" +
			"Then say for each home, in one short message, whether it works and which site it is.\n")
	}
	return b.String()
}

// seen records an agent's word that its test note was there.
func (h *homesRun) seen() error {
	c := h.c
	at, read, site, left := strings.TrimSpace(c.Str("seen")), oneLine(c.Str("read")), oneLine(c.Str("site")), oneLine(c.Str("left"))
	if err := c.Err(); err != nil {
		return err
	}
	if read == "" || site == "" {
		return usagef("--seen needs --read, the title as you read it there, and --site, what was reached").
			Hint("an address alone proves nothing: it can be there without the note")
	}
	for flag, text := range map[string]string{"seen": at, "read": read, "site": site, "left": left} {
		if len(text) > 500 {
			return usagef("--%s is longer than 500 characters", flag)
		}
	}
	if u, err := url.Parse(at); err != nil || u.Scheme != "https" && u.Scheme != "http" || u.Host == "" {
		if !strings.ContainsAny(at, "/.") || strings.ContainsAny(at, " #") {
			return usagef("%s is not an address that somebody can open", quote(at)).
				Hint("give the web address, https://..., which the tool shows when you read the entry; for a file, its path")
		}
	}
	a := h.known.asked(read, c.Now())
	if a == nil {
		return api.Errorf(api.CodeNotFound, "no test of the last day has the code in %s", quote(cut(read, 80))).
			Hint("%s gives the title for a new one", brand.Cmd("homes", "--test"))
	}
	p := proof{Key: a.Key, Site: site, At: at, Left: left, When: c.Now()}
	h.known.add(p)
	if err := h.known.write(h.file); err != nil {
		return err
	}
	if c.JSON {
		return c.PrintJSON(map[string]any{"proof": p})
	}
	c.Printf("+ %s works: the test note was read back from %s and is %s\n", flat(p.Key.Spot), flat(p.Site), p.gone())
	return nil
}

func (p *proof) gone() string {
	if p.Left != "" {
		return "not deleted: " + flat(p.Left)
	}
	return "deleted again"
}

// agentName is what a person calls an agent.
func agentName(actor string) string {
	switch actor {
	case project.ActorClaudeCode:
		return "Claude Code"
	case project.ActorCodex:
		return "Codex"
	}
	return flat(actor)
}

func (p *proof) said() string {
	return fmt.Sprintf("%s, tested %s", flat(p.Site), p.When.UTC().Format(time.DateOnly))
}
