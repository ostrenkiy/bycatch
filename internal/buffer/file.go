package buffer

import (
	"context"
	"crypto/rand"
	"database/sql"
	_ "embed"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/ostrenkiy/bycatch/internal/project"
	"github.com/ostrenkiy/bycatch/internal/store"
)

// FileName is the name of the buffer's file. It lies in the directory of the project's
// store, <data dir>/<project>, which every worktree of a repository shares and which
// lies outside all of them.
const FileName = project.InboxFile

// Path returns the buffer's file for a project whose store directory is dir.
func Path(dir string) string { return filepath.Join(dir, FileName) }

//go:embed schema.sql
var schema string

//go:embed upgrade_2.sql
var upgrade2 string

//go:embed upgrade_3.sql
var upgrade3 string

//go:embed upgrade_4.sql
var upgrade4 string

//go:embed upgrade_5.sql
var upgrade5 string

//go:embed upgrade_6.sql
var upgrade6 string

// upgrades are the steps from version 1 of the schema on (store.File). A new version is a
// file upgrade_N.sql and one more line here.
var upgrades = []string{
	upgrade2, // 2: the copies that are kept of sorted items
	upgrade3, // 3: a key for each note, and reservations
	upgrade4, // 4: whose key a note and an answer came with
	upgrade5, // 5: a person's yes, and the larger item
	upgrade6, // 6: where a note came from, a key for every item, the night shift, and which programs can use the file
}

// SchemaVersion is the version of the buffer's own schema. The project's store counts
// its versions by itself.
var SchemaVersion = layout.Version()

// layout makes the store package open the buffer's file with the settings of the
// project's store: write-ahead logging, the busy timeout, an immediate lock for a write.
var layout = store.File{Schema: schema, Upgrades: upgrades, Noun: "buffer", Fresh: "to start with an empty buffer",
	Copies: 3, Durable: true}

// file is the buffer in a SQLite file. It opens the file when a call first needs it,
// and only Add creates it.
type file struct {
	path string

	mu     sync.Mutex
	st     *store.Store
	copied string // where the copy from before an upgrade is, until Copied was asked
}

// Open returns the buffer kept in the file at path. Nothing is read or written yet: the
// file is opened by the first call that needs it and created by the first Add.
func Open(path string) Buffer { return &file{path: path} }

// Inspect says whether the buffer at path can be used, and changes nothing: not even its format,
// which older says is an earlier one. there is false before the first note.
func Inspect(ctx context.Context, path string) (there, older bool, err error) {
	v, err := store.Inspect(ctx, path, layout)
	return v > 0, v > 0 && v < SchemaVersion, err
}

// db returns the open file, or nil when there is none yet and create is false.
func (b *file) db(ctx context.Context, create bool) (*store.Store, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.st != nil {
		return b.st, nil
	}
	if !create {
		if _, err := os.Stat(b.path); errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
	}
	st, err := store.OpenFile(ctx, b.path, layout)
	if err != nil {
		return nil, err
	}
	b.st, b.copied = st, st.Copied()
	return st, nil
}

// Copied returns, once, where the copy lies that was made of the file before this program changed
// its format, and "" where none was made.
func (b *file) Copied() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	at := b.copied
	b.copied = ""
	return at
}

const columns = `id, title, why, kind, waits, owner, done_when, target, answer, actor, session,
	noted_at, asked_at, failure, failed_at, outcome, pointer, sorted_at, noted_by, answer_by, prepared, approved, part_of,
	branch, commit_id, files, seen_session, seen_at, lines, sealed, answered_at, note_key, former,
	night_state, night_by, night_at, night_note,
	(SELECT until FROM kept WHERE kept.item = item.id AND kept.back = ''),
	coalesce((SELECT back FROM kept WHERE kept.item = item.id), '')`

type scanner interface{ Scan(dest ...any) error }

func scan(row scanner) (Item, error) {
	var (
		it                     Item
		noted                  int64
		asked, failed, sortedT sql.NullInt64
		until, seen, answered  sql.NullInt64
		night                  sql.NullInt64
	)
	err := row.Scan(&it.ID, &it.Title, &it.Why, &it.Kind, &it.Waits, &it.Owner, &it.DoneWhen, &it.To, &it.Answer,
		&it.Actor, &it.Session, &noted, &asked, &it.Failure, &failed, &it.Outcome, &it.Pointer, &sortedT, &it.By, &it.AnswerBy, &it.Prepared, &it.Approved, &it.PartOf,
		&it.Origin.Branch, &it.Origin.Commit, &it.Origin.Files, &it.Origin.Session, &seen, &it.Origin.Lines, &it.Sealed, &answered, &it.Key, &it.Former,
		&it.Night.State, &it.Night.By, &night, &it.Night.Note,
		&until, &it.Back)
	if errors.Is(err, sql.ErrNoRows) {
		return Item{}, ErrNotFound
	}
	if err != nil {
		return Item{}, err
	}
	it.Ref = Ref(it.ID)
	it.NotedAt = time.Unix(noted, 0).UTC()
	it.AskedAt, it.FailedAt, it.SortedAt = moment(asked), moment(failed), moment(sortedT)
	it.KeptUntil, it.Origin.At, it.AnsweredAt, it.Night.At = moment(until), moment(seen), moment(answered), moment(night)
	return it, nil
}

func moment(v sql.NullInt64) time.Time {
	if !v.Valid {
		return time.Time{}
	}
	return time.Unix(v.Int64, 0).UTC()
}

// unix is a time as it is stored; the zero time is NULL.
func unix(t time.Time) any {
	if t.IsZero() {
		return nil
	}
	return t.Unix()
}

func one(ctx context.Context, q store.Queryer, id int64) (Item, error) {
	return scan(q.QueryRowContext(ctx, `SELECT `+columns+` FROM item WHERE id = ?`, id))
}

func many(ctx context.Context, q store.Queryer, where string, args ...any) ([]Item, error) {
	rows, err := q.QueryContext(ctx, `SELECT `+columns+` FROM item WHERE `+where+` ORDER BY id`, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var items []Item
	for rows.Next() {
		it, err := scan(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, it)
	}
	return items, rows.Err()
}

// Add implements Buffer.
func (b *file) Add(ctx context.Context, n Note) (it Item, err error) {
	st, err := b.db(ctx, true)
	if err != nil {
		return Item{}, err
	}
	err = st.Write(ctx, func(tx store.Tx) error {
		if n.Key != "" {
			it, err = scan(tx.QueryRowContext(ctx, `SELECT `+columns+` FROM item WHERE note_key = ?`, n.Key))
			if !errors.Is(err, ErrNotFound) {
				return err
			}
		}
		if n.Key == "" {
			n.Key = rand.Text()
		}
		res, err := tx.ExecContext(ctx,
			`INSERT INTO item (note_key, title, why, kind, waits, done_when, actor, session, noted_at, noted_by,
				branch, commit_id, files, seen_session, seen_at, lines, sealed, former) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			n.Key, n.Title, n.Why, n.Kind, n.Waits, n.DoneWhen, n.Actor, n.Session, n.At.Unix(), n.By,
			n.Origin.Branch, n.Origin.Commit, n.Origin.Files, n.Origin.Session, unix(n.Origin.At), n.Origin.Lines, n.Sealed, n.Former)
		if err != nil {
			return err
		}
		id, err := res.LastInsertId()
		if err != nil {
			return err
		}
		it, err = one(ctx, tx, id)
		return err
	})
	return it, err
}

// List implements Buffer.
func (b *file) List(ctx context.Context) (items []Item, err error) {
	st, err := b.db(ctx, false)
	if err != nil || st == nil {
		return nil, err
	}
	err = st.Read(ctx, func(q store.Queryer) error {
		items, err = many(ctx, q, `outcome = ''`)
		return err
	})
	return items, err
}

// Find implements Buffer.
func (b *file) Find(ctx context.Context, f Filter) (items []Item, err error) {
	if f.Branch == "" && f.Since.IsZero() {
		return nil, ErrFilter
	}
	st, err := b.db(ctx, false)
	if err != nil || st == nil {
		return nil, err
	}
	since := unix(f.Since)
	err = st.Read(ctx, func(q store.Queryer) error {
		items, err = many(ctx, q, `id IN (SELECT id FROM item WHERE id > ? AND (? = '' OR branch = ?)
				AND (? IS NULL OR noted_at >= ? OR sorted_at >= ?) ORDER BY id LIMIT ?)`,
			f.After, f.Branch, f.Branch, since, since, since, f.limit())
		return err
	})
	return items, err
}

// Get implements Buffer.
func (b *file) Get(ctx context.Context, id int64) (it Item, err error) {
	st, err := b.db(ctx, false)
	if err != nil {
		return Item{}, err
	}
	if st == nil {
		return Item{}, ErrNotFound
	}
	err = st.Read(ctx, func(q store.Queryer) error {
		it, err = one(ctx, q, id)
		return err
	})
	return it, err
}

// inBuffer reads an item inside a write, for whoever wants to change it. It refuses one that
// is sorted, and one that somebody else has reserved.
func inBuffer(ctx context.Context, tx store.Tx, id int64, holder string) (Item, error) {
	it, err := one(ctx, tx, id)
	if err != nil {
		return Item{}, err
	}
	if !it.Open() {
		return Item{}, &SortedError{Item: it}
	}
	if err := free(ctx, tx, it, holder); err != nil {
		return Item{}, err
	}
	return it, nil
}

// Update implements Buffer.
func (b *file) Update(ctx context.Context, id int64, ch Change) (it Item, err error) {
	st, err := b.db(ctx, false)
	if err != nil {
		return Item{}, err
	}
	if st == nil {
		return Item{}, ErrNotFound
	}
	// A nil argument leaves its column as it is.
	text := func(s *string) any {
		if s == nil {
			return nil
		}
		return *s
	}
	if ch.Night != nil && !ValidNight(ch.Night.State) {
		return Item{}, ErrNight
	}
	var waits, prepared, failedAt, againAt any
	if ch.Prepared != nil {
		prepared = *ch.Prepared
	}
	if ch.Waits != nil {
		waits = *ch.Waits
	}
	if ch.Failure != nil {
		failedAt = unix(ch.FailedAt)
	}
	if !ch.AgainAt.IsZero() {
		againAt = unix(ch.AgainAt)
	}
	approved := ch.Approved
	if ch.Again != "" && approved == nil {
		approved = new(string)
	}
	err = st.Write(ctx, func(tx store.Tx) error {
		was, err := inBuffer(ctx, tx, id, ch.Holder)
		if err != nil {
			return err
		}
		night := was.Night
		if ch.Night != nil {
			night = *ch.Night
		} else if night.State == NightLet && (ch.Says() || ch.Again != "" || ch.DoneWhen != nil && *ch.DoneWhen != was.DoneWhen) {
			night = Night{}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE item SET
				kind = coalesce(?, kind), waits = coalesce(?, waits), owner = coalesce(?, owner),
				done_when = coalesce(?, done_when), target = coalesce(?, target), answer = coalesce(?, answer),
				failure = coalesce(?, failure), failed_at = coalesce(?, failed_at),
				asked_at = CASE WHEN ? THEN NULL ELSE asked_at END,
				answer_by = CASE WHEN ? THEN ? ELSE answer_by END,
				answered_at = CASE WHEN ? THEN ? ELSE answered_at END,
				prepared = coalesce(?, CASE WHEN ? IS NULL THEN prepared ELSE 0 END),
				approved = coalesce(?, CASE WHEN kind = coalesce(?, kind) AND owner = coalesce(?, owner) AND done_when = coalesce(?, done_when)
					AND target = coalesce(?, target) AND part_of = coalesce(?, part_of) THEN approved ELSE '' END),
				part_of = coalesce(?, part_of),
				why = CASE WHEN ? = '' THEN why ELSE why || char(10) || ? END, noted_at = coalesce(?, noted_at),
				night_state = ?, night_by = ?, night_at = ?, night_note = ?
			WHERE id = ?`,
			text(ch.Kind), waits, text(ch.Owner), text(ch.DoneWhen), text(ch.To), text(ch.Answer),
			text(ch.Failure), failedAt, ch.Unask, ch.Says(), ch.AnswerBy, ch.Says(), time.Now().Unix(), prepared, waits,
			text(approved), text(ch.Kind), text(ch.Owner), text(ch.DoneWhen), text(ch.To), text(ch.PartOf), text(ch.PartOf),
			ch.Again, ch.Again, againAt,
			night.State, night.By, unix(night.At), night.Note, id); err != nil {
			return err
		}
		it, err = one(ctx, tx, id)
		return err
	})
	return it, err
}

// Sort implements Buffer.
func (b *file) Sort(ctx context.Context, id int64, s Sorting) (it Item, err error) {
	if !ValidOutcome(s.Outcome) {
		return Item{}, ErrOutcome
	}
	st, err := b.db(ctx, false)
	if err != nil {
		return Item{}, err
	}
	if st == nil {
		return Item{}, ErrNotFound
	}
	err = st.Write(ctx, func(tx store.Tx) error {
		was, err := inBuffer(ctx, tx, id, s.Holder)
		if err != nil {
			return err
		}
		if s.NotWaiting && was.Waits {
			return ErrWaits
		}
		// The text goes: its home has it now, or nobody wanted it. Where that is not
		// certain yet, a copy stays behind for a while.
		if _, err := tx.ExecContext(ctx, `DELETE FROM kept WHERE item = ?`, id); err != nil {
			return err
		}
		if !s.Keep.IsZero() {
			if _, err := tx.ExecContext(ctx, `INSERT INTO kept
					(item, title, why, done_when, target, answer, lines, sealed, outcome, pointer, sorted_at, trace, until)
				SELECT id, title, why, done_when, target, answer, lines, sealed, ?, ?, ?, ?, ? FROM item WHERE id = ?`,
				s.Outcome, s.Pointer, s.At.Unix(), s.Trace, s.Keep.Unix(), id); err != nil {
				return err
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE item SET
				title = '', why = '', done_when = '', target = '', answer = '', lines = '', sealed = '', failure = '',
				night_state = '', night_by = '', night_at = NULL, night_note = '',
				outcome = ?, pointer = ?, sorted_at = ?, held_by = '', held_until = NULL
			WHERE id = ?`, s.Outcome, s.Pointer, s.At.Unix(), id); err != nil {
			return err
		}
		it, err = one(ctx, tx, id)
		return err
	})
	return it, err
}

// Ask implements Buffer.
func (b *file) Ask(ctx context.Context, session string, min int, at time.Time) (items []Item, err error) {
	st, err := b.db(ctx, false)
	if err != nil || st == nil {
		return nil, err
	}
	const unasked = `outcome = '' AND session = ? AND asked_at IS NULL`
	if min < 1 {
		min = 1
	}
	// The hook that asks runs at the end of every turn, and nearly always finds nothing:
	// a look without a transaction keeps it from waiting for the write lock then. What
	// it sees is checked again inside the write.
	var n int
	if err := st.Peek(ctx, `SELECT count(*) FROM item WHERE `+unasked, session).Scan(&n); err != nil {
		return nil, store.Classify(ctx, err)
	}
	if n < min {
		return nil, nil
	}
	err = st.Write(ctx, func(tx store.Tx) error {
		found, err := many(ctx, tx, unasked, session)
		if err != nil || len(found) < min {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE item SET asked_at = ? WHERE `+unasked, at.Unix(), session); err != nil {
			return err
		}
		for i := range found {
			found[i].AskedAt = time.Unix(at.Unix(), 0).UTC()
		}
		items = found
		return nil
	})
	return items, err
}

// EndSession implements Buffer.
func (b *file) EndSession(ctx context.Context, e End) (End, error) {
	st, err := b.db(ctx, false)
	if err != nil || st == nil {
		return End{}, err
	}
	e.At = time.Unix(e.At.Unix(), 0).UTC()
	err = st.Write(ctx, func(tx store.Tx) error {
		if err := tx.QueryRowContext(ctx, `SELECT count(*) FROM item WHERE outcome = '' AND session = ?`, e.Session).Scan(&e.Left); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `INSERT INTO session_end (session, actor, reason, ended_at, items_left) VALUES (?, ?, ?, ?, ?)`,
			e.Session, e.Actor, e.Reason, e.At.Unix(), e.Left)
		return err
	})
	if err != nil {
		return End{}, err
	}
	return e, nil
}

// Ends implements Buffer.
func (b *file) Ends(ctx context.Context) (ends []End, err error) {
	st, err := b.db(ctx, false)
	if err != nil || st == nil {
		return nil, err
	}
	err = st.Read(ctx, func(q store.Queryer) error {
		rows, err := q.QueryContext(ctx, `SELECT session, actor, reason, ended_at, items_left FROM session_end ORDER BY id`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var (
				e  End
				at int64
			)
			if err := rows.Scan(&e.Session, &e.Actor, &e.Reason, &at, &e.Left); err != nil {
				return err
			}
			e.At = time.Unix(at, 0).UTC()
			ends = append(ends, e)
		}
		return rows.Err()
	})
	return ends, err
}

// Close implements Buffer.
func (b *file) Close() error {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.st == nil {
		return nil
	}
	err := b.st.Close()
	b.st = nil
	return err
}
