package loop

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Shown remembers which session on this machine was shown a note that fits, and which note. It is a
// folder with a small file for each such session: several hooks of one session can run at the same
// moment, and of those only one can create the file. No text of a note is in it.
type Shown struct{ Dir string }

const (
	// shownRest is how long a note is not shown again, to no session on this machine. A person who
	// was asked and said nothing is not to be asked by every session of the same week.
	shownRest = 7 * 24 * time.Hour
	// shownKeep is how long a session is remembered: longer than one is gone on with.
	shownKeep = 60 * 24 * time.Hour
)

func (s Shown) file(session string) string {
	sum := sha256.Sum256([]byte(session))
	return filepath.Join(s.Dir, hex.EncodeToString(sum[:16]))
}

// Had reports whether a session was shown a note already.
func (s Shown) Had(session string) bool {
	_, err := os.Lstat(s.file(session))
	return !os.IsNotExist(err)
}

// Note is the note that a session was shown, by its short name and its project, or nothing.
func (s Shown) Note(session string) (ref, project string) {
	text, err := os.ReadFile(s.file(session))
	if err != nil {
		return "", ""
	}
	var when string
	fmt.Sscan(string(text), &when, &ref, &project)
	return ref, project
}

// putOff is what a session's file says when its look back waits for the end of a later turn.
const putOff = "look back later\n"

// PutOff notes that a session's look back waits, and reports whether it may: once in a session.
func (s Shown) PutOff(session string) bool {
	if s.Waits(session) {
		return false
	}
	f, err := os.OpenFile(s.file(session), os.O_WRONLY|os.O_APPEND, 0)
	if err != nil {
		return false
	}
	_, err = f.WriteString(putOff)
	return f.Close() == nil && err == nil
}

// Waits reports whether a session's look back was put off.
func (s Shown) Waits(session string) bool {
	text, err := os.ReadFile(s.file(session))
	return err == nil && strings.HasSuffix(string(text), putOff)
}

// Resting are the notes of a project that were shown to some session a short while ago. Old files
// are deleted on the way.
func (s Shown) Resting(project string, now time.Time) map[string]bool {
	out := map[string]bool{}
	entries, err := os.ReadDir(s.Dir)
	if err != nil {
		return out
	}
	for _, e := range entries {
		file := filepath.Join(s.Dir, e.Name())
		text, err := os.ReadFile(file)
		if err != nil {
			continue
		}
		var when, ref, of string
		fmt.Sscan(string(text), &when, &ref, &of)
		at, err := time.Parse(time.RFC3339, when)
		switch {
		case err != nil: // being written, or not ours
		case now.Sub(at) > shownKeep:
			os.Remove(file)
		case of == project && now.Sub(at) < shownRest:
			out[ref] = true
		}
	}
	return out
}

// Claim notes that a session is shown a note now, and reports whether it may be: not when it was
// shown one before, and not when that cannot be written down.
func (s Shown) Claim(session, project, ref string, now time.Time) bool {
	if s.Dir == "" || os.MkdirAll(s.Dir, 0o700) != nil {
		return false
	}
	f, err := os.OpenFile(s.file(session), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return false
	}
	_, err = f.WriteString(strings.Join([]string{now.UTC().Format(time.RFC3339), ref, project}, " ") + "\n")
	return f.Close() == nil && err == nil
}
