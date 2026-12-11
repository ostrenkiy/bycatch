package rank

import "flag"

// OtherFloors asks the small-store tests for their tables under other floors as well:
//
//	go test ./internal/rank -run 'TestStoreSizeDoesNotDecide|TestPairsInSmallStores' -v -floors
var OtherFloors = flag.Bool("floors", false, "also measure other floors under the store size")

// WithSmallStore returns the default ranker with another floor under the store size
// (smallStore); 0 weighs every store as it is.
func WithSmallStore(tasks float64) Ranker { return lexical{margin: strongMargin, minTasks: tasks} }

// The hand-written sets of TestOtherWording, for the replays.
var OtherParaphrases, OtherUnrelated, BlindParaphrases, BlindUnrelated = otherParaphrases, otherUnrelated, blindParaphrases, blindUnrelated

// ruleNamed names the rules that can be held against a match (apart) by what each adds.
var ruleNamed = map[string]rule{
	"one title whole in the other":           wholeTitle,
	"one name that both add to":              oneName,
	"a difference at one place among others": manyGaps,
	"marks of dropped words":                 markWords,
	"different numbers":                      numbering,
	"undoing":                                undoing,
}

// Rules lists the names of the rules, in the order TestRuleCosts adds them.
var Rules = []string{"one title whole in the other", "one name that both add to", "a difference at one place among others",
	"marks of dropped words", "different numbers", "undoing"}

// Without returns the default ranker with the named rules left out.
func Without(names ...string) Ranker {
	r := lexical{margin: strongMargin, minTasks: smallStore}
	for _, name := range names {
		r.without |= ruleNamed[name]
	}
	return r
}
