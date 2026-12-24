package cli

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ostrenkiy/tq/internal/advise"
	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
	"github.com/ostrenkiy/tq/internal/home/github"
	"github.com/ostrenkiy/tq/internal/project"
	"github.com/ostrenkiy/tq/internal/rules"
)

// Where things go is chosen by a person, for each kind of item. init looks at what the
// project uses, advises, and records what was said: at a terminal in a short dialogue, and
// everywhere else through flags. It never waits for an answer that nobody can give, and what
// nobody chose stays undecided in the rules file.

// initChoices reads the flags that answer where things go. --home speaks of one kind and
// goes before the two flags that speak of a pair.
func initChoices(c *Context) ([]rules.Choice, error) {
	var out []rules.Choice
	have := map[string]bool{}
	for _, v := range c.Strs("home") {
		kind, answer, ok := strings.Cut(v, "=")
		kind = strings.ToLower(strings.TrimSpace(kind))
		if !ok || kind == "" {
			return nil, api.Errorf(api.CodeUsage, "--home %s does not say which kind goes where", quote(v)).
				Hint("write it as --home KIND=HOME, such as --home %s", shellQuote("task=Linear, team Web"))
		}
		if have[kind] {
			return nil, api.Errorf(api.CodeUsage, "--home is given twice for the kind %s", quote(kind)).Hint("give one home for each kind")
		}
		choice, err := rules.ParseChoice("--home "+kind, kind, answer)
		if err != nil {
			return nil, err
		}
		have[kind] = true
		out = append(out, choice)
	}
	for _, t := range rules.Topics {
		if !c.Has(t.Flag) {
			continue
		}
		choices, err := t.Choices(c.Str(t.Flag))
		if err != nil {
			return nil, err
		}
		for _, choice := range choices {
			if !have[choice.Kind] {
				have[choice.Kind] = true
				out = append(out, choice)
			}
		}
	}
	return out, nil
}

// initRules returns the rules a repository has, or those it is about to get.
func initRules(dir string) (*rules.Rules, error) {
	if rules.Exists(dir) {
		return rules.Load(dir)
	}
	return rules.Parse(rules.Preset(), brand.RulesFile())
}

// initOpen lists the kinds without a home that the choices do not speak of.
func initOpen(r *rules.Rules, choices []rules.Choice) []string {
	said := map[string]bool{}
	for _, c := range choices {
		said[c.Kind] = true
	}
	var out []string
	for _, k := range r.Kinds {
		if k.Home == rules.HomeUndecided && !said[k.Name] {
			out = append(out, k.Name)
		}
	}
	return out
}

// initHomes settles where things go before anything is written: from the flags, and at a
// terminal from the person. The report says what was found and advised for the kinds that
// the flags leave open.
func initHomes(c *Context, cfg *project.Config, choices []rules.Choice) ([]rules.Choice, advise.Report, error) {
	r, err := initRules(c.Dir)
	if err != nil {
		if len(choices) == 0 {
			// The commands that need the file say what is wrong with it.
			return nil, advise.Report{}, nil
		}
		return nil, advise.Report{}, err
	}
	for _, choice := range choices {
		if _, ok := r.Kind(choice.Kind); !ok {
			for _, t := range rules.Topics { // of a pair, a repository may have one kind only
				if c.Has(t.Flag) && rules.TopicOf(choice.Kind).Flag == t.Flag {
					ok = true
				}
			}
			if !ok {
				return nil, advise.Report{}, r.NotAKind(choice.Kind)
			}
		}
	}
	// What was put off is advised on and not asked about once more.
	var chosen []rules.Choice
	for _, choice := range choices {
		if choice.Home != "" {
			chosen = append(chosen, choice)
		}
	}
	without := initOpen(r, chosen)
	if len(without) == 0 {
		return choices, advise.Report{}, nil
	}
	report := advise.Look(c.Dir, advise.Seen{Remotes: project.GitRemotes(c.Dir), GitHub: c.app.hasGitHub()}, without)
	open := initOpen(r, choices)
	if len(open) > 0 && !c.JSON && cfg.Meta.Kind == api.KindPerson && c.app.interactive() {
		said, err := initDialogue(c, r, report, open)
		if err != nil {
			return nil, report, err
		}
		choices = append(choices, said...)
	}
	return choices, report, nil
}

// hasGitHub reports whether the GitHub command-line program is on PATH.
func (a *App) hasGitHub() bool {
	if a.GitHub != nil {
		return a.GitHub()
	}
	return github.Installed()
}

// interactive reports whether a person can be asked: what they type arrives here, and what
// is printed arrives with them.
func (a *App) interactive() bool {
	if a.whole != nil {
		return a.whole.interactive()
	}
	if a.Interactive != nil {
		return a.Interactive()
	}
	return project.IsTerminal(a.Stdin) && project.IsTerminal(a.Stderr)
}

// errNoAnswer ends a dialogue whose input has ended.
var errNoAnswer = io.EOF

// initLines reads what a person types, a line at a time, and gives up when the process is
// told to stop: a read from a terminal does not end by itself then.
type initLines struct {
	ctx   context.Context
	lines chan string
}

func newInitLines(ctx context.Context, in io.Reader) *initLines {
	l := &initLines{ctx: ctx, lines: make(chan string)}
	go func() {
		defer close(l.lines)
		b := bufio.NewReader(io.LimitReader(in, 64<<10))
		for {
			line, err := b.ReadString('\n')
			if err == nil || line != "" {
				select {
				case l.lines <- strings.TrimSpace(line):
				case <-ctx.Done():
					return
				}
			}
			if err != nil {
				return
			}
		}
	}()
	return l
}

func (l *initLines) next() (string, error) {
	stopped := func() error {
		return api.Errorf(api.CodeUnavailable, "stopped before anything was written").Hint("%s starts again", brand.Cmd("init"))
	}
	select {
	case line, ok := <-l.lines:
		if ok {
			return line, nil
		}
		// Ctrl-C at a terminal can end the input a moment before the signal is seen.
		select {
		case <-l.ctx.Done():
			return "", stopped()
		case <-time.After(300 * time.Millisecond):
			return "", errNoAnswer
		}
	case <-l.ctx.Done():
		return "", stopped()
	}
}

// initTries is how often a question is put before the choice is left for later.
const initTries = 3

// initDialogue shows what was found and advised, and asks. Enter always means later: nothing
// is chosen by saying nothing.
func initDialogue(c *Context, r *rules.Rules, report advise.Report, open []string) ([]rules.Choice, error) {
	in := newInitLines(c.Context(), c.Stdin)
	say := func(format string, args ...any) { fmt.Fprintf(c.Stderr, format, args...) }
	say("%s", initReportText(report))
	advised := map[string]rules.Choice{}
	for _, a := range report.Advice {
		advised[a.Kind] = a.Choice
	}
	isOpen := map[string]bool{}
	for _, kind := range open {
		isOpen[kind] = true
	}

	say("Where should things go? Nothing is recorded until you choose.\n")
	if len(advised) > 0 {
		say("  a  accept all of the advice\n")
	}
	say("  g  choose by group\n  k  choose for each kind\n  l  decide later (or press Enter)\n")
	how := ""
	for try := 0; how == "" && try < initTries; try++ {
		say("> ")
		line, err := in.next()
		if err == errNoAnswer {
			return nil, nil
		} else if err != nil {
			return nil, err
		}
		switch strings.ToLower(line) {
		case "a", "accept":
			if len(advised) > 0 {
				how = "a"
			}
		case "g", "group":
			how = "g"
		case "k", "kind":
			how = "k"
		case "", "l", "later":
			return nil, nil
		}
		if how == "" {
			say("Type one of the letters above.\n")
		}
	}
	var out []rules.Choice
	switch how {
	case "":
		return nil, nil
	case "a":
		for _, kind := range open {
			if choice, ok := advised[kind]; ok {
				out = append(out, choice)
			}
		}
		return out, nil
	}

	say("%s.\nType a to take the advice, or press Enter to decide later.\n", rules.HomeWords)
	// ask puts one question about some kinds; read turns a line into their homes.
	ask := func(kinds []string, words string, read func(string) ([]rules.Choice, *api.Error)) error {
		for try := 0; try < initTries; try++ {
			say("%s > ", words)
			line, err := in.next()
			if err != nil {
				return err
			}
			var got []rules.Choice
			switch strings.ToLower(line) {
			case "":
				return nil
			case "a", "advice":
				for _, kind := range kinds {
					if choice, ok := advised[kind]; ok {
						got = append(got, choice)
					}
				}
			default:
				var bad *api.Error
				if got, bad = read(line); bad != nil {
					say("%s\n", bad.Message)
					for _, hint := range bad.Hints {
						say("  %s\n", hint)
					}
					continue
				}
			}
			for _, choice := range got {
				if isOpen[choice.Kind] {
					out = append(out, choice)
				}
			}
			return nil
		}
		return nil
	}
	done := map[string]bool{}
	for _, kind := range open {
		if done[kind] {
			continue
		}
		var err error
		t := rules.TopicOf(kind)
		if how == "g" && t.Flag != "" {
			for _, k := range t.Kinds {
				done[k] = true
			}
			err = ask(t.Kinds, t.Words, t.Choices)
		} else {
			k, _ := r.Kind(kind)
			words := kind
			if k.Is != "" {
				words += " (" + flat(rules.Shown(k.Is)) + ")"
			}
			err = ask([]string{kind}, words, func(line string) ([]rules.Choice, *api.Error) {
				choice, bad := rules.ParseChoice("the answer", kind, line)
				return []rules.Choice{choice}, bad
			})
		}
		if err == errNoAnswer {
			return out, nil
		} else if err != nil {
			return nil, err
		}
	}
	return out, nil
}

// initReportText is what was found and what is advised.
func initReportText(r advise.Report) string {
	var b strings.Builder
	var found []string
	for _, f := range r.Found {
		what := f.What
		if f.Where != "" {
			what += " in " + f.Where
		}
		found = append(found, what)
	}
	if len(found) == 0 {
		found = []string{"nothing that says where things go"}
	}
	b.WriteString("What this project uses, by its files: " + strings.Join(found, "; ") + "\n")
	if len(r.Advice) == 0 {
		return b.String()
	}
	b.WriteString("Advice, by what each kind needs and what each home offers:\n")
	var t table
	for _, a := range r.Advice {
		t.add(a.Kind, a.Home, a.Fit+" fit: "+a.Why)
	}
	b.WriteString(loopIndent(t.String(), "  "))
	return b.String()
}

// initHomesResult says where things go after the run: the kinds that were chosen in it, and
// the ones that nobody has chosen a home for, with the advice. It is nil where there is
// neither.
func initHomesResult(c *Context, choices []rules.Choice, report advise.Report) *api.InitHomes {
	r, err := rules.Load(c.Dir)
	if err != nil {
		return nil
	}
	var out api.InitHomes
	for _, choice := range choices {
		k, ok := r.Kind(choice.Kind)
		if choice.Home == "" || !ok {
			continue
		}
		h := api.InitHome{Kind: k.Name, Home: loopGoes(k)}
		if offer, ok := advise.Class(rules.Choice{Home: k.Home, Path: k.Path, Place: k.Place}); ok {
			if g, why, ok := advise.Match(k.Name, offer); ok && g != advise.Good {
				h.Note = fmt.Sprintf("%s fit: %s", g, why)
			}
		}
		out.Chosen = append(out.Chosen, h)
	}
	open := map[string]bool{}
	for _, t := range r.Undecided() {
		for _, kind := range t.Kinds {
			out.Undecided = append(out.Undecided, kind)
			open[kind] = true
		}
	}
	if len(out.Undecided) > 0 {
		for _, f := range report.Found {
			out.Found = append(out.Found, api.InitFound{What: f.What, Where: f.Where})
		}
		accept := []string{"init"}
		for _, a := range report.Advice {
			if open[a.Kind] {
				out.Advice = append(out.Advice, api.InitAdvice{Kind: a.Kind, Home: a.Home, Fit: a.Fit, Why: a.Why})
				accept = append(accept, "--home", shellQuote(a.Kind+"="+a.Home))
			}
		}
		if len(accept) > 1 {
			out.Accept = brand.Cmd(accept...)
		}
		out.Choose = brand.Cmd("init", "--home", "KIND=HOME")
	}
	if len(out.Chosen) == 0 && len(out.Undecided) == 0 {
		return nil
	}
	return &out
}

// initHomesText renders that result under the report of the files.
func initHomesText(h *api.InitHomes) string {
	var b strings.Builder
	if len(h.Chosen) > 0 {
		b.WriteString("where things go, in " + brand.RulesFile() + ", where a person can change it:\n")
		var t table
		for _, k := range h.Chosen {
			t.add(k.Kind, facts(k.Home, k.Note))
		}
		b.WriteString(loopIndent(t.String(), "  "))
	}
	if len(h.Undecided) == 0 {
		return b.String()
	}
	b.WriteString("nobody has chosen yet where these go, so they stay in the buffer: " + strings.Join(h.Undecided, ", ") + "\n")
	var report advise.Report
	for _, f := range h.Found {
		report.Found = append(report.Found, advise.Found{What: f.What, Where: f.Where})
	}
	for _, a := range h.Advice {
		report.Advice = append(report.Advice, advise.Advice{Kind: a.Kind, Home: a.Home, Fit: a.Fit, Why: a.Why})
	}
	b.WriteString(loopIndent(initReportText(report), "  "))
	b.WriteString("  The person chooses. An agent asks them before it records anything, and adds the tools that\n" +
		"  only it knows of, such as its own connectors.\n")
	if h.Accept != "" {
		b.WriteString("  All of the advice: " + h.Accept + "\n")
	}
	b.WriteString("  Something else: " + h.Choose + ", or --tasks HOME for tasks and ideas and --decisions HOME\n" +
		"  for decisions and facts. " + rules.HomeWords + "\n")
	return b.String()
}

// initGitHub says what a person has to do before items can become GitHub issues, as far as
// that can be told without starting gh.
func initGitHub(c *Context, choices []rules.Choice) []string {
	var kinds []string
	for _, choice := range choices {
		if choice.Home == rules.HomeGitHub {
			kinds = append(kinds, choice.Kind)
		}
	}
	if len(kinds) == 0 {
		return nil
	}
	what := "GitHub Issues was chosen for " + strings.Join(kinds, ", ")
	var out []string
	switch on, host := advise.OnGitHub(project.GitRemotes(c.Dir)); {
	case on:
	case host == "":
		out = append(out, what+", and no remote of this repository on GitHub was found. Add one, or a send fails and the item stays in the buffer.")
	default:
		out = append(out, fmt.Sprintf(
			"%s, and the Git remote of this repository is on %s. Unless that is a GitHub server that gh is signed in to, a send fails and the item stays in the buffer: then add a remote on GitHub, or change `home` in %s.",
			what, host, brand.RulesFile()))
	}
	if c.app.hasGitHub() {
		return append(out, what+", which takes a sign-in in gh: `gh auth status` shows whether there is one, and `gh auth login` makes it.")
	}
	return append(out, what+", and gh is not on PATH. Install it from https://cli.github.com and sign in with `gh auth login`; until then a send fails and the item stays in the buffer.")
}

// initRecordOnly reports whether a run only records where things go: the repository is set
// up, and nothing but homes was named. The rest of the setup is then not touched, which may
// be for one harness only.
func initRecordOnly(c *Context, choices []rules.Choice) bool {
	if len(choices) == 0 || !rules.Exists(c.Dir) {
		return false
	}
	for _, name := range []string{"project", "only", "no-allow", "join"} {
		if c.Has(name) {
			return false
		}
	}
	info, err := os.Lstat(filepath.Join(c.Dir, brand.ProjectFile()))
	return err == nil && info.Mode().IsRegular()
}
