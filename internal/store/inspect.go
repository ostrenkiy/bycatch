package store

import (
	"context"
	"fmt"
	"io/fs"
	"os"
)

// Inspect looks at a database file and changes nothing: whether it is there, whether this program
// can use it, and whether SQLite finds a fault in it. It returns the version of the file, which an
// Open would bring to that of f, and 0 where there is no file yet.
func Inspect(ctx context.Context, path string, f File) (int, error) {
	info, err := os.Stat(path)
	if os.IsNotExist(err) {
		return 0, nil
	}
	if err == nil && !info.Mode().IsRegular() {
		err = &fs.PathError{Op: "open", Path: path, Err: fs.ErrInvalid}
	}
	if err != nil {
		return 0, f.openError(path, err)
	}
	s, err := connectBy(path, f, readOnlyDSN(path))
	if err != nil {
		return 0, f.openError(path, err)
	}
	defer s.db.Close()
	version := 0
	err = s.Read(ctx, func(q Queryer) error {
		if err := s.refuseForeign(ctx, q); err != nil {
			return err
		}
		if version, err = userVersion(ctx, q); err != nil {
			return err
		}
		var said string
		if err := q.QueryRowContext(ctx, `PRAGMA quick_check(1)`).Scan(&said); err != nil {
			return err
		}
		if said != "ok" {
			return fmt.Errorf("the file is damaged: %s", said)
		}
		return nil
	})
	if err != nil {
		return 0, f.wrapOpen(ctx, path, err)
	}
	return version, nil
}
