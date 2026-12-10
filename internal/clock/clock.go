// Package clock is the one place the program asks what time it is.
//
// The core and the command line both take time from a Clock so that tests can move it.
// File is a test seam: it reads unix seconds from a file on every call, which lets one
// test harness advance time for short-lived CLI processes and for a long-lived
// `serve` process alike.
package clock

import (
	"os"
	"strconv"
	"strings"
	"time"
)

// Clock reports the current time.
type Clock interface {
	Now() time.Time
}

type system struct{}

func (system) Now() time.Time { return time.Now().UTC() }

// System is the wall clock, in UTC.
func System() Clock { return system{} }

type file struct{ path string }

// Now reads unix seconds from the file. If the file is missing or unreadable it falls
// back to the wall clock rather than failing the command.
func (f file) Now() time.Time {
	b, err := os.ReadFile(f.path)
	if err != nil {
		return time.Now().UTC()
	}
	n, err := strconv.ParseInt(strings.TrimSpace(string(b)), 10, 64)
	if err != nil {
		return time.Now().UTC()
	}
	return time.Unix(n, 0).UTC()
}

// File returns a clock that reads unix seconds from path on every call.
func File(path string) Clock { return file{path: path} }

// Fixed returns a clock that always reports t. For unit tests.
func Fixed(t time.Time) Clock { return fixed{t.UTC()} }

type fixed struct{ t time.Time }

func (f fixed) Now() time.Time { return f.t }
