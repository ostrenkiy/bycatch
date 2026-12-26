package cli

import (
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/rules"
	"github.com/ostrenkiy/bycatch/internal/setup"
)

// setup --here is about the one repository a person is in. It is their yes that this repository
// may use its inbox, where that has to be asked, and it gives a project homes of its own without a
// file in it. No harness is set up to run it by itself.

// setupHereResult is what it prints with --json.
type setupHereResult struct {
	Project    string         `json:"project"`
	Repository string         `json:"repository"`
	LetIn      bool           `json:"let_in"`           // it was not in before
	Others     []string       `json:"others,omitempty"` // repositories that share the inbox
	Released   int            `json:"released,omitempty"`
	Rules      string         `json:"rules,omitempty"`
	Homes      []api.InitHome `json:"homes,omitempty"`
	Undecided  []string       `json:"undecided,omitempty"`
}

// setupHereConfig finds the project of this directory, or says why there is none.
func setupHereConfig(c *Context) (*project.Config, error) {
	cfg, err := c.Config()
	if e := api.AsError(err); e != nil && e.Code == api.CodeNotFound {
		if _, inside, _ := project.RepoAbove(c.Dir); !inside {
			return nil, api.Errorf(api.CodeNotFound, "%s is not in a Git repository, and the inbox belongs to one", flat(c.Dir)).
				Hint("run it in a repository, or make one here with `git init`")
		}
		return nil, api.Errorf(api.CodeNotFound, "this computer is not set up yet, and this repository has no %s", brand.ProjectFile()).
			Hint("%s sets it up, and then you choose the projects", brand.Cmd("setup")).
			Hint("%s sets up this repository alone, with files that you commit", brand.Cmd("init"))
	}
	if err != nil {
		return nil, err
	}
	if cfg.DataDir == "" || !project.OwnDataDir(cfg.DataDir) {
		return nil, setupNoPlace(cfg.DataDir)
	}
	return cfg, nil
}

func setupHere(c *Context, choices []rules.Choice) error {
	cfg, err := setupHereConfig(c)
	if err != nil {
		return err
	}
	dir, personal, on := rulesDir(cfg)
	if (len(choices) > 0 || c.Has("ask-first")) && !personal {
		if on {
			return api.Errorf(api.CodeConflict, "this project has rules of its own, which everybody who works in it shares: %s", flat(rules.Path(dir))).
				Hint("%s with the same choices changes them there", brand.Cmd("init"))
		}
		return api.Errorf(api.CodeConflict, "this project has a project file and no inbox yet").
			Hint("%s gives it one", brand.Cmd("init"))
	}
	// What waits is kept under the name that was refused.
	waits, err := heldDir(cfg)
	if err != nil {
		return err
	}
	if c.Bool("apart") {
		if cfg.Copy == "" {
			return api.Errorf(api.CodeUsage, "--apart is for a second copy of a repository, and this one has an inbox of its own already: %s", cfg.Project)
		}
		if cfg.Project, err = project.NameApart(cfg.DataDir, c.Dir); err != nil {
			return err
		}
		cfg.Copy = ""
	}
	root, err := cfg.Repository()
	if err != nil {
		return err
	}
	res := setupHereResult{Project: cfg.Project, Repository: project.Place(root)}
	before, err := project.Attached(cfg.DataDir, cfg.Project)
	if err != nil {
		return err
	}
	for _, other := range before {
		if !project.OnRecord([]string{root}, other) {
			res.Others = append(res.Others, project.Place(other))
		}
	}
	if personal && (len(choices) > 0 || c.Has("ask-first")) {
		if err := setupHereRules(c, cfg, dir, choices); err != nil {
			return err
		}
	}
	if res.LetIn, err = cfg.LetIn(); err != nil {
		return err
	}
	cfg.Copy = "" // it is in now
	if res.LetIn && cfg.Meta.Session != "" {
		loopAsked(cfg).Add(hereKey+cfg.Meta.Session, 0, c.Now())
	}
	l, err := c.LoopAt(cfg)
	if err != nil {
		return err
	}
	if l != nil {
		if res.Released, err = setupRelease(c, waits, cfg); err != nil {
			return err
		}
		res.Rules = l.Rules.File
		res.Homes, res.Undecided = setupHomes(l.Rules, "this repository")
	}
	if c.JSON {
		return c.PrintJSON(res)
	}
	c.Printf("%s", setupHereText(c, cfg, l != nil && l.Rules.Personal, res))
	return nil
}

const (
	// hereKey stands, with the session after it, for "switched on here" in the list of what was asked.
	hereKey = "here:"
	// hereRests is how long the look back rests in the session that did it. The answer to "Use Bycatch here" is
	// about nothing else, and asked at once the agent only said it a second time.
	hereRests = 5 * time.Minute
)

// hereJustNow reports whether the session has just switched this repository on.
func hereJustNow(c *Context, cfg *project.Config, session string) bool {
	if cfg.DataDir == "" {
		return false
	}
	at, _, ok := loopAsked(cfg).Last(hereKey + session)
	return ok && !at.IsZero() && c.Now().Sub(at) < hereRests
}

// setupHereRules writes the rules of one project that its user keeps to themselves. They start
// from what holds there now.
func setupHereRules(c *Context, cfg *project.Config, from string, choices []rules.Choice) error {
	r, err := rules.LoadPersonal(from, cfg.Root)
	if err != nil {
		return err
	}
	if err := setupKinds(r, choices); err != nil {
		return err
	}
	ask, err := setupAskFirst(c, r, choices)
	if err != nil {
		return err
	}
	text, err := os.ReadFile(r.File)
	if err != nil {
		return api.Errorf(api.CodeConflict, "cannot read %s: %v", flat(r.File), err)
	}
	own := project.StoreDir(cfg.DataDir, cfg.Project)
	path := filepath.Join(own, brand.RulesFile())
	out, err := setup.ChooseRules(string(text), path, choices, ask)
	if err != nil {
		return err
	}
	err = os.MkdirAll(own, 0o700)
	if err == nil {
		err = replaceFile(path, out)
	}
	if err != nil {
		return setupDataFailure(own, err)
	}
	return nil
}

// replaceFile writes a file whole or not at all.
func replaceFile(path, text string) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".new-*")
	if err != nil {
		return err
	}
	_, err = tmp.WriteString(text)
	if e := tmp.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

func setupHereText(c *Context, cfg *project.Config, personal bool, res setupHereResult) string {
	var b strings.Builder
	b.WriteString("This repository uses the inbox " + res.Project)
	if len(res.Others) > 0 {
		b.WriteString(", together with " + initOwners(res.Others))
	}
	b.WriteString(".")
	if cfg.Derived {
		b.WriteString(" No file was written into it.")
	}
	b.WriteString("\n")
	if res.Released > 0 {
		b.WriteString(plural(res.Released, "note that waited is", "notes that waited are") + " in it now.\n")
	}
	if res.Rules == "" {
		return b.String()
	}
	b.WriteString("\nWhere things go\n")
	var t table
	for _, h := range res.Homes {
		t.add(h.Kind, h.Home)
	}
	if len(res.Undecided) > 0 {
		t.add(strings.Join(res.Undecided, ", "), "nobody has chosen yet, so they stay in the inbox")
	}
	b.WriteString(loopIndent(t.String(), "  "))
	if len(res.Undecided) > 0 {
		b.WriteString("\nThat needs no answer now: the first of them that is sent home asks. If the person wants to choose already, " + brand.Cmd("homes") + " says what would suit.\n")
	}
	if len(res.Homes) > 0 {
		b.WriteString("\n" + brand.Cmd("homes", "--test") + " tries each with a test note.\n")
	}
	switch {
	case !personal:
		b.WriteString("\nThe project says so itself, in " + brand.RulesFile() + ".\n")
	default:
		b.WriteString("\nChange it for this project alone, without a file in it:\n  " +
			brand.Cmd("setup", "--here", "--tasks", "HOME") + ", or --decisions HOME\n  " + rules.HomeWords() + "\n")
	}
	return b.String()
}

// setupLeave takes back the yes for one repository. Its notes stay.
func setupLeave(c *Context) error {
	cfg, err := setupHereConfig(c)
	if err != nil {
		return err
	}
	root, err := cfg.Repository()
	if err != nil {
		return err
	}
	gone, err := cfg.TakeOut()
	if err != nil {
		return err
	}
	if c.JSON {
		return c.PrintJSON(map[string]any{"project": cfg.Project, "repository": project.Place(root), "removed": gone})
	}
	if !gone {
		c.Printf("This repository was not let into the inbox %s on this computer, so nothing had to be taken back.\n", cfg.Project)
		return nil
	}
	c.Printf("This repository is taken off the inbox %s. Its notes stay there; `%s` lets it in again.\n", cfg.Project, project.LetInCommand())
	return nil
}
