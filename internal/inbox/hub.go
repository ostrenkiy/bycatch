package inbox

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
	"github.com/ostrenkiy/bycatch/internal/loop"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// maxHold is the longest reservation. A holder that died blocks its item that long.
const maxHold = time.Hour

// Hub answers the operations from the inboxes of one data directory: for each project the
// file that Bycatch uses on that machine itself. It is safe for concurrent use.
type Hub struct {
	dataDir string

	mu     sync.Mutex
	open   map[string]buffer.Buffer
	closed bool
}

// NewHub returns a Hub. An inbox is opened on its first use, and created by its first note.
func NewHub(dataDir string) *Hub {
	return &Hub{dataDir: dataDir, open: map[string]buffer.Buffer{}}
}

// operation runs one decoded call on a buffer.
type operation func(ctx context.Context, b buffer.Buffer) (Reply, error)

// operations reads the arguments of each operation, refuses what is out of bounds, and says
// what to do.
var operations = map[string]func(args json.RawMessage) (operation, error){
	opAdd: on(func(ctx context.Context, b buffer.Buffer, a *addArgs) (Reply, error) {
		a.Note.By = keyName(ctx) // whatever the sender says
		return one(b.Add(ctx, a.Note))
	}, func(a *addArgs) error {
		n := a.Note
		return first(line("title", n.Title, loop.MaxTitle), text("why", n.Why), line("kind", n.Kind, maxKind), text("done_when", n.DoneWhen),
			line("key", n.Key, maxName), line("actor", n.Actor, maxName), line("session", n.Session, maxName),
			moment("at", n.At), origin(n.Origin), line("former", n.Former, maxName), within("sealed", n.Sealed, maxSealed))
	}),
	opList: on(func(ctx context.Context, b buffer.Buffer, _ *noArgs) (Reply, error) {
		items, err := b.List(ctx)
		return Reply{Items: items}, err
	}, nil),
	opFind: on(func(ctx context.Context, b buffer.Buffer, a *findArgs) (Reply, error) {
		items, err := b.Find(ctx, a.Filter)
		return Reply{Items: items}, err
	}, func(a *findArgs) error {
		return first(line("branch", a.Filter.Branch, maxPlace), ifSet("since", a.Filter.Since))
	}),
	opGet: on(func(ctx context.Context, b buffer.Buffer, a *idArgs) (Reply, error) {
		return one(b.Get(ctx, a.ID))
	}, nil),
	opUpdate: on(func(ctx context.Context, b buffer.Buffer, a *updateArgs) (Reply, error) {
		a.Change.AnswerBy = keyName(ctx)
		return one(b.Update(ctx, a.ID, a.Change))
	}, func(a *updateArgs) error {
		or := func(s *string) string {
			if s == nil {
				return ""
			}
			return *s
		}
		ch := a.Change
		return first(line("kind", or(ch.Kind), maxKind), line("owner", or(ch.Owner), maxName), line("to", or(ch.To), maxPlace),
			line("part_of", or(ch.PartOf), maxPlace), line("approved", or(ch.Approved), maxName),
			text("done_when", or(ch.DoneWhen)), text("answer", or(ch.Answer)), text("failure", or(ch.Failure)), text("again", ch.Again),
			ifSet("again_at", ch.AgainAt), ifSet("failed_at", ch.FailedAt), night(ch.Night))
	}),
	opReserve: on(func(ctx context.Context, b buffer.Buffer, a *reserveArgs) (Reply, error) {
		return one(b.Reserve(ctx, a.ID, a.Holder, time.Duration(a.ForMS)*time.Millisecond))
	}, func(a *reserveArgs) error {
		// Before it is multiplied: a number far below zero would come out far above.
		if a.ForMS < 1 || a.ForMS > maxHold.Milliseconds() {
			return api.Errorf(api.CodeUsage, "an item is reserved for a millisecond at least and an hour at most").
				Hint("reserve it again before the hour is over")
		}
		return line("holder", a.Holder, maxName)
	}),
	opRelease: on(func(ctx context.Context, b buffer.Buffer, a *releaseArgs) (Reply, error) {
		return Reply{}, b.Release(ctx, a.ID, a.Holder)
	}, nil),
	opSort: on(func(ctx context.Context, b buffer.Buffer, a *sortArgs) (Reply, error) {
		return one(b.Sort(ctx, a.ID, a.Sorting))
	}, func(a *sortArgs) error {
		return first(line("pointer", a.Sorting.Pointer, maxPlace), line("trace", a.Sorting.Trace, maxText),
			moment("at", a.Sorting.At), ifSet("keep", a.Sorting.Keep))
	}),
	opKept: on(func(ctx context.Context, b buffer.Buffer, _ *noArgs) (Reply, error) {
		copies, err := b.Kept(ctx)
		return Reply{Kept: copies}, err
	}, nil),
	opMissed: on(func(ctx context.Context, b buffer.Buffer, a *missedArgs) (Reply, error) {
		return Reply{}, b.Missed(ctx, a.Copy, a.At)
	}, func(a *missedArgs) error { return ifSet("at", a.At) }),
	opRestore: on(func(ctx context.Context, b buffer.Buffer, a *restoreArgs) (Reply, error) {
		return one(b.Restore(ctx, a.Copy, a.Back))
	}, func(a *restoreArgs) error { return text("back", a.Back) }),
	opErase: on(func(ctx context.Context, b buffer.Buffer, a *eraseArgs) (Reply, error) {
		return Reply{}, b.Erase(ctx, a.Copy)
	}, nil),
	opAsk: on(func(ctx context.Context, b buffer.Buffer, a *askArgs) (Reply, error) {
		items, err := b.Ask(ctx, a.Session, a.Min, a.At)
		return Reply{Items: items}, err
	}, func(a *askArgs) error { return moment("at", a.At) }),
	opEndSession: on(func(ctx context.Context, b buffer.Buffer, a *endArgs) (Reply, error) {
		e, err := b.EndSession(ctx, a.End)
		return Reply{End: &e}, err
	}, func(a *endArgs) error {
		return first(line("session", a.End.Session, maxName), line("actor", a.End.Actor, maxName), text("reason", a.End.Reason),
			moment("ended_at", a.End.At))
	}),
	opEnds: on(func(ctx context.Context, b buffer.Buffer, _ *noArgs) (Reply, error) {
		ends, err := b.Ends(ctx)
		return Reply{Ends: ends}, err
	}, nil),
	opPut: on(func(ctx context.Context, b buffer.Buffer, a *putArgs) (Reply, error) {
		for i := range a.Items {
			a.Items[i] = brought(a.Items[i], keyName(ctx))
		}
		added, err := b.Put(ctx, a.Items)
		if errors.Is(err, buffer.ErrWhole) {
			return Reply{}, api.Errorf(api.CodeUsage, "%v", err)
		}
		return Reply{Added: added}, err
	}, func(a *putArgs) error {
		if len(a.Items) > maxPut {
			return api.Errorf(api.CodeUsage, "one request brings at most %d notes", maxPut).Hint("send the others in further requests")
		}
		seen := map[string]bool{}
		for _, w := range a.Items {
			if seen[w.Item.Key] {
				return api.Errorf(api.CodeUsage, "a note is in the request twice")
			}
			seen[w.Item.Key] = true
			if err := whole(w); err != nil {
				e := *api.AsError(err)
				e.Message = "a note that is moved (" + strings.Join(strings.Fields(cut(w.Item.Ref, 20)), " ") + "): " + e.Message
				return &e
			}
		}
		return nil
	}),
}

// brought says by whose key an item came here. The names it had elsewhere are what the sender
// says, and they stay, marked as such, whether the key has a name or not.
func brought(w buffer.Whole, key string) buffer.Whole {
	own := key
	if key == "" {
		key = "a key without a name"
	}
	via := func(name string) string {
		if name == "" || name == own {
			return own
		}
		return cut(name, maxName-len(key)-len(" via ")) + " via " + key
	}
	it := &w.Item
	it.By = via(it.By)
	if it.AnswerBy != "" || it.Answer != "" || it.Approved != "" || w.Copy != nil && w.Copy.Item.Answer != "" {
		it.AnswerBy = via(it.AnswerBy)
	}
	return w
}

func cut(s string, limit int) string {
	if r := []rune(s); len(r) > limit {
		return string(r[:max(limit, 0)])
	}
	return s
}

// whole checks an item that comes from another inbox.
func whole(w buffer.Whole) error {
	check := func(it buffer.Item) error {
		return first(line("title", it.Title, loop.MaxTitle), text("why", it.Why), line("kind", it.Kind, maxKind), line("owner", it.Owner, maxName),
			text("done_when", it.DoneWhen), line("to", it.To, maxPlace), line("part_of", it.PartOf, maxPlace), line("approved", it.Approved, maxName),
			text("answer", it.Answer), line("actor", it.Actor, maxName), line("session", it.Session, maxName), moment("noted_at", it.NotedAt),
			ifSet("asked_at", it.AskedAt), text("failure", it.Failure), ifSet("failed_at", it.FailedAt), line("pointer", it.Pointer, maxPlace),
			ifSet("sorted_at", it.SortedAt), line("by", it.By, maxName), line("answer_by", it.AnswerBy, maxName), ifSet("answered_at", it.AnsweredAt),
			origin(it.Origin), night(&it.Night), line("key", it.Key, maxName), line("former", it.Former, maxName), line("id", it.Ref, maxName),
			within("sealed", it.Sealed, maxSealed))
	}
	if err := check(w.Item); err != nil || w.Copy == nil {
		return err
	}
	return first(check(w.Copy.Item), ifSet("until", w.Copy.Until), ifSet("missed", w.Copy.Missed), text("back", w.Copy.Back))
}

func one(it buffer.Item, err error) (Reply, error) { return Reply{Item: &it}, err }

// on is one line of the table above: how to run an operation, and what to check first.
func on[A any](run func(context.Context, buffer.Buffer, *A) (Reply, error), check func(*A) error) func(json.RawMessage) (operation, error) {
	return func(raw json.RawMessage) (operation, error) {
		a := new(A)
		dec := json.NewDecoder(bytes.NewReader(raw))
		dec.DisallowUnknownFields()
		if err := dec.Decode(a); err != nil {
			return nil, api.Errorf(api.CodeUsage, "the arguments are not usable: %v", err).
				Hint("the caller may be newer than the server: compare %s on both", brand.Cmd("version"))
		}
		if check != nil {
			if err := check(a); err != nil {
				return nil, err
			}
		}
		return func(ctx context.Context, b buffer.Buffer) (Reply, error) { return run(ctx, b, a) }, nil
	}
}

// The bounds on a text. The loop holds an item to tighter ones before it is sent (package
// loop); these keep whoever has a key from filling every brief, or the disk, with one call.
const (
	maxText  = loop.MaxWhy
	maxName  = 200
	maxKind  = 60   // a kind is a word of the rules file
	maxPlace = 1000 // a path or an address

	maxFiles  = 20
	maxPut    = 200   // notes in one request
	maxSealed = 32000 // everything about a note, locked and written in letters
)

func text(name, s string) error { return within(name, s, maxText) }

// origin checks where a note came from.
func origin(o buffer.Origin) error {
	files := o.Files.List()
	if len(files) > maxFiles {
		return api.Errorf(api.CodeUsage, "origin has more than %d files", maxFiles).Hint("name those that the note is about")
	}
	for _, f := range files {
		if err := line("files", f, maxPlace); err != nil {
			return err
		}
	}
	return first(line("branch", o.Branch, maxPlace), line("commit", o.Commit, maxName), line("session", o.Session, maxName),
		ifSet("origin.at", o.At), text("lines", o.Lines))
}

// night checks what is said about the night shift.
func night(n *buffer.Night) error {
	if n == nil {
		return nil
	}
	if !buffer.ValidNight(n.State) {
		return api.Errorf(api.CodeUsage, "%v", buffer.ErrNight).Hint("the caller may be newer than the server")
	}
	return first(line("night.by", n.By, maxName), text("night.note", n.Note), ifSet("night.at", n.At))
}

func within(name, s string, max int) error {
	if utf8.RuneCountInString(s) > max {
		return api.Errorf(api.CodeUsage, "%s is longer than %d characters", name, max).Hint("shorten it: a document belongs in a file")
	}
	return nil
}

func line(name, s string, max int) error {
	switch {
	case utf8.RuneCountInString(s) > max:
		return api.Errorf(api.CodeUsage, "%s is longer than %d characters", name, max).Hint("shorten it")
	case strings.ContainsAny(s, "\r\n"):
		return api.Errorf(api.CodeUsage, "%s has to be one line", name).Hint("put the rest into the reason")
	}
	return nil
}

// moment bounds a time. JSON takes years up to 9999 in any zone, and the same moment can lie
// in the year 10000 in UTC, which JSON does not write: once stored, it would break every list
// that has it.
func moment(name string, t time.Time) error {
	if y := t.UTC().Year(); y < 1970 || y > 9998 {
		return api.Errorf(api.CodeUsage, "%s is missing or no time that can be kept", name).
			Hint("send it as 2026-12-24T09:00:00Z")
	}
	return nil
}

// ifSet is moment for a time that may be left out.
func ifSet(name string, t time.Time) error {
	if t.IsZero() {
		return nil
	}
	return moment(name, t)
}

func first(errs ...error) error {
	for _, err := range errs {
		if err != nil {
			return err
		}
	}
	return nil
}

type keyOf struct{}

// WithKey says in a context whose key a request came with. Only the server that checked the
// key may say it.
func WithKey(ctx context.Context, name string) context.Context {
	return context.WithValue(ctx, keyOf{}, name)
}

func keyName(ctx context.Context) string {
	name, _ := ctx.Value(keyOf{}).(string)
	return name
}

// Is reports whether op is an operation of the inbox.
func Is(op string) bool { return operations[op] != nil }

// Has is Is, for a server that is handed a Hub.
func (h *Hub) Has(op string) bool { return Is(op) }

// Dispatch runs one operation on the inbox of a project. What the caller says of
// itself (api.Meta) is not looked at. Whose key it was comes in the context (WithKey), and
// whether that key opens the project was checked before.
func (h *Hub) Dispatch(ctx context.Context, name, op string, _ api.Meta, args json.RawMessage) (json.RawMessage, error) {
	read := operations[op]
	if read == nil {
		return nil, api.Errorf(api.CodeUsage, "the inbox has no operation %q", op).
			Hint("the caller may be newer than the server: compare %s on both", brand.Cmd("version"))
	}
	run, err := read(args)
	if err != nil {
		return nil, err
	}
	b, done, err := h.buffer(name, Adds(op))
	if err != nil {
		return nil, err
	}
	defer done()
	p, err := run(ctx, b)
	if err != nil {
		if p, err = asProblem(err); err != nil {
			e := api.AsError(err)
			if len(e.Hints) == 0 {
				e.Hint("run the command again; if it fails again, tell whoever runs the server")
			}
			return nil, e
		}
	}
	return json.Marshal(p)
}

// buffer returns the inbox of a project and what to do when the call is over. An inbox that
// exists stays open for the next call. One that does not is not remembered, so that asking
// for names that nobody uses leaves nothing behind.
func (h *Hub) buffer(name string, create bool) (buffer.Buffer, func(), error) {
	if !project.ValidName(name) {
		return nil, nil, api.Errorf(api.CodeUsage, "%q cannot name a project", name).
			Hint("use 1 to 64 of a-z, 0-9, dot, dash and underscore, starting with a letter or digit")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return nil, nil, api.Errorf(api.CodeUnavailable, "the server is stopping").Hint("try again when it is back")
	}
	if b := h.open[name]; b != nil {
		return b, func() {}, nil
	}
	path := buffer.Path(project.StoreDir(h.dataDir, name))
	b := buffer.Open(path)
	if !create {
		if _, err := os.Stat(path); errors.Is(err, fs.ErrNotExist) {
			return b, func() { b.Close() }, nil
		}
	}
	h.open[name] = b
	return b, func() {}, nil
}

// Close closes every inbox. Calls that come later are refused.
func (h *Hub) Close() error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = true
	var errs []error
	for _, b := range h.open {
		errs = append(errs, b.Close())
	}
	h.open = nil
	return errors.Join(errs...)
}
