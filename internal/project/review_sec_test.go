package project

import (
	"os"
	"path/filepath"
	"testing"
)

// From the security review of the merged product.

// A `.git` file is followed only when the git directory it names points back to it and
// lies directly in the `worktrees` directory of the common directory it claims
// (repo.go). The way back alone proves nothing, because the `.git` file chooses the
// directory the way back is looked for in: a tree that is no git repository at all (an
// archive, a tarball, a copied folder) can carry the `.git` file, a git directory of its
// own with the way back in it, and a commondir line that names the git directory of a
// repository next to it. Such a tree keeps its own identity, and a project file in it
// that names the repository's backlog is refused like any other stranger's.
func TestReviewSecForgedWorktreeTakesTheIdentityOfASiblingRepository(t *testing.T) {
	for _, tt := range []struct {
		name  string
		files map[string]string // what the archive carries, under dev/download
		real  bool              // the repository has worktrees of its own
	}{
		{"a git directory inside the archive", map[string]string{
			".git":           "gitdir: meta\n",
			"meta/gitdir":    "../.git\n",
			"meta/commondir": "../../shop/.git\n",
		}, false},
		{"the same, and the repository has worktrees", map[string]string{
			".git":           "gitdir: meta\n",
			"meta/gitdir":    "../.git\n",
			"meta/commondir": "../../shop/.git\n",
		}, true},
		{"a git directory inside the archive, in a directory called worktrees", map[string]string{
			".git":                     "gitdir: x/worktrees/wt\n",
			"x/worktrees/wt/gitdir":    "../../../.git\n",
			"x/worktrees/wt/commondir": "../../../../shop/.git\n",
		}, true},
		{"the git directory of one of the repository's own worktrees", map[string]string{
			".git": "gitdir: ../shop/.git/worktrees/wt\n",
		}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			files := map[string]string{
				"dev/shop/.git/HEAD":         "ref: refs/heads/main\n",
				"dev/shop/.bycatch.toml":     "project = \"shop\"\n",
				"dev/download/.bycatch.toml": "project = \"shop\"\n",
				"dev/wt/":                    "",
			}
			for name, content := range tt.files {
				files["dev/download/"+name] = content
			}
			root := repoTree(t, files)
			shopDir := filepath.Join(root, "dev", "shop")
			downloadDir := filepath.Join(root, "dev", "download")
			if tt.real {
				repoWorktree(t, filepath.Join(shopDir, ".git"), filepath.Join(root, "dev", "wt"), "wt")
			}
			shop := repoRoot(t, shopDir)
			download := repoRoot(t, downloadDir)
			if download == shop {
				t.Errorf("an unpacked archive with a forged .git file has the identity of the repository next to it, %s", shop)
			}
			if real, err := filepath.EvalSymlinks(downloadDir); err != nil || download != real {
				t.Errorf("the archive's identity is %s, want its own directory %s (%v)", download, real, err)
			}
			if tt.real {
				if wt := repoRoot(t, filepath.Join(root, "dev", "wt")); wt != shop {
					t.Errorf("the repository's real worktree has the identity %s, want %s", wt, shop)
				}
			}

			// What that means for the backlog: the repository is attached, and the
			// archive is not let in.
			data := filepath.Join(root, "data")
			if err := Admit(data, "shop", filepath.Join(shopDir, ".bycatch.toml"), shopDir); err != nil {
				t.Fatalf("the repository's own first command: %v", err)
			}
			if err := Admit(data, "shop", filepath.Join(downloadDir, ".bycatch.toml"), downloadDir); err == nil {
				t.Errorf("the archive is let into backlog shop without anyone attaching it")
			}
			// The variable is held to the same identity.
			if err := AdmitNamed(data, "shop", downloadDir); err == nil {
				t.Errorf("BYCATCH_PROJECT=shop from the archive is let into backlog shop")
			}
			if roots, err := Attached(data, "shop"); err != nil || len(roots) != 1 || roots[0] != shop {
				t.Errorf("the record holds %q (%v), want the repository alone", roots, err)
			}
		})
	}
}

// A git directory that is reached through a symbolic link is held to its real place.
func TestReviewSecWorktreeGitDirectoryThroughALink(t *testing.T) {
	root := repoTree(t, map[string]string{
		"dev/shop/.git/HEAD": "ref: refs/heads/main\n",
		"dev/wt/":            "",
		"dev/download/":      "",
	})
	common := filepath.Join(root, "dev", "shop", ".git")
	repoWorktree(t, common, filepath.Join(root, "dev", "wt"), "wt")
	// The archive links to the git directory of the real worktree and names the link.
	download := filepath.Join(root, "dev", "download")
	if err := os.Symlink(filepath.Join(common, "worktrees", "wt"), filepath.Join(download, "meta")); err != nil {
		t.Fatal(err)
	}
	repoWrite(t, filepath.Join(download, ".git"), "gitdir: meta\n")
	if got, shop := repoRoot(t, download), repoRoot(t, filepath.Join(root, "dev", "shop")); got == shop {
		t.Errorf("a tree whose .git file names a link to a real worktree's git directory has the identity %s", shop)
	}
	// The real worktree, whose own `.git` file names its git directory through a link,
	// is still the repository: the place is judged by the real path.
	linked := filepath.Join(root, "dev", "by-link")
	if err := os.Symlink(filepath.Join(common, "worktrees", "wt"), linked); err != nil {
		t.Fatal(err)
	}
	repoWrite(t, filepath.Join(root, "dev", "wt", ".git"), "gitdir: "+linked+"\n")
	if got, shop := repoRoot(t, filepath.Join(root, "dev", "wt")), repoRoot(t, filepath.Join(root, "dev", "shop")); got != shop {
		t.Errorf("the real worktree, its git directory named through a link: %s, want %s", got, shop)
	}
}
