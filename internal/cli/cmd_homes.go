package cli

import (
	"path/filepath"
	"slices"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

func init() {
	register(&Command{
		Name:     "homes",
		Summary:  "where notes go once they are sorted",
		Help:     homesHelp,
		Unlisted: true,
		Run:      runHomes,
	})
}

const homesHelp = `usage: {cmd} homes
Shows where each kind of note goes once it is sorted, and the command that
changes it. A kind that nobody has chosen a home for stays in the inbox; then
your agent asks you where such things live, and records your answer.
`

type homesResult struct {
	Project   string        `json:"project"`
	Homes     []homeSpot    `json:"homes"`
	Undecided []rules.Topic `json:"-"`
	Choose    string        `json:"choose"` // the command that records another answer
}

// homeSpot is one place and the kinds that go there.
type homeSpot struct {
	Kinds []string `json:"kinds"`
	Goes  string   `json:"goes,omitempty"` // empty: nobody has chosen yet
}

func runHomes(c *Context) error {
	if err := c.Err(); err != nil {
		return err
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
	res := homesResult{Project: cfg.Project, Homes: []homeSpot{}, Undecided: r.Undecided(), Choose: brand.Cmd(append(r.Command(), "--home", "KIND=HOME")...)}
	for _, k := range r.Kinds {
		goes := ""
		if k.Home != rules.HomeUndecided {
			goes = loopGoes(k)
		}
		if i := slices.IndexFunc(res.Homes, func(s homeSpot) bool { return s.Goes == goes }); i >= 0 {
			res.Homes[i].Kinds = append(res.Homes[i].Kinds, k.Name)
			continue
		}
		res.Homes = append(res.Homes, homeSpot{Kinds: []string{k.Name}, Goes: goes})
	}
	if c.JSON {
		return c.PrintJSON(res)
	}
	c.Printf("%s", homesText(res, homesName(cfg), cfg.Meta.Kind != api.KindPerson, r))
	return nil
}

// homesName is what a person calls the project: the name of a derived one ends in a digest.
func homesName(cfg *project.Config) string {
	if cfg.Derived {
		return flat(filepath.Base(cfg.Root))
	}
	return cfg.Project
}

func homesText(res homesResult, name string, agent bool, r *rules.Rules) string {
	var b strings.Builder
	b.WriteString("Where the notes of " + name + " go\n")
	var t table
	for _, s := range res.Homes {
		goes := s.Goes
		if goes == "" {
			goes = "no home yet, so they stay in the inbox"
		}
		t.add(strings.Join(s.Kinds, ", "), goes)
	}
	b.WriteString(loopIndent(t.String(), "  "))
	for _, topic := range res.Undecided {
		if agent {
			b.WriteString("Ask the person: " + topic.Question() + "\n")
		}
		b.WriteString("Record where " + topic.Words + " go:  " + r.Record(topic) + "\n")
	}
	b.WriteString("Change one:  " + res.Choose + "\n  " + rules.HomeWords() + "\n")
	if r.Personal {
		b.WriteString("  This is for one project. Without --here it is for every project on this computer.\n")
	}
	return b.String()
}
