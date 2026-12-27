package loop

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
)

// What waits for a person's yes is sometimes solved before they get to it, and asking them then
// wastes their time. So an agent may close such an item, if it says what shows that it is solved.
// The person hears of it and can take it back. A question is another thing: that somebody found an
// answer does not mean that the person would have given it.
// docs/decisions/2026-12-25-an-agent-may-close-what-is-solved.md

// solved begins the pointer of an item that was closed with a proof.
const solved = "solved: "

// SolvedBy is how an item is sorted that was closed with a proof.
func SolvedBy(proof string) (outcome, pointer string) { return buffer.Done, solved + proof }

// maxProof is how long a proof can be.
const maxProof = 300

// aCommit looks like the id of a commit. Some short ones are digits only: in a trial one of 36 was.
var aCommit = regexp.MustCompile(`^[0-9a-f]{7,40}$`)

// Solved closes an item that is solved already. proof names a commit, a file of the repository or a
// web address, so that somebody can look.
func (l *Loop) Solved(ctx context.Context, id int64, proof string) (Result, error) {
	proof, bad := oneLine("proof", proof, maxProof)
	if bad != nil {
		return Result{}, bad
	}
	it, err := l.get(ctx, id)
	if err != nil {
		return Result{}, err
	}
	if !it.Open() {
		return l.gone(it, buffer.Done)
	}
	if !it.Proposed() {
		if err := l.guard(it, guardLeaves); err != nil {
			return Result{}, err
		}
	}
	if !l.canBeLookedAt(proof) {
		return Result{}, api.Errorf(api.CodeUsage, "the proof names nothing that somebody can look at").
			Hint("name the commit, a file of the repository or a web address: %s", brand.Cmd("sort", "--done", it.Ref, "--proof", `"fixed in COMMIT"`))
	}
	sorted, err := l.Buffer.Sort(ctx, id, buffer.Sorting{Outcome: buffer.Done, Pointer: solved + proof, At: l.Now, Keep: l.keepUntil(), Holder: l.ownHold()})
	var before *buffer.SortedError
	if errors.As(err, &before) {
		return l.gone(before.Item, buffer.Done)
	}
	if err != nil {
		return Result{}, l.changedSince(err)
	}
	res := Result{Item: sorted}
	if it.Proposed() && !l.person() {
		res.Next = "it waited for a person's yes, so your last message has to name it, by this title and not only as a number of notes: Closed as solved: \"" + it.Title + "\" (" + proof + "). " + brand.Cmd("sort", it.Ref, "--undo") + " brings it back"
	}
	return res, nil
}

// canBeLookedAt reports whether a proof names a web address, a file that is there or what looks like
// a commit. Whether it proves anything, only a reader can tell.
func (l *Loop) canBeLookedAt(proof string) bool {
	return slices.ContainsFunc(strings.Fields(proof), func(word string) bool {
		word = strings.Trim(word, "()[]<>,;.\"'`")
		if strings.HasPrefix(word, "https://") || strings.HasPrefix(word, "http://") {
			return true
		}
		if aCommit.MatchString(word) && strings.ContainsAny(word, "0123456789") {
			return true
		}
		file, ok := l.repositoryFile(word)
		if !ok {
			return false
		}
		info, err := os.Stat(filepath.Join(l.Rules.Root, filepath.FromSlash(file)))
		return err == nil && info.Mode()&fs.ModeType == 0
	})
}

// SolvedSince returns the items that were closed with a proof since then and can be brought back,
// although a person was to be asked, the latest first. Proof says what the proof of one was.
func (l *Loop) SolvedSince(ctx context.Context, since time.Time) ([]buffer.Item, error) {
	copies, err := l.Buffer.Kept(ctx)
	if err != nil {
		return nil, err
	}
	out := []buffer.Item{}
	slices.SortStableFunc(copies, func(a, b buffer.Kept) int { return b.Item.SortedAt.Compare(a.Item.SortedAt) })
	for _, k := range copies {
		if Proof(k.Item) != "" && k.Item.Prepared && k.Back == "" && l.Now.Before(k.Until) && !k.Item.SortedAt.Before(since) {
			out = append(out, k.Item)
		}
	}
	return out, nil
}

// Proof is what an item was closed with, or empty.
func Proof(it buffer.Item) string {
	proof, ok := strings.CutPrefix(it.Pointer, solved)
	if !ok || it.Outcome != buffer.Done {
		return ""
	}
	return proof
}
