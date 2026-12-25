package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// CopiesDir is the directory beside a file where its copies lie.
const CopiesDir = "copies"

// Copied is the path of the copy that this Open made of the file before it upgraded it, or "".
func (s *Store) Copied() string { return s.copied }

// copyBefore copies a file of version v before the steps change it. It is called with the write
// lock held and nothing written, through tx: so what the second connection reads is just what
// the steps will start from, and no other process adds to it in between.
//
// SQLite writes the copy (VACUUM INTO), because a plain copy of the file misses what is still in the
// write-ahead log. The copy is then opened and compared with the file, and gets its name only when it
// is whole and on the disk. Without a copy the file is not changed.
func (s *Store) copyBefore(ctx context.Context, tx Tx, v int) (string, error) {
	base := strings.TrimSuffix(filepath.Base(s.path), filepath.Ext(s.path))
	dir := filepath.Join(filepath.Dir(s.path), CopiesDir)
	name := fmt.Sprintf("%s-format-%d-%s", base, v, time.Now().UTC().Format("20060102T150405Z"))
	failed := func(err error) (string, error) {
		if ctx.Err() != nil {
			return "", err
		}
		return "", api.Errorf(api.CodeInternal, "the %s could not be copied, so it was not updated: %v", s.file.Noun, err).
			Hint("nothing in it was changed or lost, and the version of %s that you had before can still use it", brand.Title).
			Hint("make room on the disk and let this program write to %s, then run the command again", dir)
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return failed(err)
	}
	// A directory of its own for the copy in the making, which no other process can have.
	work, err := os.MkdirTemp(dir, ".new-")
	if err != nil {
		return failed(err)
	}
	defer os.RemoveAll(work)
	tmp := filepath.Join(work, name+".db")
	if err := s.copyTo(ctx, tmp); err != nil {
		return failed(err)
	}
	if err := sameRows(ctx, tx, tmp); err != nil {
		return failed(err)
	}
	if err := toDisk(tmp); err != nil {
		return failed(err)
	}
	to := filepath.Join(dir, name+".db")
	for n := 2; ; n++ {
		if _, err := os.Lstat(to); errors.Is(err, os.ErrNotExist) {
			break
		} else if err != nil {
			return failed(err)
		}
		to = filepath.Join(dir, fmt.Sprintf("%s-%d.db", name, n))
	}
	if err := os.Rename(tmp, to); err != nil {
		return failed(err)
	}
	// Its name should outlast a power failure too. Windows opens no directory for this and needs none.
	if d, err := os.Open(dir); err == nil {
		d.Sync()
		d.Close()
	}
	return to, nil
}

func (s *Store) copyTo(ctx context.Context, to string) error {
	from, err := sql.Open("sqlite", dsn(s.path, s.file))
	if err != nil {
		return err
	}
	defer from.Close()
	if _, err = from.ExecContext(ctx, `VACUUM INTO ?`, to); err != nil {
		return err
	}
	return os.Chmod(to, 0o600)
}

// sameRows opens a copy and holds it against the file it was made of: SQLite finds no fault in it,
// and it has the same version and the same number of rows in every table.
func sameRows(ctx context.Context, file Queryer, copied string) error {
	db, err := sql.Open("sqlite", readOnlyDSN(copied))
	if err != nil {
		return err
	}
	defer db.Close()
	if said, err := queryText(ctx, db, `PRAGMA integrity_check`); err != nil {
		return err
	} else if said != "ok" {
		return fmt.Errorf("the copy is not whole: %s", said)
	}
	want, err := countsOf(ctx, file)
	if err != nil {
		return err
	}
	got, err := countsOf(ctx, db)
	if err != nil {
		return err
	}
	if got != want {
		return fmt.Errorf("the copy has not all that is in the file: %s, and not %s", got, want)
	}
	return nil
}

// countsOf is the version of a file and how many rows each of its tables has.
func countsOf(ctx context.Context, q Queryer) (string, error) {
	v, err := userVersion(ctx, q)
	if err != nil {
		return "", err
	}
	rows, err := q.QueryContext(ctx, `SELECT name FROM sqlite_master WHERE type = 'table' ORDER BY name`)
	if err != nil {
		return "", err
	}
	var names []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			rows.Close()
			return "", err
		}
		names = append(names, name)
	}
	if err := errors.Join(rows.Err(), rows.Close()); err != nil {
		return "", err
	}
	out := fmt.Sprintf("format %d", v)
	for _, name := range names {
		var n int
		if err := q.QueryRowContext(ctx, `SELECT count(*) FROM "`+strings.ReplaceAll(name, `"`, `""`)+`"`).Scan(&n); err != nil {
			return "", err
		}
		out += fmt.Sprintf(", %s %d", name, n)
	}
	return out, nil
}

// toDisk waits until a file is on the disk.
func toDisk(name string) error {
	f, err := os.OpenFile(name, os.O_RDWR, 0)
	if err != nil {
		return err
	}
	return errors.Join(f.Sync(), f.Close())
}

// dropOldCopies leaves the newest copies of a file. What does not have the name of one is left alone.
func (s *Store) dropOldCopies() {
	base := strings.TrimSuffix(filepath.Base(s.path), filepath.Ext(s.path))
	dir := filepath.Join(filepath.Dir(s.path), CopiesDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	type one struct {
		name string
		at   time.Time
	}
	var all []one
	for _, e := range entries {
		if !e.Type().IsRegular() || !strings.HasPrefix(e.Name(), base+"-format-") || filepath.Ext(e.Name()) != ".db" {
			continue
		}
		if info, err := e.Info(); err == nil {
			all = append(all, one{e.Name(), info.ModTime()})
		}
	}
	for len(all) > s.file.Copies {
		oldest := 0
		for i := range all {
			if all[i].at.Before(all[oldest].at) || all[i].at.Equal(all[oldest].at) && all[i].name < all[oldest].name {
				oldest = i
			}
		}
		os.Remove(filepath.Join(dir, all[oldest].name)) // a copy too many does no harm
		all = append(all[:oldest], all[oldest+1:]...)
	}
}
