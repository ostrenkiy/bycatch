// Package rulestest gives tests a rules file in which a person has chosen every home. The
// preset leaves four kinds undecided, and most tests are about what happens after that.
package rulestest

import (
	"github.com/ostrenkiy/bycatch/internal/home/github"
	"github.com/ostrenkiy/bycatch/internal/home/markdown"
	"github.com/ostrenkiy/bycatch/internal/rules"
)

// Chosen is the preset with tasks in GitHub Issues, ideas and decisions in a file each, and
// facts in the doc that is named when one is sorted. It is a setup for tests, which reaches
// both adapters, and no recommendation.
func Chosen() string {
	out, err := rules.Fill(rules.Preset(), "the preset", []rules.Choice{
		{Kind: "task", Home: github.Adapter.Key},
		{Kind: "idea", Home: markdown.Adapter.Key, Value: "docs/ideas.md"},
		{Kind: "decision", Home: markdown.Adapter.Key, Value: "docs/decisions.md"},
		{Kind: "fact", Home: markdown.Adapter.Key},
	})
	if err != nil {
		panic(err)
	}
	return out.Text
}
