package cli

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

// Fixtures for the tests of the read commands: results as the core would return them,
// dated against testNow.

// readFixAgo is a moment d before testNow.
func readFixAgo(d time.Duration) time.Time { return testNow.Add(-d) }

const readFixDay = 24 * time.Hour

// readFixSession is a harness session id of the usual length; text shows its first
// eight characters.
const readFixSession = "a3f2c1d4-5b6e-4f70-8a91-b2c3d4e5f607"

// readFixTree reads every file under dir into a map from slash-separated relative path
// to content, skipping the directories named in skip. Two trees compare equal exactly
// when no byte differs.
func readFixTree(t *testing.T, dir string, skip ...string) map[string]string {
	t.Helper()
	tree := map[string]string{}
	err := filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(dir, path)
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			for _, s := range skip {
				if rel == s {
					return filepath.SkipDir
				}
			}
			return nil
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		tree[rel] = string(data)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return tree
}
