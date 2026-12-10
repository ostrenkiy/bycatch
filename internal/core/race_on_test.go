//go:build race

package core

// raceEnabled says the race detector is on. It slows the SQLite code several times
// over, so tests that hold an operation to a time limit only report under it.
const raceEnabled = true
