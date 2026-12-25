package store

import (
	"context"
	"path/filepath"
)

// backlog is the file the tests open: the store of the old task tracker, whose schema has every
// kind of table, trigger and index that a file of this program can hold.
var backlog = File{Schema: Schema, Noun: "store", Fresh: "to start a new backlog"}

func openBacklog(ctx context.Context, path string) (*Store, error) {
	return OpenFile(ctx, path, backlog)
}

func pathIn(dataDir, project string) string { return filepath.Join(dataDir, project, "bycatch.db") }
