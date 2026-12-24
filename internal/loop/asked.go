package loop

import (
	"bufio"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Asked remembers, for one project on this machine, which sessions were asked what they told the
// person and did not note. It is a file beside the store and not a part of the buffer: the hook
// and the session are on this machine, and the buffer can be one that many machines share. A line
// is a time and a session id, so nothing a session said is in it.
type Asked struct{ File string }

const (
	// askedKeep is how long a session is remembered: longer than one is gone on with.
	askedKeep = 60 * 24 * time.Hour
	// askedLarge is the size at which old lines are taken out.
	askedLarge = 64 << 10
)

// Has reports whether a session was asked. A list that cannot be read has everybody: a question
// that comes at the end of every turn is worse than none.
func (a Asked) Has(session string) bool {
	if a.File == "" {
		return true
	}
	f, err := os.Open(a.File)
	if err != nil {
		return !os.IsNotExist(err)
	}
	defer f.Close()
	lines := bufio.NewScanner(f)
	for lines.Scan() {
		if _, who, _ := strings.Cut(lines.Text(), " "); who == session {
			return true
		}
	}
	return lines.Err() != nil
}

// Add notes that a session is asked now, and reports whether it could: without that the session
// would be asked again and again, so it is not asked at all.
func (a Asked) Add(session string, now time.Time) bool {
	if a.File == "" || os.MkdirAll(filepath.Dir(a.File), 0o700) != nil {
		return false
	}
	a.trim(now)
	f, err := os.OpenFile(a.File, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return false
	}
	_, err = f.WriteString(now.UTC().Format(time.RFC3339) + " " + session + "\n")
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
		if at, err := time.Parse(time.RFC3339, when); err == nil && now.Sub(at) < askedKeep {
			keep.WriteString(line + "\n")
		}
	}
	os.WriteFile(a.File, []byte(keep.String()), 0o600)
}

// The two words an agent's advice on an item begins its reason with.
const (
	AdviceKeep = "keep"
	AdviceDrop = "leave out"
)

// Advice is what the agent that prepared an item recommends, read from the start of its reason:
// "Keep: …" or "Leave out: …". It is empty where the reason begins in another way.
func Advice(why string) string {
	first, _, found := strings.Cut(why, ":")
	if !found {
		return ""
	}
	switch word := strings.ToLower(strings.Join(strings.Fields(first), " ")); word {
	case AdviceKeep, AdviceDrop:
		return word
	}
	return ""
}
