package buffer

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/ostrenkiy/bycatch/internal/store"
)

// How notes get from one buffer into another, on a computer or on a server. An item goes whole:
// with its key, who noted it, its answer, how it was sorted, and the copy of its text where there
// is one. The key says that it is the same item, so the whole can be repeated after it broke off,
// or later for what is new, and nothing is there twice.

// Whole is one item with the copy that is kept of it, if any.
type Whole struct {
	Item Item  `json:"item"`
	Copy *Kept `json:"copy,omitempty"`
}

// maxKeptID is the highest number that an item can bring along. Numbers go up from there, so one
// near the end of what the file can count would leave no room for the next note.
const maxKeptID = 1_000_000

// ErrWhole is the error of a Put for something that is no whole item.
var ErrWhole = errors.New("this is no whole item")

// All returns everything in a buffer, oldest first.
func All(ctx context.Context, b Buffer) ([]Whole, error) {
	var all []Whole
	at := map[int64]int{}
	for after := int64(0); ; {
		items, err := b.Find(ctx, Filter{Since: time.Unix(1, 0), After: after})
		if err != nil {
			return nil, err
		}
		if len(items) == 0 {
			break
		}
		for _, it := range items {
			at[it.ID] = len(all)
			all = append(all, Whole{Item: it})
			after = it.ID
		}
	}
	if len(all) == 0 {
		return nil, nil
	}
	copies, err := b.Kept(ctx)
	if err != nil {
		return nil, err
	}
	for _, k := range copies {
		// One that was sorted between the two reads comes with the next time.
		if i, ok := at[k.Item.ID]; ok && (k.Back == "") == !all[i].Item.Open() {
			// A trace means something on its own computer only, and none is believed that came
			// from elsewhere.
			k.Trace = ""
			all[i].Copy = &k
		}
	}
	return all, nil
}

// PutAll puts what All returned into another buffer and returns how many items were new there.
func PutAll(ctx context.Context, all []Whole, to Buffer) (added int, err error) {
	if len(all) == 0 {
		return 0, nil
	}
	// The highest number goes first: an item that needs a new one then gets one above all of
	// these, and takes none that another is about to bring along.
	last := len(all) - 1
	_, added, err = to.Put(ctx, append([]Whole{all[last]}, all[:last]...))
	return added, err
}

// check says whether a buffer can take the item.
func (w Whole) check() error {
	it, k := w.Item, w.Copy
	switch {
	case it.Key == "":
		return fmt.Errorf("%w: %s has no lasting id", ErrWhole, it.Ref)
	case !it.Open() && !ValidOutcome(it.Outcome) || it.Open() != it.SortedAt.IsZero():
		return fmt.Errorf("%w: %s does not say how and when it was sorted", ErrWhole, it.Ref)
	case !ValidNight(it.Night.State):
		return fmt.Errorf("%w: %s has a state of the night shift that is none", ErrWhole, it.Ref)
	case k != nil && (!ValidOutcome(k.Item.Outcome) || k.Item.SortedAt.IsZero() || k.Until.IsZero() || (k.Back == "") == it.Open()):
		return fmt.Errorf("%w: the copy of %s does not belong to it", ErrWhole, it.Ref)
	}
	return nil
}

// Put implements Buffer.
func (b *file) Put(ctx context.Context, whole []Whole) (items []Item, added int, err error) {
	for _, w := range whole {
		if err := w.check(); err != nil {
			return nil, 0, err
		}
	}
	if len(whole) == 0 {
		return nil, 0, nil
	}
	st, err := b.db(ctx, true)
	if err != nil {
		return nil, 0, err
	}
	err = st.Write(ctx, func(tx store.Tx) error {
		items, added = nil, 0
		for _, w := range whole {
			it, err := scan(tx.QueryRowContext(ctx, `SELECT `+columns+` FROM item WHERE note_key = ?`, w.Item.Key))
			if errors.Is(err, ErrNotFound) {
				added++
				it, err = put(ctx, tx, w)
			}
			if err != nil {
				return err
			}
			items = append(items, it)
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return items, added, nil
}

// put writes an item that is not there. It keeps its number where no other item has that: then
// what was written about B-12 elsewhere stays true.
func put(ctx context.Context, tx store.Tx, w Whole) (Item, error) {
	it := w.Item
	var id any
	former := it.Former
	was, err := ParseRef(it.Ref)
	if err == nil && was <= maxKeptID {
		var taken int
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM item WHERE id = ?`, was).Scan(&taken); err != nil {
			return Item{}, err
		}
		if taken == 0 {
			id = was
		}
	}
	if id == nil {
		former = it.Ref
	}
	res, err := tx.ExecContext(ctx, `INSERT INTO item (id, note_key, former, title, why, kind, waits, owner, done_when, target, part_of,
			prepared, approved, answer, answer_by, answered_at, actor, session, noted_at, noted_by, asked_at, failure, failed_at,
			outcome, pointer, sorted_at, branch, commit_id, files, seen_session, seen_at, lines, sealed,
			night_state, night_by, night_at, night_note)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		id, it.Key, former, it.Title, it.Why, it.Kind, it.Waits, it.Owner, it.DoneWhen, it.To, it.PartOf,
		it.Prepared, it.Approved, it.Answer, it.AnswerBy, unix(it.AnsweredAt), it.Actor, it.Session, it.NotedAt.Unix(), it.By, unix(it.AskedAt), it.Failure, unix(it.FailedAt),
		it.Outcome, it.Pointer, unix(it.SortedAt), it.Origin.Branch, it.Origin.Commit, it.Origin.Files, it.Origin.Session, unix(it.Origin.At), it.Origin.Lines, it.Sealed,
		it.Night.State, it.Night.By, unix(it.Night.At), it.Night.Note)
	if err != nil {
		return Item{}, err
	}
	now, err := res.LastInsertId()
	if err != nil {
		return Item{}, err
	}
	if k := w.Copy; k != nil {
		c := k.Item
		if _, err := tx.ExecContext(ctx, `INSERT INTO kept (item, title, why, done_when, target, answer, lines, sealed,
				outcome, pointer, sorted_at, trace, until, missed_at, back) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, '', ?, ?, ?)`,
			now, c.Title, c.Why, c.DoneWhen, c.To, c.Answer, c.Origin.Lines, c.Sealed,
			c.Outcome, c.Pointer, c.SortedAt.Unix(), k.Until.Unix(), unix(k.Missed), k.Back); err != nil {
			return Item{}, err
		}
	}
	return one(ctx, tx, now)
}
