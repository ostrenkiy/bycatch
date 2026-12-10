package rank

// WithSmallStore returns the default ranker with another floor under the store size
// (smallStore); 0 weighs every store as it is.
func WithSmallStore(tasks float64) Ranker { return lexical{margin: strongMargin, minTasks: tasks} }
