package inbox

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/buffer"
)

// A repository that nobody has let into an inbox yet may still note something: the session that
// does so is about to end, and its note would be lost. The note then waits on this machine, in a
// place of that repository alone, and goes in once a person has said yes.

// HeldDir is where the notes of one repository wait, inside the project's directory. root is
// the repository as the record of attached ones names it.
func HeldDir(storeDir, root string) string { return filepath.Join(storeDir, "held", short(root)) }

// HeldError is the answer to a note that is kept until the repository is let in.
type HeldError struct {
	Cause error // why it is not in
	Held  int   // how many notes of the repository wait now, this one included
}

func (e *HeldError) Error() string {
	return "the note waits on this machine: " + e.Cause.Error()
}

func (e *HeldError) Unwrap() error { return e.Cause }

// held is the inbox of such a repository: it takes notes, and every other call is refused.
type held struct {
	buffer.Buffer
	notes shared
	why   error
}

// refusal is a line that answers every call with one error.
type refusal struct{ err error }

func (r refusal) Call(context.Context, string, any, any) error { return r.err }
func (r refusal) Close() error                                 { return nil }

// Held returns an inbox that keeps notes in dir and gives nothing back.
func Held(dir string, why error) buffer.Buffer {
	return &held{Buffer: New(refusal{why}), notes: shared{dir: dir}, why: why}
}

// maxHeld is how many notes wait for one repository: a foreign one is not to fill the disk.
const maxHeld = 1000

func (h *held) Add(_ context.Context, n buffer.Note) (buffer.Item, error) {
	before := h.notes.Unsent()
	if before >= maxHeld {
		e := *api.AsError(h.why)
		e.Message += fmt.Sprintf("; %d notes wait already, so this one is not kept", before)
		return buffer.Item{}, &e
	}
	if n.Key == "" {
		n.Key = rand.Text()
	}
	if err := h.notes.keep(n); err != nil {
		e := *api.AsError(h.why)
		e.Message += fmt.Sprintf("; the note could not be kept on this machine either (%v), so it is not noted", reason(err))
		return buffer.Item{}, &e
	}
	return buffer.Item{}, &HeldError{Cause: h.why, Held: before + 1}
}

// HeldNotes is how many notes wait in a directory that HeldDir named.
func HeldNotes(dir string) int { return (&shared{dir: dir}).Unsent() }

// Release puts the notes that waited in dir into the inbox, oldest first, and returns how many
// that were. One that waits for a server from now on counts: it is the inbox's to send. The
// first that cannot go in stops it, and the rest stays.
func Release(ctx context.Context, dir string, to buffer.Buffer) (n int, err error) {
	from := &shared{dir: dir}
	for _, path := range from.waiting() {
		data, err := os.ReadFile(path)
		if err != nil {
			continue
		}
		var note buffer.Note
		if json.Unmarshal(data, &note) != nil {
			continue
		}
		var waits *WaitingError
		if _, err := to.Add(ctx, note); err != nil && !errors.As(err, &waits) {
			return n, err
		}
		if err := os.Remove(path); err != nil {
			return n, err
		}
		n++
	}
	if len(from.waiting()) == 0 && dir != "" {
		os.Remove(filepath.Join(dir, "waiting"))
		os.Remove(dir)
	}
	return n, nil
}

// keep writes a note to the ones that wait.
func (s *shared) keep(n buffer.Note) error {
	data, err := json.Marshal(n)
	if err != nil {
		return err
	}
	return s.write(fmt.Sprintf("waiting/%019d-%s.json", time.Now().UnixNano(), short(n.Key)), data)
}
