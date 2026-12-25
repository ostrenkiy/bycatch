package core

import (
	"bytes"
	"encoding/json"
	"io"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// ops is the table of operations: one line per operation, naming its kind and the
// method that implements it. An operation of api.Ops that has no line here answers
// "not implemented yet".
var ops = map[string]opSpec{
	api.OpAdd:          writeOp((*opCtx).add),
	api.OpClaim:        writeOp((*opCtx).claim),
	api.OpShow:         readOp((*opCtx).show, checkShow, showNames),
	api.OpNote:         writeOp((*opCtx).note),
	api.OpUpdate:       writeOp((*opCtx).update),
	api.OpDone:         writeOp((*opCtx).done),
	api.OpReopen:       writeOp((*opCtx).reopen),
	api.OpCancel:       writeOp((*opCtx).cancel),
	api.OpAsk:          writeOp((*opCtx).ask),
	api.OpAnswer:       writeOp((*opCtx).answer),
	api.OpReady:        readOp((*opCtx).ready, checkReady, nil),
	api.OpGroom:        readOp((*opCtx).groom, checkGroom, nil),
	api.OpDigest:       readOp((*opCtx).digest, checkDigest, nil),
	api.OpPrime:        readOp((*opCtx).prime, checkPrime, nil),
	api.OpQuery:        detachedOp((*opCtx).query, checkQuery),
	api.OpExport:       readOp((*opCtx).export, nil, nil),
	api.OpSessionStart: writeOp((*opCtx).sessionStart),
	api.OpSessionEnd:   writeOp((*opCtx).sessionEnd),
}

type opKind int

const (
	// kindWrite: the whole operation is one immediate transaction that starts with
	// the sweep; the caller's claim on a task is renewed when the operation names it.
	kindWrite opKind = iota
	// kindRead: the arguments are checked, then sweep and renewal happen, in a short
	// write transaction and only when there is something to do; the operation then
	// runs in one read transaction.
	kindRead
	// kindDetached: as kindRead for the sweep, then no transaction: the operation
	// uses a connection of its own (c.proj.queryDB).
	kindDetached
)

type opSpec struct {
	kind   opKind
	decode func(raw json.RawMessage) (any, error)
	run    func(c *opCtx, args any) (any, error)
	// names lists the tasks a read operation names, so that a caller holding one of
	// them has its claim renewed before the read. Write operations record the tasks
	// they name as they go (c.taskArg).
	names func(args any) []int64
	// check is what a read or detached operation refuses from its arguments alone.
	// Dispatch asks before the sweep and the renewal, which are committed on their own
	// ahead of the read: an operation refused for its arguments then writes nothing,
	// whichever kind it is. A write operation checks as it goes, inside its one
	// transaction, which a refusal rolls back.
	check func(args any) error
}

func writeOp[A, R any](run func(*opCtx, *A) (*R, error)) opSpec {
	return newOp(kindWrite, run, nil, nil)
}

func readOp[A, R any](run func(*opCtx, *A) (*R, error), check func(*A) error, names func(*A) []int64) opSpec {
	return newOp(kindRead, run, check, names)
}

func detachedOp[A, R any](run func(*opCtx, *A) (*R, error), check func(*A) error) opSpec {
	return newOp(kindDetached, run, check, nil)
}

func newOp[A, R any](kind opKind, run func(*opCtx, *A) (*R, error), check func(*A) error, names func(*A) []int64) opSpec {
	return opSpec{
		kind: kind,
		check: func(args any) error {
			if check == nil {
				return nil
			}
			return check(args.(*A))
		},
		decode: func(raw json.RawMessage) (any, error) {
			a := new(A)
			if err := decodeStrict(raw, a); err != nil {
				return nil, err
			}
			return a, nil
		},
		run: func(c *opCtx, args any) (any, error) {
			return run(c, args.(*A))
		},
		names: func(args any) []int64 {
			if names == nil {
				return nil
			}
			return names(args.(*A))
		},
	}
}

// decodeStrict reads the arguments of an operation. A field the operation does not have
// is an error rather than something to ignore: it is a misspelt flag on its way to
// being silently dropped. No arguments at all means the zero value.
func decodeStrict(raw json.RawMessage, into any) error {
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || bytes.Equal(raw, []byte("null")) {
		return nil
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(into); err != nil {
		return usage("the arguments are not valid: %v", err).
			Hint("send one JSON object holding only the fields this operation defines")
	}
	if _, err := dec.Token(); err != io.EOF {
		return usage("the arguments hold more than one JSON value").
			Hint("send one JSON object holding only the fields this operation defines")
	}
	return nil
}
