package rank

import "flag"

// OtherFloors asks the small-store tests for their tables under other floors as well:
//
//	go test ./internal/rank -run 'TestStoreSizeDoesNotDecide|TestPairsInSmallStores' -v -floors
var OtherFloors = flag.Bool("floors", false, "also measure other floors under the store size")

// WithSmallStore returns the default ranker with another floor under the store size
// (smallStore); 0 weighs every store as it is.
func WithSmallStore(tasks float64) Ranker { return lexical{margin: strongMargin, minTasks: tasks} }
