package seed

// The data each kind of event stores, field for field as internal/core writes it
// (core/event.go). The core reads these back to apply its rules: whose claim a release
// ended, whether a claim was a completion check, what a merge moved. A seeded store has
// to carry the same JSON, so the shapes are repeated here; the core cannot be imported,
// because its own tests fill stores with this package. A test in core decodes every
// seeded event strictly into the core's types and encodes it back, and fails when a
// single byte differs, so the two sets cannot drift apart unnoticed.

type addData struct {
	Parent    int64   `json:"parent,omitempty"`
	For       string  `json:"for,omitempty"`
	While     int64   `json:"while,omitempty"`
	Blocks    []int64 `json:"blocks,omitempty"`
	BlockedBy []int64 `json:"blocked_by,omitempty"`
	Related   []int64 `json:"related,omitempty"`
	Similar   []int64 `json:"similar,omitempty"`
}

type addDupData struct {
	Title    string   `json:"title"`
	Why      string   `json:"why,omitempty"`
	For      string   `json:"for,omitempty"`
	Alias    bool     `json:"alias,omitempty"`
	Keywords []string `json:"keywords,omitempty"`
}

type claimData struct {
	TTL     int64  `json:"ttl"`
	Check   string `json:"check,omitempty"`
	Next    bool   `json:"next,omitempty"`
	Resumed bool   `json:"resumed,omitempty"`
}

// releaseData is the data of release, expire, park and split.
type releaseData struct {
	Reason   string `json:"reason,omitempty"`
	Holder   string `json:"holder"`
	Actor    string `json:"holder_actor,omitempty"`
	TTL      int64  `json:"ttl,omitempty"`
	Check    string `json:"check,omitempty"`
	Note     int64  `json:"note,omitempty"`
	For      string `json:"for,omitempty"`
	Hook     string `json:"hook,omitempty"`
	Handoff  bool   `json:"handoff,omitempty"`
	Because  string `json:"because,omitempty"`
	Reopened int64  `json:"reopened,omitempty"`
	Child    int64  `json:"child,omitempty"`
	Question int64  `json:"question,omitempty"`
	Claimed  int64  `json:"claimed_at,omitempty"`
}

type doneData struct {
	Outcome  string `json:"outcome"`
	Evidence string `json:"evidence"`
	Direct   bool   `json:"direct,omitempty"`
	Check    string `json:"check,omitempty"`
}

type reopenData struct {
	Because  string `json:"because,omitempty"`
	Cascade  bool   `json:"cascade,omitempty"`
	From     int64  `json:"from,omitempty"`
	Outcome  string `json:"outcome,omitempty"`
	Evidence string `json:"evidence,omitempty"`
	ClosedBy string `json:"closed_by,omitempty"`
	ClosedAt int64  `json:"closed_at,omitempty"`
	Note     int64  `json:"note,omitempty"`
}

// cancelData is the data of cancel and merge.
type cancelData struct {
	Reason    string  `json:"reason,omitempty"`
	For       string  `json:"for,omitempty"`
	Confirmed int64   `json:"confirmed,omitempty"`
	Status    string  `json:"status"`
	Holder    string  `json:"holder,omitempty"`
	Into      int64   `json:"into,omitempty"`
	Alias     string  `json:"alias,omitempty"`
	Moved     []int64 `json:"moved,omitempty"`
	Left      []int64 `json:"left,omitempty"`
	Note      int64   `json:"note,omitempty"`
}

type noteData struct {
	Kind string `json:"kind"`
	Auto bool   `json:"auto,omitempty"`
}

type lessonData struct {
	Lesson     int64  `json:"lesson"`
	Kind       string `json:"kind,omitempty"`
	Supersedes int64  `json:"supersedes,omitempty"`
	By         int64  `json:"superseded_by,omitempty"`
}

type updateData struct {
	Changed         []string            `json:"changed"`
	Was             map[string]any      `json:"was,omitempty"`
	Added           map[string][]string `json:"added,omitempty"`
	Removed         map[string][]string `json:"removed,omitempty"`
	CriteriaAdded   []int               `json:"criteria_added,omitempty"`
	CriteriaDropped []int               `json:"criteria_dropped,omitempty"`
	Released        bool                `json:"released,omitempty"`
}

type askData struct {
	Kind   string `json:"kind"`
	Parked bool   `json:"parked,omitempty"`
}

type answerData struct {
	For    string `json:"for,omitempty"`
	Source string `json:"source,omitempty"`
}

type retryCapData struct {
	Count    int `json:"count"`
	Released int `json:"released,omitempty"`
	Expired  int `json:"expired,omitempty"`
	Reopened int `json:"reopened,omitempty"`
	Failed   int `json:"check_failed,omitempty"`
}

// breakdown names the counts as the core does: "released 2, reopened 1".
func (d retryCapData) breakdown() string {
	out := ""
	for _, p := range []struct {
		n    int
		word string
	}{{d.Released, "released"}, {d.Expired, "expired"}, {d.Reopened, "reopened"}, {d.Failed, "check failed"}} {
		if p.n > 0 {
			if out != "" {
				out += ", "
			}
			out += p.word + " " + itoa(int64(p.n))
		}
	}
	return out
}
