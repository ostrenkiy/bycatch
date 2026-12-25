package buffer

import (
	"context"
	"database/sql"
	"time"

	"github.com/ostrenkiy/bycatch/internal/store"
)

// Reservations: the columns held_by and held_until of an item (upgrade_3.sql). The clock of
// the machine that keeps the file decides, never a caller's: two machines may not agree on
// the time.

// free refuses, with a *ReservedError, an item that somebody else has reserved.
func free(ctx context.Context, tx store.Tx, it Item, holder string) error {
	var (
		by    string
		until sql.NullInt64
	)
	if err := tx.QueryRowContext(ctx, `SELECT held_by, held_until FROM item WHERE id = ?`, it.ID).Scan(&by, &until); err != nil {
		return err
	}
	if by == "" || by == holder || until.Int64 <= time.Now().UnixMilli() {
		return nil
	}
	return &ReservedError{Item: it, Until: time.UnixMilli(until.Int64).UTC()}
}

// Reserve implements Buffer.
func (b *file) Reserve(ctx context.Context, id int64, holder string, d time.Duration) (it Item, err error) {
	if holder == "" {
		return Item{}, ErrHolder
	}
	st, err := b.db(ctx, false)
	if err != nil {
		return Item{}, err
	}
	if st == nil {
		return Item{}, ErrNotFound
	}
	err = st.Write(ctx, func(tx store.Tx) error {
		it, err = inBuffer(ctx, tx, id, holder)
		if err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE item SET held_by = ?, held_until = ? WHERE id = ?`, holder, time.Now().Add(d).UnixMilli(), id)
		return err
	})
	if err != nil {
		return Item{}, err
	}
	return it, nil
}

// Release implements Buffer.
func (b *file) Release(ctx context.Context, id int64, holder string) error {
	st, err := b.db(ctx, false)
	if err != nil || st == nil || holder == "" {
		return err
	}
	return st.Write(ctx, func(tx store.Tx) error {
		_, err := tx.ExecContext(ctx, `UPDATE item SET held_by = '', held_until = NULL WHERE id = ? AND held_by = ?`, id, holder)
		return err
	})
}
