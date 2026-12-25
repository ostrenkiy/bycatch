package loop

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/buffer"
)

func TestAnAgentClosesWhatIsSolvedWithAProof(t *testing.T) {
	w := newWorld(t)
	w.rules.Root = t.TempDir()
	if err := os.WriteFile(filepath.Join(w.rules.Root, "export.go"), nil, 0o644); err != nil {
		t.Fatal(err)
	}
	prepared := func() int64 {
		e, err := w.agent().Note(ctx, NoteArgs{Title: "Fix the export", Why: "it loses a row"})
		if err != nil {
			t.Fatal(err)
		}
		if r, err := w.agent().Send(ctx, e.ID, SendArgs{Kind: "task", Owner: "ana", DoneWhen: "it runs", Ask: true}); err != nil || !r.Proposed {
			t.Fatalf("%+v, %v", r, err)
		}
		return e.ID
	}
	id := prepared()
	for _, proof := range []string{"", "it works now", "fixed in 123456", "it was effaced", "see missing.go", "I looked at #12"} {
		_, err := w.agent().Solved(ctx, id, proof)
		fails(t, err, api.CodeUsage, "names nothing that somebody can look at", "--proof")
	}
	_, err := w.agent().Done(ctx, id)
	fails(t, err, api.CodeRefused, "waits for a person's yes", "--proof")

	for _, proof := range []string{"fixed in 3e9716e.", "fixed in 8487924", "the check in export.go:12", "https://example.com/pull/3"} {
		r, err := w.agent().Solved(ctx, id, proof)
		if err != nil || r.Item.Outcome != buffer.Done || Proof(r.Item) != proof || r.Next == "" {
			t.Errorf("%s: %+v, %v", proof, r, err)
		}
		closed, err := w.agent().SolvedSince(ctx, w.now.Add(-time.Hour))
		if err != nil || len(closed) != 1 || closed[0].Title != "Fix the export" || Proof(closed[0]) != proof {
			t.Errorf("told of: %+v, %v", closed, err)
		}
		// Taken back, it waits for the yes as before.
		if back, err := w.agent().Undo(ctx, id); err != nil || !back.Item.Proposed() || back.Item.Owner != "ana" {
			t.Errorf("taken back: %+v, %v", back, err)
		}
	}
	if closed, _ := w.agent().SolvedSince(ctx, w.now.Add(-time.Hour)); len(closed) != 0 {
		t.Errorf("one that was taken back is told of: %+v", closed)
	}

	q, err := w.agent().Note(ctx, NoteArgs{Title: "Which price?", Why: "two are used", Kind: "question"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = w.agent().Solved(ctx, q.ID, "fixed in 3e9716e")
	fails(t, err, api.CodeRefused, "waits for a person", "--answer")
}
