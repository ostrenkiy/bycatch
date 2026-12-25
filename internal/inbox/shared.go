package inbox

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/buffer"
)

// addFor is how long a note may take to reach the server before it is kept here instead. A
// session that notes something must not wait for a server that is gone.
const addFor = 15 * time.Second

// shared is the inbox on a server as one machine uses it. It is the buffer of New, and keeps
// four things in a directory of this machine:
//
//   - waiting/: notes that did not reach the server. The next call that gets through sends
//     them first. A note has a key, so one that arrived without an answer stays one item.
//   - noted/: which sessions have noted something they were not asked about yet. The end of a
//     turn asks the server then.
//   - waits/: which items of a session wait for a person. The end of a turn asks the server then
//     too, because the answer can come from another computer (waits.go).
//   - traces/: what is remembered of a file in a working tree (Sorting.Trace). The server
//     gets a mark in place of it. On another machine the file is missing, and the item would
//     come back as lost although it is not. And a trace says which files to open: that must
//     never come from a server, where everybody with a key can write it.
type shared struct {
	buffer.Buffer // the server's
	dir           string

	mu    sync.Mutex
	tried bool  // the waiting notes were sent, or cannot be for now
	down  error // the server could not be reached when they were
}

// Dir is the directory for what one project shares over one server, inside the project's
// directory. A note that waits for a server must never go to another one.
func Dir(storeDir, server string) string {
	return filepath.Join(storeDir, "shared", short(server))
}

func short(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:8])
}

// Shared returns the inbox of a project on a server, with what this machine keeps in dir.
// Nothing is written or sent before the first call. Without a dir nothing is kept here: a
// note that cannot be sent is an error, and no entry in a file is looked for.
func Shared(line Caller, dir string) buffer.Buffer {
	return &shared{Buffer: New(line), dir: dir}
}

// WaitingError is the answer to a note that the server could not be reached for. The note is
// kept on this machine and is not lost while that is there.
type WaitingError struct {
	Cause error
}

func (e *WaitingError) Error() string {
	return "the note waits on this machine: " + e.Cause.Error()
}

func (e *WaitingError) Unwrap() error { return e.Cause }

func unavailable(err error) bool {
	var e *api.Error
	return errors.As(err, &e) && e.Code == api.CodeUnavailable
}

// errNoDir is why nothing can be kept on a machine without a data directory.
var errNoDir = errors.New("there is no data directory")

// write puts a file into the directory, whole or not at all.
func (s *shared) write(name string, data []byte) error {
	if s.dir == "" {
		return errNoDir
	}
	path := filepath.Join(s.dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".new-*") // for its owner alone
	if err != nil {
		return err
	}
	_, err = tmp.Write(data)
	// A note that waits here was confirmed, so it has to outlast a power failure.
	err = errors.Join(err, tmp.Sync(), tmp.Close())
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		os.Remove(tmp.Name())
	}
	return err
}

// waiting lists the notes that wait, oldest first.
func (s *shared) waiting() []string {
	if s.dir == "" {
		return nil
	}
	entries, err := os.ReadDir(filepath.Join(s.dir, "waiting"))
	if err != nil {
		return nil
	}
	var names []string
	for _, e := range entries { // in the order of their names, which begin with the time
		if strings.HasSuffix(e.Name(), ".json") {
			names = append(names, filepath.Join(s.dir, "waiting", e.Name()))
		}
	}
	return names
}

// Unsent is how many notes of this machine have not reached the server.
func (s *shared) Unsent() int { return len(s.waiting()) }

// deliver sends the notes that wait, once for each command. It returns an error only when
// the server cannot be reached, so that the call it stands in front of need not find that
// out a second time. A note that the server refuses stays, and the others go.
func (s *shared) deliver(ctx context.Context) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.tried {
		return s.down
	}
	s.tried = true
	for _, path := range s.waiting() {
		data, err := os.ReadFile(path)
		if err != nil {
			continue // another command has just sent it
		}
		var n buffer.Note
		if json.Unmarshal(data, &n) != nil || n.Key == "" {
			continue
		}
		_, err = s.Buffer.Add(ctx, n)
		if unavailable(err) {
			s.down = err
			return err
		}
		if err == nil {
			os.Remove(path)
		}
	}
	return nil
}

// told adds to an error that notes wait here, for a caller who may not know.
func (s *shared) told(err error) error {
	var e *api.Error
	if n := s.Unsent(); n > 0 && errors.As(err, &e) && e.Code == api.CodeUnavailable {
		more := *e
		notes := "1 note waits"
		if n > 1 {
			notes = fmt.Sprintf("%d notes wait", n)
		}
		more.Message += "; " + notes + " on this machine until then"
		return &more
	}
	return err
}

// run runs a call after the waiting notes.
func run[T any](s *shared, ctx context.Context, call func() (T, error)) (T, error) {
	var none T
	if err := s.deliver(ctx); err != nil {
		return none, s.told(err)
	}
	out, err := call()
	if err != nil {
		return none, s.told(err)
	}
	return out, nil
}

// ---------------------------------------------------------------------------------------
// The mark of a session that has something to be asked about
// ---------------------------------------------------------------------------------------

func (s *shared) markPath(session string) string {
	return filepath.Join(s.dir, "noted", short(session))
}

func (s *shared) mark(session string) error { return s.write("noted/"+short(session), nil) }

// unmark takes the mark away and reports whether it was there: of several hooks one gets it.
func (s *shared) unmark(session string) bool {
	return s.dir != "" && os.Remove(s.markPath(session)) == nil
}

// ---------------------------------------------------------------------------------------
// buffer.Buffer
// ---------------------------------------------------------------------------------------

// Add implements buffer.Buffer. A note that cannot reach the server is kept here, and the
// answer is a *WaitingError.
func (s *shared) Add(ctx context.Context, n buffer.Note) (buffer.Item, error) {
	if n.Key == "" {
		n.Key = rand.Text()
	}
	// Before the note goes out: a mark too many costs one question to the server, and one
	// too few a question to the session.
	_, had := os.Stat(s.markPath(n.Session))
	marked := s.mark(n.Session)
	try, cancel := context.WithTimeout(ctx, addFor)
	defer cancel()
	err := s.deliver(try)
	if err == nil {
		var it buffer.Item
		if it, err = s.Buffer.Add(try, n); err == nil {
			return it, nil
		}
	}
	if !unavailable(err) {
		if had != nil {
			s.unmark(n.Session) // nothing was noted, so there is nothing to ask about
		}
		return buffer.Item{}, err
	}
	kept := marked
	if kept == nil {
		kept = s.keep(n)
	}
	if kept != nil {
		e := *api.AsError(err)
		e.Message += fmt.Sprintf("; the note could not be kept on this machine either (%v), so it is not noted", reason(kept))
		return buffer.Item{}, &e
	}
	return buffer.Item{}, &WaitingError{Cause: err}
}

// reason is a file error without the path in it.
func reason(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}

func (s *shared) List(ctx context.Context) ([]buffer.Item, error) {
	return run(s, ctx, func() ([]buffer.Item, error) { return s.Buffer.List(ctx) })
}

func (s *shared) Find(ctx context.Context, f buffer.Filter) ([]buffer.Item, error) {
	return run(s, ctx, func() ([]buffer.Item, error) { return s.Buffer.Find(ctx, f) })
}

func (s *shared) Get(ctx context.Context, id int64) (buffer.Item, error) {
	return run(s, ctx, func() (buffer.Item, error) { return s.Buffer.Get(ctx, id) })
}

func (s *shared) Update(ctx context.Context, id int64, ch buffer.Change) (buffer.Item, error) {
	it, err := run(s, ctx, func() (buffer.Item, error) { return s.Buffer.Update(ctx, id, ch) })
	if err == nil {
		if ch.Unask {
			s.mark(it.Session)
		}
		s.follow(it)
	}
	return it, err
}

func (s *shared) Sort(ctx context.Context, id int64, so buffer.Sorting) (buffer.Item, error) {
	so.Trace = s.lay(id, so.Trace)
	it, err := run(s, ctx, func() (buffer.Item, error) { return s.Buffer.Sort(ctx, id, so) })
	if err == nil {
		s.follow(it)
	}
	return it, err
}

// Restore implements buffer.Buffer. An item that comes back can wait for a person again.
func (s *shared) Restore(ctx context.Context, copy int64, back string) (buffer.Item, error) {
	it, err := s.Buffer.Restore(ctx, copy, back)
	if err == nil {
		s.follow(it)
	}
	return it, err
}

func (s *shared) Put(ctx context.Context, items []buffer.Whole) (now []buffer.Item, added int, err error) {
	now, err = run(s, ctx, func() (now []buffer.Item, err error) {
		now, added, err = s.Buffer.Put(ctx, items)
		return now, err
	})
	return now, added, err
}

func (s *shared) Kept(ctx context.Context) ([]buffer.Kept, error) {
	copies, err := run(s, ctx, func() ([]buffer.Kept, error) { return s.Buffer.Kept(ctx) })
	for i := range copies {
		copies[i].Trace = s.pick(copies[i].Item.ID, copies[i].Trace)
	}
	return copies, err
}

// Ask implements buffer.Buffer. It asks the server only when the session has noted something
// on this machine since it was asked last, or has something that waits for a person: this runs at
// the end of every turn.
func (s *shared) Ask(ctx context.Context, session string, min int, at time.Time) ([]buffer.Item, error) {
	if !s.unmark(session) && s.dir != "" { // without a place for marks nobody knows
		if id, due := s.followed(session); due {
			return s.look(ctx, session, id, min, at)
		}
		return nil, nil
	}
	items, err := run(s, ctx, func() ([]buffer.Item, error) { return s.Buffer.Ask(ctx, session, min, at) })
	if err != nil || (len(items) == 0 && min > 1) {
		s.mark(session)
	}
	for _, it := range items {
		s.follow(it)
	}
	return items, err
}

// ---------------------------------------------------------------------------------------
// Traces of this machine
// ---------------------------------------------------------------------------------------

// traceFor is how long a trace is kept: longer than any copy that it belongs to.
const traceFor = 60 * 24 * time.Hour

// kept is a trace as it lies here. A mark that somebody puts on another item finds nothing.
type kept struct {
	Item  int64  `json:"item"`
	Trace string `json:"trace"`
}

// lay keeps the trace of an item here and returns the mark for it. Without a place to keep it
// the item has none, and then nobody can tell what becomes of its entry.
func (s *shared) lay(item int64, trace string) string {
	if trace == "" || s.dir == "" {
		return ""
	}
	s.sweep()
	data, err := json.Marshal(kept{item, trace})
	if err != nil {
		return ""
	}
	mark := rand.Text()
	if s.write("traces/"+mark, data) != nil {
		return ""
	}
	return mark
}

// pick returns the trace that belongs to a mark of this machine, and nothing for any other
// text. A mark is letters and digits only, so it names no file but one of ours.
func (s *shared) pick(item int64, mark string) string {
	if s.dir == "" || len(mark) != len(rand.Text()) || strings.Trim(mark, "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567") != "" {
		return ""
	}
	data, err := os.ReadFile(filepath.Join(s.dir, "traces", mark))
	var k kept
	if err != nil || json.Unmarshal(data, &k) != nil || k.Item != item {
		return ""
	}
	return k.Trace
}

// sweep deletes the traces of copies that are long gone.
func (s *shared) sweep() {
	entries, err := os.ReadDir(filepath.Join(s.dir, "traces"))
	if err != nil {
		return
	}
	for _, e := range entries {
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > traceFor {
			os.Remove(filepath.Join(s.dir, "traces", e.Name()))
		}
	}
}
