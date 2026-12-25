package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/buffer"
)

// Caller is a line to one project on a server. *client.HTTP is one.
type Caller interface {
	Call(ctx context.Context, op string, args, result any) error
	Close() error
}

// remote is the buffer on the other end of a line.
type remote struct{ line Caller }

// New returns the inbox of a project on a server. Nothing is sent before the first call. An
// error that is none of the contract's is an *api.Error, as from any other operation.
func New(line Caller) buffer.Buffer { return &remote{line: line} }

// call runs one operation and turns a problem in the reply back into its error.
func (r *remote) call(ctx context.Context, op string, args any) (Reply, error) {
	var p Reply
	if err := r.line.Call(ctx, op, args, &p); err != nil {
		if e := api.AsError(err); e.Code == api.CodeUsage && strings.Contains(e.Message, "has no operation") {
			// Every server says this of what it does not know.
			return Reply{}, api.Errorf(api.CodeConflict, "the server is too old for the inbox of leftovers, and nothing was done").
				Hint("whoever runs the server has to update %s there", brand.Title)
		}
		return Reply{}, err
	}
	// The number of an item is not sent beside the id it is printed with.
	items := []*buffer.Item{}
	if p.Item != nil {
		items = append(items, p.Item)
	}
	for i := range p.Items {
		items = append(items, &p.Items[i])
	}
	for i := range p.Kept {
		items = append(items, &p.Kept[i].Item)
	}
	for _, it := range items {
		id, err := buffer.ParseRef(it.Ref)
		if err != nil {
			return Reply{}, strange(op)
		}
		it.ID = id
	}
	switch {
	case p.Problem == "":
		return p, nil
	case p.Problem == problemSorted && p.Item != nil:
		return Reply{}, &buffer.SortedError{Item: *p.Item}
	case p.Problem == problemReserved && p.Item != nil:
		return Reply{}, &buffer.ReservedError{Item: *p.Item, Until: p.Until}
	case problems[p.Problem] != nil:
		return Reply{}, problems[p.Problem]
	}
	return Reply{}, strange(op)
}

// strange is the error for a reply that no version of the server this was built with gives.
func strange(op string) error {
	return api.Errorf(api.CodeInternal, "the reply of the server to %s cannot be read", op).
		Hint("the two ends may be different versions: compare %s on both", brand.Cmd("version"))
}

// again is call for an operation that can be repeated: should the answer be lost, nobody
// knows whether the server did it, so it is asked once more.
func (r *remote) again(ctx context.Context, op string, args any) (p Reply, repeated bool, err error) {
	p, err = r.call(ctx, op, args)
	var e *api.Error
	if errors.As(err, &e) && e.Code == api.CodeUnavailable && ctx.Err() == nil {
		p, err = r.call(ctx, op, args)
		return p, true, err
	}
	return p, false, err
}

// item is the item of a reply that has to have one.
func item(op string, p Reply, err error) (buffer.Item, error) {
	if err != nil {
		return buffer.Item{}, err
	}
	if p.Item == nil {
		return buffer.Item{}, strange(op)
	}
	return *p.Item, nil
}

func (r *remote) Add(ctx context.Context, n buffer.Note) (buffer.Item, error) {
	if n.Key == "" {
		// A repeat would be a second item.
		p, err := r.call(ctx, opAdd, addArgs{n})
		return item(opAdd, p, err)
	}
	p, _, err := r.again(ctx, opAdd, addArgs{n})
	if n.Origin != (buffer.Origin{}) && n.Sealed == "" && n.Former == "" && tooNew(err) {
		// A server from before version 6 refuses the field. The note matters more than where it
		// came from.
		n.Origin = buffer.Origin{}
		p, _, err = r.again(ctx, opAdd, addArgs{n})
	}
	return item(opAdd, p, err)
}

// tooNew reports whether a server refused a call because of a field that it does not know.
func tooNew(err error) bool {
	var e *api.Error
	return errors.As(err, &e) && e.Code == api.CodeUsage && strings.Contains(e.Message, "unknown field")
}

func (r *remote) Find(ctx context.Context, f buffer.Filter) ([]buffer.Item, error) {
	p, err := r.call(ctx, opFind, findArgs{f})
	return p.Items, err
}

func (r *remote) List(ctx context.Context) ([]buffer.Item, error) {
	p, err := r.call(ctx, opList, noArgs{})
	return p.Items, err
}

func (r *remote) Get(ctx context.Context, id int64) (buffer.Item, error) {
	p, err := r.call(ctx, opGet, idArgs{id})
	return item(opGet, p, err)
}

func (r *remote) Update(ctx context.Context, id int64, ch buffer.Change) (buffer.Item, error) {
	p, err := r.call(ctx, opUpdate, updateArgs{id, ch})
	return item(opUpdate, p, err)
}

func (r *remote) Reserve(ctx context.Context, id int64, holder string, d time.Duration) (buffer.Item, error) {
	p, _, err := r.again(ctx, opReserve, reserveArgs{id, holder, d.Milliseconds()})
	return item(opReserve, p, err)
}

func (r *remote) Release(ctx context.Context, id int64, holder string) error {
	_, err := r.call(ctx, opRelease, releaseArgs{id, holder})
	return err
}

func (r *remote) Sort(ctx context.Context, id int64, s buffer.Sorting) (buffer.Item, error) {
	p, repeated, err := r.again(ctx, opSort, sortArgs{id, s})
	var sorted *buffer.SortedError
	if repeated && errors.As(err, &sorted) {
		// The first call may have arrived after all. Its sort is known by what it said.
		if it := sorted.Item; it.Outcome == s.Outcome && it.Pointer == s.Pointer && it.SortedAt.Unix() == s.At.Unix() {
			return it, nil
		}
	}
	return item(opSort, p, err)
}

func (r *remote) Kept(ctx context.Context) ([]buffer.Kept, error) {
	p, err := r.call(ctx, opKept, noArgs{})
	return p.Kept, err
}

func (r *remote) Missed(ctx context.Context, copy int64, at time.Time) error {
	_, err := r.call(ctx, opMissed, missedArgs{copy, at})
	return err
}

func (r *remote) Restore(ctx context.Context, copy int64, back string) (buffer.Item, error) {
	p, err := r.call(ctx, opRestore, restoreArgs{copy, back})
	return item(opRestore, p, err)
}

func (r *remote) Erase(ctx context.Context, copy int64) error {
	_, err := r.call(ctx, opErase, eraseArgs{copy})
	return err
}

func (r *remote) Ask(ctx context.Context, session string, min int, at time.Time) ([]buffer.Item, error) {
	p, err := r.call(ctx, opAsk, askArgs{session, min, at})
	return p.Items, err
}

func (r *remote) EndSession(ctx context.Context, e buffer.End) (buffer.End, error) {
	p, err := r.call(ctx, opEndSession, endArgs{e})
	if err != nil {
		return buffer.End{}, err
	}
	if p.End == nil {
		return buffer.End{}, strange(opEndSession)
	}
	return *p.End, nil
}

func (r *remote) Ends(ctx context.Context) ([]buffer.End, error) {
	p, err := r.call(ctx, opEnds, noArgs{})
	return p.Ends, err
}

func (r *remote) Close() error { return r.line.Close() }

// putBytes and putItems bound one request of Put. A server takes 1 MiB, and a database that
// everybody waits for is not held long.
const (
	putBytes = 256 << 10
	putItems = 100
)

// Put implements buffer.Buffer in several requests, so a break leaves a part there. A repeat goes on.
func (r *remote) Put(ctx context.Context, items []buffer.Whole) (now []buffer.Item, added int, err error) {
	for len(items) > 0 {
		n, size := 0, 0
		for n < len(items) && n < putItems {
			data, err := json.Marshal(items[n])
			if err != nil {
				return now, added, err
			}
			if size += len(data); n > 0 && size > putBytes {
				break
			}
			n++
		}
		p, _, err := r.again(ctx, opPut, putArgs{items[:n]})
		if err != nil {
			return now, added, err
		}
		now, added = append(now, p.Items...), added+p.Added
		items = items[n:]
	}
	return now, added, nil
}
