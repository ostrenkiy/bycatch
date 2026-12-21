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

// Throwaway is what a test or an eval runs on a store it made for itself and will not
// keep, before it applies Schema: the journal stays in memory and nothing waits for the
// disk. Such a store is filled statement by statement, and with SQLite's own settings
// every statement outside a transaction is flushed to the disk by itself. Linux does
// that in microseconds and Windows in milliseconds: there the ranker's tests, which make
// hundreds of such stores, took minutes where they take seconds, and ran into the
// test timeout. It is never for a store that has to last: a crash can leave such a
// file corrupt. The store that Open makes has settings of its own.
const Throwaway = `PRAGMA journal_mode = MEMORY; PRAGMA synchronous = OFF`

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
