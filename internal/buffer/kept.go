package buffer

import (
	"context"
	"database/sql"
	"errors"
	"time"

	"github.com/ostrenkiy/bycatch/internal/store"
)

// The copies of sorted items: the table `kept` (upgrade_2.sql).

// Kept implements Buffer.
func (b *file) Kept(ctx context.Context) (copies []Kept, err error) {
	st, err := b.db(ctx, false)
	if err != nil || st == nil {
		return nil, err
	}
	err = st.Read(ctx, func(q store.Queryer) error {
		rows, err := q.QueryContext(ctx, `SELECT kept.id, kept.item, kept.title, kept.why, kept.done_when, kept.target, kept.answer, kept.lines, kept.sealed,
				kept.outcome, kept.pointer, kept.sorted_at, kept.trace, kept.until, kept.missed_at, kept.back,
				item.kind, item.waits, item.owner, item.actor, item.session, item.noted_at, item.asked_at,
				item.noted_by, item.answer_by, item.prepared, item.approved, item.part_of,
				item.branch, item.commit_id, item.files, item.seen_session, item.seen_at, item.answered_at, item.note_key, item.former
			FROM kept JOIN item ON item.id = kept.item ORDER BY kept.item`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var (
				k                    Kept
				sorted, until, noted int64
				missed, asked        sql.NullInt64
				seen, answered       sql.NullInt64
			)
			it := &k.Item
			if err := rows.Scan(&k.ID, &it.ID, &it.Title, &it.Why, &it.DoneWhen, &it.To, &it.Answer, &it.Origin.Lines, &it.Sealed,
				&it.Outcome, &it.Pointer, &sorted, &k.Trace, &until, &missed, &k.Back,
				&it.Kind, &it.Waits, &it.Owner, &it.Actor, &it.Session, &noted, &asked,
				&it.By, &it.AnswerBy, &it.Prepared, &it.Approved, &it.PartOf,
				&it.Origin.Branch, &it.Origin.Commit, &it.Origin.Files, &it.Origin.Session, &seen, &answered, &it.Key, &it.Former); err != nil {
				return err
			}
			it.Ref = Ref(it.ID)
			it.SortedAt, it.NotedAt, it.AskedAt = time.Unix(sorted, 0).UTC(), time.Unix(noted, 0).UTC(), moment(asked)
			it.Origin.At, it.AnsweredAt = moment(seen), moment(answered)
			k.Until, k.Missed = time.Unix(until, 0).UTC(), moment(missed)
			copies = append(copies, k)
		}
		return rows.Err()
	})
	if err != nil {
		return nil, err
	}
	return copies, nil
}

// changeCopy runs one change of a copy. A buffer that does not exist holds none.
func (b *file) changeCopy(ctx context.Context, fn func(tx store.Tx) error) error {
	st, err := b.db(ctx, false)
	if err != nil {
		return err
	}
	if st == nil {
		return ErrNotKept
	}
	return st.Write(ctx, fn)
}

// oneRow turns a statement that changed nothing into ErrNotKept.
func oneRow(res sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := res.RowsAffected(); err != nil || n == 1 {
		return err
	}
	return ErrNotKept
}

// Missed implements Buffer.
func (b *file) Missed(ctx context.Context, copy int64, at time.Time) error {
	return b.changeCopy(ctx, func(tx store.Tx) error {
		return oneRow(tx.ExecContext(ctx, `UPDATE kept SET missed_at = ? WHERE id = ? AND back = ''`, unix(at), copy))
	})
}

// Restore implements Buffer.
func (b *file) Restore(ctx context.Context, copy int64, back string) (it Item, err error) {
	err = b.changeCopy(ctx, func(tx store.Tx) error {
		var id int64
		err := tx.QueryRowContext(ctx, `SELECT item FROM kept WHERE id = ? AND back = ''`, copy).Scan(&id)
		if errors.Is(err, sql.ErrNoRows) {
			return ErrNotKept
		}
		if err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `UPDATE item SET
				(title, why, done_when, target, answer, lines, sealed) =
					(SELECT title, why, done_when, target, answer, lines, sealed FROM kept WHERE kept.id = ?),
				outcome = '', pointer = '', sorted_at = NULL, failed_at = NULL
			WHERE id = ?`, copy, id); err != nil {
			return err
		}
		if back == "" {
			_, err = tx.ExecContext(ctx, `DELETE FROM kept WHERE id = ?`, copy)
		} else {
			_, err = tx.ExecContext(ctx, `UPDATE kept SET
					title = '', why = '', done_when = '', target = '', answer = '', lines = '', sealed = '', back = ?
				WHERE id = ?`, back, copy)
		}
		if err != nil {
			return err
		}
		it, err = one(ctx, tx, id)
		return err
	})
	return it, err
}

// Erase implements Buffer.
func (b *file) Erase(ctx context.Context, copy int64) error {
	return b.changeCopy(ctx, func(tx store.Tx) error {
		return oneRow(tx.ExecContext(ctx, `DELETE FROM kept WHERE id = ?`, copy))
	})
}
