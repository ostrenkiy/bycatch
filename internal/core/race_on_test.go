//go:build race

package core

// raceEnabled says the race detector is on. It slows the SQLite code some twenty times
// over. The tests that are heavy on that code and run on one goroutine (the timing
// test, the budget walk, the long property runs) are skipped or shortened under it:
// they have nothing for the detector to find, and the tests that do (several Hubs
// racing on one file, one Hub used from many goroutines) run in full.
const raceEnabled = true
