// Package rulestest gives tests a rules file in which a person has chosen every home. The
// preset leaves four kinds undecided, and most tests are about what happens after that.
package rulestest

import (
	"github.com/ostrenkiy/bycatch/internal/home"
	"github.com/ostrenkiy/bycatch/internal/home/hometest"
	"github.com/ostrenkiy/bycatch/internal/home/markdown"
	"github.com/ostrenkiy/bycatch/internal/homes"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// Tracker is a made-up tracker that Bycatch sends to by itself. No home that ships is one, and
// what happens when a send is refused, or gets no answer, has to hold for the next one as well.
// It is in the list of homes of every test that imports this package.
var Tracker = &home.Adapter{
	Key: "tracker", Answers: []string{"tracker"}, Doc: "an issue in a tracker that only tests have",
	Goes: func(home.Settings) string { return "an issue in this repository" },
	New:  func(home.Place) home.Home { return &hometest.Fake{} }, Together: true,
}

func init() {
	homes.Extend(homes.Home{Name: "a made-up tracker", Offer: homes.Tracker, Adapter: Tracker})
}

// Chosen is the preset with tasks in that tracker, ideas and decisions in a file each, and facts
// in the doc that is named when one is sorted. It is a setup for tests, which reaches both
// adapters, and no recommendation.
func Chosen() string { return chosen(rules.Choice{Kind: "task", Home: Tracker.Key}) }

// ByAgent is the same with tasks in GitHub Issues, which the agent makes. The built program can
// read it: the made-up tracker is not in there.
func ByAgent() string {
	c, err := rules.ParseChoice("--tasks", "task", "github")
	if err != nil {
		panic(err)
	}
	return chosen(c)
}

func chosen(tasks rules.Choice) string {
	out, err := rules.Fill(rules.Preset(), "the preset", []rules.Choice{
		tasks,
		{Kind: "idea", Home: markdown.Adapter.Key, Value: "docs/ideas.md"},
		{Kind: "decision", Home: markdown.Adapter.Key, Value: "docs/decisions.md"},
		{Kind: "fact", Home: markdown.Adapter.Key},
	})
	if err != nil {
		panic(err)
	}
	return out.Text
}
