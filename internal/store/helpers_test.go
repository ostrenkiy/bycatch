package store

import (
	"context"
	_ "embed"
	"path/filepath"
)

// backlogSchema is that of the old task tracker. It has every kind of table, trigger and index that a
// file of this program can hold.
//
//go:embed testdata/schema.sql
var backlogSchema string

// backlog is the file the tests open.
var backlog = File{Schema: backlogSchema, Noun: "store", Fresh: "to start a new backlog"}

func openBacklog(ctx context.Context, path string) (*Store, error) {
	return OpenFile(ctx, path, backlog)
}

func pathIn(dataDir, project string) string { return filepath.Join(dataDir, project, "bycatch.db") }
