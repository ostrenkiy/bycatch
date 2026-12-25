package buffer

import (
	"encoding/json"
	"strings"
	"time"
)

// Origin is where a leftover was noticed, as far as that was known. All but Lines outlives the
// sort, so that a sorted item still says it when the session and the branch are long gone.
type Origin struct {
	Branch string `json:"branch,omitempty"` // without refs/heads/; empty when the working tree was on none
	Commit string `json:"commit,omitempty"` // what the working tree stood on, so that a line can be found later
	Files  Files  `json:"files,omitempty"`  // what the item is about

	// Session and At are set where another session noticed it than the one that noted it, and
	// earlier: an item found in an old record.
	Session string    `json:"session,omitempty"`
	At      time.Time `json:"at,omitzero"`

	// Lines are a few lines from around it, for a reader. They are text, like the reason: a sort
	// takes them away.
	Lines string `json:"lines,omitempty"`
}

// UnmarshalJSON passes over a fact that this version does not know, also where the reader of the
// whole refuses what it does not know (a server does). A fact is no guard: without it nothing is
// done that the sender wanted to rule out, and the note is worth more than the fact.
func (o *Origin) UnmarshalJSON(data []byte) error {
	type plain Origin
	return json.Unmarshal(data, (*plain)(o))
}

// Files are paths in the repository with forward slashes, each with or without a line: "a/b.go:42".
// They are kept as one text, one to a line, so that an Item can be compared; in JSON they are a list.
type Files string

// MakeFiles joins paths. One that is empty or has a line break in it is left out.
func MakeFiles(paths []string) Files {
	var out []string
	for _, p := range paths {
		if p != "" && !strings.ContainsAny(p, "\r\n") {
			out = append(out, p)
		}
	}
	return Files(strings.Join(out, "\n"))
}

// List returns the paths.
func (f Files) List() []string {
	if f == "" {
		return nil
	}
	return strings.Split(string(f), "\n")
}

func (f Files) MarshalJSON() ([]byte, error) { return json.Marshal(f.List()) }

func (f *Files) UnmarshalJSON(data []byte) error {
	var paths []string
	if err := json.Unmarshal(data, &paths); err != nil {
		return err
	}
	*f = MakeFiles(paths)
	return nil
}

// Filter says which items Find returns: those that fit all that is set.
type Filter struct {
	Branch string    `json:"branch,omitempty"` // noticed on this branch
	Since  time.Time `json:"since,omitzero"`   // noted or sorted then or later
	After  int64     `json:"after,omitempty"`  // with a higher id, to go on where the last call stopped
	Limit  int       `json:"limit,omitempty"`  // at most so many; 0 and anything above FindMost is FindMost
}

// FindMost is how many items one Find returns at most.
const FindMost = 200

func (f Filter) limit() int {
	if f.Limit < 1 || f.Limit > FindMost {
		return FindMost
	}
	return f.Limit
}
