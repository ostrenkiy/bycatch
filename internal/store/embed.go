// Package store owns the SQLite file: opening it, creating the schema, transactions.
package store

import (
	_ "embed"
	"strings"
)

// Schema is the DDL for a new store (tables, indexes, full-text tables, views).
//
//go:embed schema.sql
var Schema string

// SchemaVersion is stored in PRAGMA user_version once Schema has been applied.
const SchemaVersion = 1

// SearchTags builds the `tags` column of a task_search or lesson_search row: every
// keyword, alias, label and path of the task, space separated. Core calls it whenever a
// task's searchable fields change; the duplicate eval uses it to seed stores the same way.
func SearchTags(groups ...[]string) string {
	var b strings.Builder
	for _, g := range groups {
		for _, v := range g {
			v = strings.TrimSpace(v)
			if v == "" {
				continue
			}
			if b.Len() > 0 {
				b.WriteByte(' ')
			}
			b.WriteString(v)
		}
	}
	return b.String()
}
