package loop

import (
	"bufio"
	"cmp"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// Asked remembers, for one project on this machine, when a session was asked what it told the
// person and did not note. It is a file beside the store and not a part of the buffer: the hook
// and the session are on this machine, and the buffer can be one that many machines share. A line
// is a time, how large the record of the session was, and a session id, so nothing a session said
// is in it.
type Asked struct {
	File string
	Keep time.Duration // how long a line is remembered, askedKeep where it is 0
}

const (
	// askedKeep is how long a session is remembered: longer than one is gone on with.
	askedKeep = 60 * 24 * time.Hour
	// askedLarge is the size at which old lines are taken out.
	askedLarge = 64 << 10
)

// Last returns when a session was asked last and how large its record was then: a zero time where
// it never was. ok is false when the list cannot be read. Nobody is asked then: a question that
// comes at the end of every turn is worse than none.
func (a Asked) Last(session string) (at time.Time, record int64, ok bool) {
	if a.File == "" {
		return at, 0, false
	}
	f, err := os.Open(a.File)
	if err != nil {
		return at, 0, os.IsNotExist(err)
	}
	defer f.Close()
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		when, more, _ := strings.Cut(lines.Text(), " ")
		size, who, _ := strings.Cut(more, " ")
		if who != session {
			continue
		}
		t, err1 := time.Parse(time.RFC3339, when)
		n, err2 := strconv.ParseInt(size, 10, 64)
		if err1 == nil && err2 == nil {
			at, record = t, n
		}
	}
	return at, record, lines.Err() == nil
}

// All returns what stands in the lines of a session, in their order.
func (a Asked) All(session string) []int64 {
	text, err := os.ReadFile(a.File)
	if a.File == "" || err != nil {
		return nil
	}
	var out []int64
	for _, line := range strings.Split(string(text), "\n") {
		_, more, _ := strings.Cut(line, " ")
		number, who, _ := strings.Cut(more, " ")
		if n, err := strconv.ParseInt(number, 10, 64); err == nil && who == session {
			out = append(out, n)
		}
	}
	return out
}

// since returns each word that stands behind the number in a line that is not older than that: the
// sessions, or what else was noted there. It is nil when the list cannot be read.
func (a Asked) since(then time.Time) map[string]bool {
	text, err := os.ReadFile(a.File)
	if err != nil && (a.File == "" || !os.IsNotExist(err)) {
		return nil
	}
	out := map[string]bool{}
	for _, line := range strings.Split(string(text), "\n") {
		words := strings.Fields(line)
		if len(words) < 3 {
			continue
		}
		if at, err := time.Parse(time.RFC3339, words[0]); err == nil && at.After(then) {
			for _, w := range words[2:] {
				out[w] = true
			}
		}
	}
	return out
}

// numbers returns what stands in each line, of whatever age.
func (a Asked) numbers() (out []int64) {
	text, _ := os.ReadFile(a.File)
	for _, line := range strings.Split(string(text), "\n") {
		if words := strings.Fields(line); len(words) > 1 {
			if n, err := strconv.ParseInt(words[1], 10, 64); err == nil {
				out = append(out, n)
			}
		}
	}
	return out
}

// Add notes that a session is asked now, and reports whether it could: without that the session
// would be asked again and again, so it is not asked at all.
func (a Asked) Add(session string, record int64, now time.Time) bool {
	if a.File == "" || os.MkdirAll(filepath.Dir(a.File), 0o700) != nil {
		return false
	}
	a.trim(now)
	f, err := os.OpenFile(a.File, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return false
	}
	_, err = fmt.Fprintf(f, "%s %d %s\n", now.UTC().Format(time.RFC3339), record, session)
	return f.Close() == nil && err == nil
}

// trim takes out the old lines of a file that has grown. A line that another session adds at the
// same moment can get lost; that session is then asked once more.
func (a Asked) trim(now time.Time) {
	if info, err := os.Stat(a.File); err != nil || info.Size() < askedLarge {
		return
	}
	text, err := os.ReadFile(a.File)
	if err != nil {
		return
	}
	var keep strings.Builder
	for _, line := range strings.Split(string(text), "\n") {
		when, _, _ := strings.Cut(line, " ")
		if at, err := time.Parse(time.RFC3339, when); err == nil && now.Sub(at) < cmp.Or(a.Keep, askedKeep) {
			keep.WriteString(line + "\n")
		}
	}
	os.WriteFile(a.File, []byte(keep.String()), 0o600)
}

// The words an agent's advice on an item begins its reason with.
const (
	AdviceKeep = "keep"
	AdviceDrop = "leave out"

	// AdviceFault is "keep" for a fault that hits somebody. The person is reminded of it (faults.go).
	AdviceFault = "fault"
)

// Advice is what the agent that prepared an item recommends, read from the start of its reason:
// "Keep: …", "Leave out: …" or "Fault: …". It is empty where the reason begins in another way.
func Advice(why string) string {
	first, _, found := strings.Cut(why, ":")
	if !found {
		return ""
	}
	switch word := strings.ToLower(strings.Join(strings.Fields(first), " ")); word {
	case AdviceKeep, AdviceDrop, AdviceFault:
		return word
	}
	return ""
}

// WithoutAdvice is the reason as it goes home. The advice is for the person who says yes or no, and
// says nothing to somebody who reads the entry later.
func WithoutAdvice(why string) string {
	if Advice(why) == "" {
		return why
	}
	_, reason, _ := strings.Cut(why, ":")
	return strings.TrimSpace(reason)
}
