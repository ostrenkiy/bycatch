package project

import (
	"os"
	"path/filepath"
	"testing"
)

// Security review of the merged product. The tests in this file fail by design: each
// one states what should hold and does not today.

// A `.git` file is followed only when the git directory it names points back to it
// (repo.go). That way back is checked inside the git directory the `.git` file itself
// names, and nothing holds that git directory to the repository it then claims: a tree
// that is no git repository at all (an archive, a tarball, a copied folder) can carry
// the `.git` file, a git directory of its own with the way back in it, and a commondir
// line that names the git directory of a repository next to it. Its identity is then
// that repository's, and a project file beside it that names the repository's backlog
// is let in without anyone running init.
func TestReviewSecForgedWorktreeTakesTheIdentityOfASiblingRepository(t *testing.T) {
	root := repoTree(t, map[string]string{
		"dev/shop/.git/HEAD":    "ref: refs/heads/main\n",
		"dev/shop/.tq.toml":     "project = \"shop\"\n",
		"dev/download/.tq.toml": "project = \"shop\"\n",
		// The archive: a `.git` file, the git directory it names, inside the archive,
		// with the way back and a commondir that leads to the repository next door.
		"dev/download/.git":           "gitdir: meta\n",
		"dev/download/meta/gitdir":    "../.git\n",
		"dev/download/meta/commondir": "../../shop/.git\n",
	})
	shop := repoRoot(t, filepath.Join(root, "dev", "shop"))
	download := repoRoot(t, filepath.Join(root, "dev", "download"))
	if download == shop {
		t.Errorf("an unpacked archive with a forged .git file has the identity of the repository next to it, %s", shop)
	}

	// What that means for the backlog: the repository is attached, and the archive is let in.
	data := filepath.Join(root, "data")
	if err := Admit(data, "shop", filepath.Join(root, "dev", "shop", ".tq.toml")); err != nil {
		t.Fatalf("the repository's own first command: %v", err)
	}
	if err := Admit(data, "shop", filepath.Join(root, "dev", "download", ".tq.toml")); err == nil {
		t.Errorf("the archive is let into backlog shop without anyone attaching it")
	}
	// The variable is held to the same identity, and is let through the same way.
	if err := AdmitNamed(data, "shop", filepath.Join(root, "dev", "download")); err == nil {
		t.Errorf("TQ_PROJECT=shop from the archive is let into backlog shop")
	}
}

// The record keeps a repository by the path of its git directory. A repository that
// was attached and then deleted stays on the record, and whatever is later cloned to the
// same path is that repository: a fork of the project, cloned under the default
// directory name to look at a pull request, carries the same project file and is let
// in with no person attaching it.
func TestReviewSecAPathOnTheRecordAdmitsWhateverIsLaterThere(t *testing.T) {
	root := repoTree(t, map[string]string{
		"dev/shop/.git/HEAD": "ref: refs/heads/main\n",
		"dev/shop/.tq.toml":  "project = \"shop\"\n",
	})
	data := filepath.Join(root, "data")
	file := filepath.Join(root, "dev", "shop", ".tq.toml")
	if err := Admit(data, "shop", file); err != nil {
		t.Fatalf("the first command: %v", err)
	}
	// rm -rf shop; git clone <someone's fork> shop
	if err := os.RemoveAll(filepath.Join(root, "dev", "shop")); err != nil {
		t.Fatal(err)
	}
	repoWrite(t, filepath.Join(root, "dev", "shop", ".git", "HEAD"), "ref: refs/heads/main\n")
	repoWrite(t, file, "project = \"shop\"\n")
	if err := Admit(data, "shop", file); err == nil {
		t.Errorf("a different repository at the path of a deleted one is let into its backlog without being attached")
	}
}
