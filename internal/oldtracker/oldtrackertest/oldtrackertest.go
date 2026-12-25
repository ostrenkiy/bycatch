// Package oldtrackertest has a tracker file that v0.4.0 made, for tests.
package oldtrackertest

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"io"
	"os"
	"path/filepath"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/brand"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// Three open tasks and one done, one open question and one answered, one lesson.
//
//go:embed v0.4.0.db.gz
var made []byte

// Put writes the file where v0.4.0 kept it for a project, and returns its path.
func Put(t testing.TB, dataDir, name string) string {
	t.Helper()
	r, err := gzip.NewReader(bytes.NewReader(made))
	if err != nil {
		t.Fatal(err)
	}
	data, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	dir := project.StoreDir(dataDir, name)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, brand.Former+".db")
	if err := os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	return file
}
