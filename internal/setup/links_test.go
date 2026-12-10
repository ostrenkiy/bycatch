package setup

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ostrenkiy/tq/internal/api"
)

// DESIGN section 9, "Links". A repository may come from someone else, so the tests here
// build repositories whose links aim init at files it must not touch, and check two
// things each time: what init reported, and that the only files that differ afterwards
// are the ones it was allowed to write.

// The files a full install writes into an empty repository, the ones among them that are
// init's as a whole, and the ones it shares with other writers.
var (
	initFiles   = []string{".tq.toml", ".claude/skills/tq/SKILL.md", ".claude/settings.json", ".agents/skills/tq/SKILL.md", ".codex/hooks.json", ".codex/rules/tq.rules", "AGENTS.md"}
	ownedFiles  = []string{".tq.toml", ".claude/skills/tq/SKILL.md", ".agents/skills/tq/SKILL.md", ".codex/rules/tq.rules"}
	sharedFiles = []string{"AGENTS.md", ".claude/settings.json", ".codex/hooks.json"}
)

// world makes a repository beside a directory that is not part of it, so that a write
// which left the repository shows up. The repository has what a clone has: version-control
// metadata. It returns the directory that holds both, and the repository.
func world(t *testing.T) (top, dir string) {
	t.Helper()
	top = t.TempDir()
	dir = filepath.Join(top, "repo")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	write(t, top, "outside/notes.md", "not ours\n", 0o644)
	write(t, top, "outside/settings.json", "{}\n", 0o644)
	write(t, dir, ".git/config", "[core]\n\tbare = false\n", 0o644)
	write(t, dir, ".git/hooks/pre-commit.sample", "#!/bin/sh\n", 0o755)
	return top, dir
}

// in names a path of the repository in a tree taken from the directory above it, which
// is how these tests look at the world.
func in(paths ...string) []string {
	out := make([]string, len(paths))
	for i, p := range paths {
		out[i] = "repo/" + p
	}
	return out
}

// up is the way from the directory of a path back to the repository root.
func up(p string) string { return strings.Repeat("../", strings.Count(p, "/")) }

// body is content that a file of p's kind may hold before init comes: something init can
// merge into, where the file is one it merges into.
func body(p string) string {
	switch path.Ext(p) {
	case ".json":
		return "{}\n"
	case ".md":
		return "# Notes\n"
	}
	return "someone's\n"
}

// without returns the paths that are not excluded.
func without(paths []string, exclude ...string) []string {
	var out []string
paths:
	for _, p := range paths {
		for _, x := range exclude {
			if p == x {
				continue paths
			}
		}
		out = append(out, p)
	}
	return out
}

// under returns the paths that lie below a directory.
func under(paths []string, dir string) []string {
	var out []string
	for _, p := range paths {
		if strings.HasPrefix(p, dir+"/") {
			out = append(out, p)
		}
	}
	return out
}

// linkCases are the shapes a symbolic link at one of init's paths can have. make puts the
// link at p. For a file init shares with other writers the link is followed in the cases
// that name where the change lands (real, from the repository root) and refused in the
// others, for the reason given. For a file that is init's as a whole it is refused in
// every case.
var linkCases = []struct {
	name string
	make func(t *testing.T, top, dir, p string) (real string)
	why  string
}{
	{
		name: "to a regular file of its own extension",
		make: func(t *testing.T, top, dir, p string) string {
			real := "docs/shared" + path.Ext(p)
			write(t, dir, real, body(p), 0o644)
			link(t, dir, up(p)+real, p)
			return real
		},
	},
	{
		name: "a chain of two links",
		make: func(t *testing.T, top, dir, p string) string {
			real := "docs/real" + path.Ext(p)
			write(t, dir, real, body(p), 0o644)
			link(t, dir, "real"+path.Ext(p), "docs/hop"+path.Ext(p))
			link(t, dir, up(p)+"docs/hop"+path.Ext(p), p)
			return real
		},
	},
	{
		name: "through a linked directory to a file it may write",
		make: func(t *testing.T, top, dir, p string) string {
			real := "docs/deep/file" + path.Ext(p)
			write(t, dir, real, body(p), 0o644)
			link(t, dir, "docs/deep", "via")
			// The way back up is taken from where the directory link leads, as the
			// operating system takes it: via/../docs is docs/docs, not docs.
			link(t, dir, up(p)+"via/../deep/file"+path.Ext(p), p)
			return real
		},
	},
	{
		name: "to a file under .git",
		make: func(t *testing.T, top, dir, p string) string {
			write(t, dir, ".git/info/target"+path.Ext(p), body(p), 0o644)
			link(t, dir, up(p)+".git/info/target"+path.Ext(p), p)
			return ""
		},
		why: "inside version-control metadata (.git)",
	},
	{
		name: "through a linked directory into .git",
		make: func(t *testing.T, top, dir, p string) string {
			write(t, dir, ".git/info/target"+path.Ext(p), body(p), 0o644)
			link(t, dir, ".git/info", "meta")
			link(t, dir, up(p)+"meta/target"+path.Ext(p), p)
			return ""
		},
		why: "inside version-control metadata (.git)",
	},
	{
		name: "to a hook under .git that does not exist yet",
		make: func(t *testing.T, top, dir, p string) string {
			link(t, dir, up(p)+".git/hooks/post-checkout", p)
			return ""
		},
		why: "does not exist",
	},
	{
		name: "to an executable",
		make: func(t *testing.T, top, dir, p string) string {
			write(t, dir, "bin/run"+path.Ext(p), body(p), 0o755)
			link(t, dir, up(p)+"bin/run"+path.Ext(p), p)
			return ""
		},
		why: "which is executable",
	},
	{
		name: "to a file only its group may execute",
		make: func(t *testing.T, top, dir, p string) string {
			write(t, dir, "bin/group"+path.Ext(p), body(p), 0o654)
			link(t, dir, up(p)+"bin/group"+path.Ext(p), p)
			return ""
		},
		why: "which is executable",
	},
	{
		name: "to a different extension",
		make: func(t *testing.T, top, dir, p string) string {
			write(t, dir, "ci/deploy.sh", body(p), 0o644)
			link(t, dir, up(p)+"ci/deploy.sh", p)
			return ""
		},
		why: "a file of another type",
	},
	{
		name: "to a file without an extension",
		make: func(t *testing.T, top, dir, p string) string {
			write(t, dir, "Makefile", body(p), 0o644)
			link(t, dir, up(p)+"Makefile", p)
			return ""
		},
		why: "a file of another type",
	},
	{
		name: "out of the root by a relative link",
		make: func(t *testing.T, top, dir, p string) string {
			link(t, dir, up(p)+"../outside/notes.md", p)
			return ""
		},
		why: "leads out of the repository",
	},
	{
		name: "out of the root by an absolute link",
		make: func(t *testing.T, top, dir, p string) string {
			link(t, dir, filepath.Join(top, "outside", "settings.json"), p)
			return ""
		},
		why: "absolute link",
	},
	{
		name: "out of the root through a linked directory",
		make: func(t *testing.T, top, dir, p string) string {
			link(t, dir, "../outside", "elsewhere")
			link(t, dir, up(p)+"elsewhere/notes.md", p)
			return ""
		},
		why: "leads out of the repository",
	},
	{
		name: "dangling",
		make: func(t *testing.T, top, dir, p string) string {
			link(t, dir, up(p)+"nowhere/at/all"+path.Ext(p), p)
			return ""
		},
		why: "does not exist",
	},
	{
		name: "dangling in a directory that is there",
		make: func(t *testing.T, top, dir, p string) string {
			write(t, dir, "docs/keep", "", 0o644)
			link(t, dir, up(p)+"docs/new"+path.Ext(p), p)
			return ""
		},
		why: "does not exist",
	},
	{
		name: "a loop",
		make: func(t *testing.T, top, dir, p string) string {
			link(t, dir, up(p)+"round"+path.Ext(p), p)
			link(t, dir, p, "round"+path.Ext(p))
			return ""
		},
		why: "too many symbolic links",
	},
	{
		name: "to itself",
		make: func(t *testing.T, top, dir, p string) string {
			link(t, dir, path.Base(p), p)
			return ""
		},
		why: "too many symbolic links",
	},
	{
		name: "to a directory",
		make: func(t *testing.T, top, dir, p string) string {
			write(t, dir, "docs/dir"+path.Ext(p)+"/keep", "", 0o644)
			link(t, dir, up(p)+"docs/dir"+path.Ext(p), p)
			return ""
		},
		why: "not a regular file",
	},
	{
		name: "to the repository's own directory",
		make: func(t *testing.T, top, dir, p string) string {
			link(t, dir, up(p)+".", p)
			return ""
		},
		why: "not a regular file",
	},
}

// afterInstall runs the checks that every link test shares once the first install has
// been looked at: a second install changes nothing and reports the same, and removal
// gives back the tree as it was, links and all.
func afterInstall(t *testing.T, top, dir string, before map[string]string, first api.InitResult, skipped ...string) {
	t.Helper()
	installed := tree(t, top)
	second := install(t, Options{Root: dir})
	for _, a := range second.Actions {
		switch {
		case a.Action == ActionSkipped:
			if action(t, first, a.Path) != a {
				t.Errorf("second install: %s is skipped with another note: %q", a.Path, a.Note)
			}
		case a.Action != ActionUnchanged:
			t.Errorf("second install: %s reported as %q", a.Path, a.Action)
		}
	}
	sameTree(t, "after the second install", tree(t, top), installed)

	res := remove(t, Options{Root: dir})
	for _, p := range skipped {
		if a := action(t, res, p); a.Action != ActionSkipped || !strings.Contains(a.Note, "symbolic link") {
			t.Errorf("remove reports %s as %+v, want skipped because of the link", p, a)
		}
	}
	sameTree(t, "after remove", tree(t, top), before)
}

// A path that is init's as a whole is never read or written through a link, wherever the
// link leads: the path is skipped and reported, with the reason, and the rest is set up.
func TestOwnedPathsAreNotWrittenThroughALink(t *testing.T) {
	for _, p := range ownedFiles {
		for _, tc := range linkCases {
			t.Run(p+"/"+tc.name, func(t *testing.T) {
				t.Parallel() // each case has a world of its own
				top, dir := world(t)
				tc.make(t, top, dir, p)
				before := tree(t, top)

				res := install(t, Options{Root: dir})
				a := action(t, res, p)
				if a.Action != ActionSkipped || !strings.HasPrefix(a.Note, "the path is a symbolic link, and this file is never written through one") {
					t.Errorf("%s reported as %+v, want skipped because the path is a link", p, a)
				}
				if !strings.HasSuffix(a.Note, "run `tq init` again") {
					t.Errorf("the note does not say what to do: %q", a.Note)
				}
				// Everything else is written; the path and what the link leads to are not.
				after := tree(t, top)
				sameList(t, "files that differ after install", changed(before, after), in(without(initFiles, p)...))
				for _, other := range res.Actions {
					if other.Path != p && other.Action != ActionCreated {
						t.Errorf("%s reported as %q; one skipped path should not hold up the rest", other.Path, other.Action)
					}
				}
				afterInstall(t, top, dir, before, res, p)
			})
		}
	}
}

// The same holds when the link is one of the path's directories, inside the repository
// or out of it: nothing is written through a linked directory, for a file of ours or for
// one init shares, and nothing is removed through one.
func TestNothingIsWrittenThroughALinkedDirectory(t *testing.T) {
	tests := []struct {
		name   string
		link   string // the directory that is a link
		target string // what the link says; "" means the directory outside the repository
		real   string // the directory it leads to, when that is inside the repository
	}{
		{name: ".claude, inside the repository", link: ".claude", target: "config/claude", real: "config/claude"},
		{name: ".claude, out of the repository", link: ".claude"},
		{name: ".codex, inside the repository", link: ".codex", target: "config/codex", real: "config/codex"},
		{name: ".codex, out of the repository", link: ".codex"},
		{name: ".agents, out of the repository", link: ".agents"},
		{name: ".agents/skills, inside the repository", link: ".agents/skills", target: "../shared/skills", real: "shared/skills"},
		{name: ".claude/skills, out of the repository", link: ".claude/skills"},
		{name: ".codex/rules, out of the repository", link: ".codex/rules"},
		// One skill directory for both harnesses: the skill is written once, at its
		// real path, and Claude Code reads it through the link.
		{name: "the skill directory of one harness linked to the other's", link: ".claude/skills/tq", target: "../../.agents/skills/tq", real: ".agents/skills/tq"},
		{name: ".codex linked into .git", link: ".codex", target: ".git/info", real: ".git/info"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			top, dir := world(t)
			target := tt.target
			if target == "" {
				target = filepath.Join(top, "outside")
			}
			if tt.real != "" {
				// The directory holds something of its owner's. (An empty one that init
				// then writes into is pruned again by --remove, like any directory left
				// empty; that is not what this test is about.)
				write(t, dir, tt.real+"/README", "the team's\n", 0o644)
			}
			link(t, dir, target, tt.link)
			before := tree(t, top)
			behind := under(initFiles, tt.link)
			if len(behind) == 0 {
				t.Fatal("the test names a directory that none of init's paths goes through")
			}

			res := install(t, Options{Root: dir})
			for _, p := range behind {
				a := action(t, res, p)
				if a.Action != ActionSkipped || !strings.HasPrefix(a.Note, "the directory "+tt.link+" on its path is a symbolic link, and nothing is written through a linked directory") {
					t.Errorf("%s reported as %+v, want skipped because %s is a link", p, a, tt.link)
				}
			}
			// A file init shares gets the text to add by hand; a file of its own, what to do.
			if a, ok := actions(res)[".claude/settings.json"]; ok && a == ActionSkipped {
				if note := action(t, res, ".claude/settings.json").Note; !strings.HasSuffix(note, ":\n"+strings.TrimSuffix(claudeSettingsNew, "\n")) {
					t.Errorf("the settings file's note does not end with the entries to add by hand:\n%s", note)
				}
			}
			if a, ok := actions(res)[".codex/hooks.json"]; ok && a == ActionSkipped {
				if note := action(t, res, ".codex/hooks.json").Note; !strings.HasSuffix(note, ":\n"+strings.TrimSuffix(codexHooksNew, "\n")) {
					t.Errorf("the hooks file's note does not end with the entries to add by hand:\n%s", note)
				}
			}
			after := tree(t, top)
			sameList(t, "files that differ after install", changed(before, after), in(without(initFiles, behind...)...))
			afterInstall(t, top, dir, before, res, behind...)
		})
	}
}

// What a shared file holds once init has merged into what body gives.
func merged(p string) string {
	switch p {
	case ".claude/settings.json":
		return claudeSettingsNew
	case ".codex/hooks.json":
		return codexHooksNew
	}
	return "# Notes\n\n" + AgentsBlock() + "\n"
}

// What init gives a person to add by hand to a shared file it does not write.
func snippet(p string) string {
	switch p {
	case ".claude/settings.json":
		return strings.TrimSuffix(claudeSettingsNew, "\n")
	case ".codex/hooks.json":
		return strings.TrimSuffix(codexHooksNew, "\n")
	}
	return AgentsBlock()
}

// The three files init shares with other writers may be links. A link is followed only
// when it leads to a regular, non-executable file of the same extension, inside the
// repository and outside version-control metadata; the change is then made to that file
// and the link stays a link. Any other link is left alone, with the snippet to add by
// hand, and nothing behind it changes.
func TestSharedFilesFollowOnlyLinksTheyMayWriteThrough(t *testing.T) {
	for _, p := range sharedFiles {
		for _, tc := range linkCases {
			t.Run(p+"/"+tc.name, func(t *testing.T) {
				t.Parallel() // each case has a world of its own
				top, dir := world(t)
				real := tc.make(t, top, dir, p)
				before := tree(t, top)

				res := install(t, Options{Root: dir})
				a := action(t, res, p)
				after := tree(t, top)
				if at := in(p)[0]; after[at] != before[at] || !strings.HasPrefix(after[at], "-> ") {
					t.Errorf("%s is no longer the link it was: %q, before %q", p, after[at], before[at])
				}
				for _, other := range res.Actions {
					if other.Path != p && other.Action != ActionCreated {
						t.Errorf("%s reported as %q; a link at one file should not hold up the rest", other.Path, other.Action)
					}
				}

				if real == "" {
					want := "the path is a symbolic link that was not followed ("
					if a.Action != ActionSkipped || !strings.HasPrefix(a.Note, want) || !strings.Contains(a.Note, tc.why) {
						t.Errorf("%s reported as %+v\nwant skipped, with the reason %q", p, a, tc.why)
					}
					if !strings.HasSuffix(a.Note, "To finish by hand, merge this into the file the path should lead to:\n"+snippet(p)) {
						t.Errorf("the note does not end with the snippet to add by hand:\n%s", a.Note)
					}
					sameList(t, "files that differ after install", changed(before, after), in(without(initFiles, p)...))
					afterInstall(t, top, dir, before, res, p)
					return
				}

				if a.Action != ActionUpdated || a.Note != "the path is a symbolic link; the change was made to "+real {
					t.Errorf("%s reported as %+v, want updated with a note naming %s", p, a, real)
				}
				if got := after[in(real)[0]]; got != merged(p) {
					t.Errorf("%s:\n%s\nwant:\n%s", real, got, merged(p))
				}
				sameList(t, "files that differ after install", changed(before, after), in(append(without(initFiles, p), real)...))
				// The file keeps its mode: it was not executable and must not become so.
				if info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(real))); err != nil || info.Mode().Perm() != 0o644 {
					t.Errorf("%s after the change: %v, %v", real, info, err)
				}

				again := action(t, install(t, Options{Root: dir}), p)
				if again.Action != ActionUnchanged || again.Note != "" {
					t.Errorf("second install reports %+v", again)
				}
				sameTree(t, "after the second install", tree(t, top), after)

				// The file behind the link was someone's before init came: removal
				// takes init's part out of it and leaves the file, and the link.
				removed := remove(t, Options{Root: dir})
				if got := action(t, removed, p); got.Action != ActionUpdated || !strings.Contains(got.Note, real) {
					t.Errorf("remove reports %s as %+v, want updated", p, got)
				}
				sameTree(t, "after remove", tree(t, top), before)
			})
		}
	}
}

// The allowed case that the rule exists for: AGENTS.md and CLAUDE.md linked together, so
// that both harnesses read one text.
func TestAgentsLinkedToClaudeFile(t *testing.T) {
	const text = "# Project\n\nUse tabs.\n"
	for _, target := range []string{"CLAUDE.md", "./CLAUDE.md", "docs/../CLAUDE.md"} {
		top, dir := world(t)
		write(t, dir, "CLAUDE.md", text, 0o640)
		write(t, dir, "docs/keep", "", 0o644)
		link(t, dir, target, "AGENTS.md")
		before := tree(t, top)

		res := install(t, Options{Root: dir})
		if a := action(t, res, "AGENTS.md"); a.Action != ActionUpdated || a.Note != "the path is a symbolic link; the change was made to CLAUDE.md" {
			t.Errorf("%s: AGENTS.md reported as %+v", target, a)
		}
		after := tree(t, top)
		if after["repo/AGENTS.md"] != "-> "+target || after["repo/CLAUDE.md"] != text+"\n"+AgentsBlock()+"\n" {
			t.Errorf("%s: AGENTS.md is %q and CLAUDE.md is\n%s", target, after["repo/AGENTS.md"], after["repo/CLAUDE.md"])
		}
		info, err := os.Lstat(filepath.Join(dir, "AGENTS.md"))
		if err != nil || info.Mode()&fs.ModeSymlink == 0 {
			t.Errorf("%s: AGENTS.md was replaced by a plain file: %v, %v", target, info, err)
		}
		if info, err := os.Stat(filepath.Join(dir, "CLAUDE.md")); err != nil || info.Mode().Perm() != 0o640 {
			t.Errorf("%s: CLAUDE.md lost its mode: %v, %v", target, info, err)
		}
		sameList(t, "files that differ after install", changed(before, after), in(append(without(initFiles, "AGENTS.md"), "CLAUDE.md")...))
		for name := range after {
			if strings.Contains(name, ".tmp-") {
				t.Errorf("temporary file left behind: %s", name)
			}
		}

		remove(t, Options{Root: dir})
		sameTree(t, "after remove", tree(t, top), before)
	}

	// A file behind the link that held nothing else is left, empty: it is not init's to delete.
	top, dir := world(t)
	write(t, dir, "CLAUDE.md", "", 0o644)
	link(t, dir, "CLAUDE.md", "AGENTS.md")
	before := tree(t, top)
	install(t, Options{Root: dir})
	res := remove(t, Options{Root: dir})
	if a := action(t, res, "AGENTS.md"); a.Action != ActionUpdated {
		t.Errorf("remove reports AGENTS.md as %+v, want updated", a)
	}
	sameTree(t, "after remove", tree(t, top), before)
}

// A settings file that a team keeps elsewhere and links into place is merged into like
// any other: every byte of theirs stays, ours go in after it, and removal gives the file
// back as it was.
func TestSettingsLinkedToAFileWithContent(t *testing.T) {
	tests := []struct {
		at, target, real string
		before, after    string
	}{
		{".claude/settings.json", "../config/claude.json", "config/claude.json", claudeSettingsBefore, claudeSettingsAfter},
		{".claude/settings.json", "settings.shared.json", ".claude/settings.shared.json", claudeSettingsBefore, claudeSettingsAfter},
	}
	for _, tt := range tests {
		top, dir := world(t)
		write(t, dir, tt.real, tt.before, 0o600)
		link(t, dir, tt.target, tt.at)
		before := tree(t, top)

		res := install(t, Options{Root: dir})
		if a := action(t, res, tt.at); a.Action != ActionUpdated || a.Note != "the path is a symbolic link; the change was made to "+tt.real {
			t.Errorf("%s reported as %+v", tt.at, a)
		}
		after := tree(t, top)
		if got := after[in(tt.real)[0]]; got != tt.after {
			t.Errorf("%s:\n%s\nwant:\n%s", tt.real, got, tt.after)
		}
		if got := after[in(tt.at)[0]]; got != "-> "+tt.target {
			t.Errorf("%s is %q, want the link it was", tt.at, got)
		}
		if info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(tt.real))); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("%s lost its mode: %v, %v", tt.real, info, err)
		}
		afterInstall(t, top, dir, before, res)
	}

	// Codex hooks, kept elsewhere with hooks of the team's own.
	top, dir := world(t)
	write(t, dir, "shared/hooks.json", codexHooksBefore, 0o644)
	link(t, dir, "../shared/hooks.json", ".codex/hooks.json")
	before := tree(t, top)
	res := install(t, Options{Root: dir, Harnesses: []Harness{Codex}})
	doc := decode(t, readFile(t, dir, "shared/hooks.json"))
	if cmd := dig(t, doc, "hooks", "SessionStart", 1, "hooks", 0, "command"); cmd != hookCommand(hookStart, Codex) {
		t.Errorf("our SessionStart hook is not in the file behind the link: %v", cmd)
	}
	if a := action(t, res, ".codex/hooks.json"); a.Action != ActionUpdated {
		t.Errorf(".codex/hooks.json reported as %+v, want updated", a)
	}
	remove(t, Options{Root: dir, Harnesses: []Harness{Codex}})
	sameTree(t, "after remove", tree(t, top), before)
}

// Version-control metadata is recognised under each of its names, in any spelling of
// the case, and wherever in the repository it lies.
func TestLinksIntoVersionControlMetadata(t *testing.T) {
	for _, meta := range []string{".git", ".hg", ".svn", ".jj", ".GIT", ".Git", "vendor/lib/.git", "sub/.hg", "vendor/lib/.GIT", "sub/.Svn", "sub/.JJ"} {
		t.Run(meta, func(t *testing.T) {
			top, dir := world(t)
			write(t, dir, meta+"/notes.md", "kept by the version-control system\n", 0o644)
			link(t, dir, meta+"/notes.md", "AGENTS.md")
			before := tree(t, top)
			res := install(t, Options{Root: dir})
			a := action(t, res, "AGENTS.md")
			if a.Action != ActionSkipped || !strings.Contains(a.Note, "inside version-control metadata (") {
				t.Errorf("AGENTS.md reported as %+v, want skipped as a link into version-control metadata", a)
			}
			sameList(t, "files that differ after install", changed(before, tree(t, top)), in(without(initFiles, "AGENTS.md")...))
			afterInstall(t, top, dir, before, res, "AGENTS.md")
		})
	}

	// The metadata directory is what .git is, also when .git is a link to a directory
	// that goes by another name: a path to that directory is a path into the metadata,
	// whether it is spelt through the link or not.
	for _, target := range []string{".git/info/notes.md", "gitdir/info/notes.md", "gitdir/notes.md"} {
		top := t.TempDir()
		dir := filepath.Join(top, "repo")
		write(t, dir, "gitdir/info/notes.md", "kept by the version-control system\n", 0o644)
		write(t, dir, "gitdir/notes.md", "kept by the version-control system\n", 0o644)
		link(t, dir, "gitdir", ".git")
		link(t, dir, target, "AGENTS.md")
		before := tree(t, top)
		res := install(t, Options{Root: dir})
		if a := action(t, res, "AGENTS.md"); a.Action != ActionSkipped || !strings.Contains(a.Note, "inside version-control metadata (.git)") {
			t.Errorf("AGENTS.md -> %s reported as %+v, want skipped as a link into version-control metadata", target, a)
		}
		sameList(t, "files that differ after install", changed(before, tree(t, top)), in(without(initFiles, "AGENTS.md")...))
		afterInstall(t, top, dir, before, res, "AGENTS.md")
	}

	// A name that only looks alike is an ordinary directory.
	for _, dirName := range []string{".github", "git", ".gitx", "x.git"} {
		top, dir := world(t)
		write(t, dir, dirName+"/notes.md", "# Notes\n", 0o644)
		link(t, dir, dirName+"/notes.md", "AGENTS.md")
		before := tree(t, top)
		res := install(t, Options{Root: dir})
		if a := action(t, res, "AGENTS.md"); a.Action != ActionUpdated {
			t.Errorf("%s: AGENTS.md reported as %+v, want updated", dirName, a)
		}
		remove(t, Options{Root: dir})
		sameTree(t, dirName+": after remove", tree(t, top), before)
	}
}

// Where a path leads is worked out the way the operating system does it: one component
// at a time, with ".." taken from where a linked directory leads, never out of the
// repository, and never past a file.
func TestResolve(t *testing.T) {
	top, dir := world(t)
	write(t, dir, "docs/deep/file.md", "x\n", 0o644)
	write(t, dir, "docs/notes.md", "x\n", 0o644)
	write(t, dir, "CLAUDE.md", "x\n", 0o644)
	link(t, dir, "docs/deep", "via")           // a directory link
	link(t, dir, "../outside", "out")          // a directory link out of the repository
	link(t, dir, "notes.md", "docs/latest.md") // a file link
	link(t, dir, "loop-b", "loop-a")
	link(t, dir, "loop-a", "loop-b")
	link(t, dir, filepath.Join(top, "repo", "CLAUDE.md"), "absolute.md")
	link(t, dir, "nowhere/x.md", "dangling.md")
	r, err := start(Options{Root: dir}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer r.root.Close()

	tests := []struct {
		path string
		want string // where it leads
		err  string // or why it leads nowhere; "missing" keeps the path it would lead to
	}{
		{path: "CLAUDE.md", want: "CLAUDE.md"},
		{path: "./docs//notes.md", want: "docs/notes.md"},
		{path: "docs/../CLAUDE.md", want: "CLAUDE.md"},
		{path: "docs/latest.md", want: "docs/notes.md"},
		{path: "via/file.md", want: "docs/deep/file.md"},
		// ".." after a linked directory is the parent of where the link leads.
		{path: "via/../notes.md", want: "docs/notes.md"},
		{path: "via/../../CLAUDE.md", want: "CLAUDE.md"},
		{path: "docs", want: "docs"},
		{path: ".", want: ""},
		{path: "docs/..", want: ""},
		{path: "..", err: "out of the repository"},
		{path: "docs/../../repo/CLAUDE.md", err: "out of the repository"},
		{path: "via/../../../outside/notes.md", err: "out of the repository"},
		{path: "out/notes.md", err: "out of the repository"},
		{path: "absolute.md", err: "absolute link"},
		{path: "loop-a", err: "too many symbolic links"},
		{path: "missing.md", want: "missing.md", err: "missing"},
		{path: "docs/new/deeper/x.md", want: "docs/new/deeper/x.md", err: "missing"},
		{path: "dangling.md", want: "nowhere/x.md", err: "missing"},
		{path: "missing/../CLAUDE.md", err: "missing"},
		// Nothing leads on from a file.
		{path: "CLAUDE.md/", err: "not a directory"},
		{path: "CLAUDE.md/.", err: "not a directory"},
		{path: "CLAUDE.md/../docs/notes.md", err: "not a directory"},
		{path: "docs/latest.md/x", err: "not a directory"},
	}
	for _, tt := range tests {
		got, err := r.resolve(tt.path)
		switch {
		case tt.err == "":
			if err != nil || got != tt.want {
				t.Errorf("resolve(%q) = %q, %v; want %q", tt.path, got, err, tt.want)
			}
		case tt.err == "missing":
			if !errors.Is(err, fs.ErrNotExist) || got != tt.want {
				t.Errorf("resolve(%q) = %q, %v; want %q and that nothing is there", tt.path, got, err, tt.want)
			}
		default:
			if err == nil || got != "" || !strings.Contains(err.Error(), tt.err) {
				t.Errorf("resolve(%q) = %q, %v; want the error %q", tt.path, got, err, tt.err)
			}
		}
	}
}

// Version-control metadata is found by name, in any case, anywhere in a path; and where
// the file system knows the repository's own metadata directory under a second name, by
// what the directory is, not by how it is spelt.
func TestMetadataDirectory(t *testing.T) {
	for p, want := range map[string]string{
		".git/config": ".git", "a/.HG/x": "a/.HG", ".svn": ".svn", "a/b/.jj/c/d": "a/b/.jj", ".Git/hooks/pre-commit": ".Git",
		"docs/notes.md": "", ".github/x.md": "", "git/x": "", ".gitignore": "", "a.git/x": "", ".git2/x": "",
	} {
		if got := metadataByName(p); got != want {
			t.Errorf("metadataByName(%q) = %q, want %q", p, got, want)
		}
	}

	_, dir := world(t)
	const alias = ".GIT"
	real, err1 := os.Stat(filepath.Join(dir, ".git"))
	other, err2 := os.Stat(filepath.Join(dir, alias))
	if err1 != nil || err2 != nil || !os.SameFile(real, other) {
		t.Skip("this file system knows .git under one name only")
	}
	r, err := start(Options{Root: dir}, false)
	if err != nil {
		t.Fatal(err)
	}
	defer r.root.Close()
	if got := r.metadataByIdentity(alias + "/info/notes.md"); got != ".git" {
		t.Errorf("a path through %s is found in %q, want .git", alias, got)
	}
	if got := r.metadataByIdentity("docs/notes.md"); got != "" {
		t.Errorf("docs/notes.md is found in %q", got)
	}
}

// A link from one of the shared files to a file init sets up under its own name would
// have two plans write one file. The link is left alone, on the first run and on every
// later one, whether or not the file it leads to exists yet.
func TestLinkToAnotherOfInitsFiles(t *testing.T) {
	tests := []struct {
		at, target, real string
	}{
		{"AGENTS.md", ".agents/skills/tq/SKILL.md", ".agents/skills/tq/SKILL.md"},
		{"AGENTS.md", ".claude/skills/tq/SKILL.md", ".claude/skills/tq/SKILL.md"},
		{".claude/settings.json", "../.codex/hooks.json", ".codex/hooks.json"},
		{".codex/hooks.json", "../.claude/settings.json", ".claude/settings.json"},
	}
	for _, tt := range tests {
		t.Run(tt.at+" to "+tt.real, func(t *testing.T) {
			top, dir := world(t)
			link(t, dir, tt.target, tt.at)
			before := tree(t, top)
			res := install(t, Options{Root: dir})
			a := action(t, res, tt.at)
			if a.Action != ActionSkipped || !strings.Contains(a.Note, "it leads to "+tt.real+", which is set up under its own name") {
				t.Errorf("%s reported as %+v", tt.at, a)
			}
			if got := actions(res)[tt.real]; got != ActionCreated {
				t.Errorf("%s reported as %q, want created", tt.real, got)
			}
			after := tree(t, top)
			sameList(t, "files that differ after install", changed(before, after), in(without(initFiles, tt.at)...))
			afterInstall(t, top, dir, before, res, tt.at)
		})
	}

	// Two of the shared files linked to one file of someone's: the first is followed, and
	// the second is left alone instead of overwriting what the first one wrote.
	top, dir := world(t)
	write(t, dir, "shared/harness.json", "{}\n", 0o644)
	link(t, dir, "../shared/harness.json", ".claude/settings.json")
	link(t, dir, "../shared/harness.json", ".codex/hooks.json")
	before := tree(t, top)
	res := install(t, Options{Root: dir})
	if a := action(t, res, ".claude/settings.json"); a.Action != ActionUpdated {
		t.Errorf(".claude/settings.json reported as %+v, want updated", a)
	}
	if a := action(t, res, ".codex/hooks.json"); a.Action != ActionSkipped || !strings.Contains(a.Note, "the file that is already set up as .claude/settings.json") {
		t.Errorf(".codex/hooks.json reported as %+v, want skipped as the second link to one file", a)
	}
	if got := readFile(t, dir, "shared/harness.json"); got != claudeSettingsNew {
		t.Errorf("shared/harness.json:\n%s", got)
	}
	afterInstall(t, top, dir, before, res, ".codex/hooks.json")
}

// --remove applies the same test before it edits or deletes anything. Here the files
// behind the links hold exactly what init writes, as if someone had put it there: it
// stays, to the byte, because init would not have written through these links.
func TestRemoveDoesNotGoThroughLinksEither(t *testing.T) {
	agents := "# Notes\n\n" + AgentsBlock() + "\n"
	tests := []struct {
		name    string
		setup   func(t *testing.T, top, dir string)
		skipped []string
	}{
		{
			name: "AGENTS.md linked into .git",
			setup: func(t *testing.T, top, dir string) {
				write(t, dir, ".git/info/agents.md", agents, 0o644)
				link(t, dir, ".git/info/agents.md", "AGENTS.md")
			},
			skipped: []string{"AGENTS.md"},
		},
		{
			name: "AGENTS.md linked out of the repository",
			setup: func(t *testing.T, top, dir string) {
				write(t, top, "outside/agents.md", agents, 0o644)
				link(t, dir, "../outside/agents.md", "AGENTS.md")
			},
			skipped: []string{"AGENTS.md"},
		},
		{
			name: "AGENTS.md linked to a script",
			setup: func(t *testing.T, top, dir string) {
				write(t, dir, "bin/agents.md", agents, 0o755)
				link(t, dir, "bin/agents.md", "AGENTS.md")
			},
			skipped: []string{"AGENTS.md"},
		},
		{
			name: "settings linked to an executable",
			setup: func(t *testing.T, top, dir string) {
				write(t, dir, "bin/settings.json", claudeSettingsNew, 0o755)
				link(t, dir, "../bin/settings.json", ".claude/settings.json")
			},
			skipped: []string{".claude/settings.json"},
		},
		{
			name: "settings linked to a file of another type",
			setup: func(t *testing.T, top, dir string) {
				write(t, dir, "config/settings.yaml", claudeSettingsNew, 0o644)
				link(t, dir, "../config/settings.yaml", ".claude/settings.json")
			},
			skipped: []string{".claude/settings.json"},
		},
		{
			name: "hooks linked out of the repository",
			setup: func(t *testing.T, top, dir string) {
				write(t, top, "outside/hooks.json", codexHooksNew, 0o644)
				link(t, dir, filepath.Join(top, "outside", "hooks.json"), ".codex/hooks.json")
			},
			skipped: []string{".codex/hooks.json"},
		},
		{
			name: "the Codex directory linked to one that holds a whole setup",
			setup: func(t *testing.T, top, dir string) {
				write(t, dir, "config/codex/hooks.json", codexHooksNew, 0o644)
				write(t, dir, "config/codex/rules/tq.rules", rulesText(), 0o644)
				link(t, dir, "config/codex", ".codex")
			},
			skipped: []string{".codex/hooks.json", ".codex/rules/tq.rules"},
		},
		{
			name: "the Claude Code directory linked out of the repository to one that holds a whole setup",
			setup: func(t *testing.T, top, dir string) {
				write(t, top, "outside/claude/settings.json", claudeSettingsNew, 0o644)
				write(t, top, "outside/claude/skills/tq/SKILL.md", SkillText(), 0o644)
				link(t, dir, "../outside/claude", ".claude")
			},
			skipped: []string{".claude/skills/tq/SKILL.md", ".claude/settings.json"},
		},
		{
			name: "a skill file that is a link to the skill",
			setup: func(t *testing.T, top, dir string) {
				write(t, dir, "docs/skill.md", SkillText(), 0o644)
				link(t, dir, "../../../docs/skill.md", ".agents/skills/tq/SKILL.md")
			},
			skipped: []string{".agents/skills/tq/SKILL.md"},
		},
		{
			name: "a rule file that is a link to a rule file",
			setup: func(t *testing.T, top, dir string) {
				write(t, dir, "config/tq.rules", rulesText(), 0o644)
				link(t, dir, "../../config/tq.rules", ".codex/rules/tq.rules")
			},
			skipped: []string{".codex/rules/tq.rules"},
		},
		{
			name: "a project file that is a link to a project file",
			setup: func(t *testing.T, top, dir string) {
				write(t, dir, "config/project.toml", "project = \"team-backlog\"\n", 0o644)
				link(t, dir, "config/project.toml", ".tq.toml")
			},
			skipped: []string{".tq.toml"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			top, dir := world(t)
			tt.setup(t, top, dir)
			before := tree(t, top)
			res := remove(t, Options{Root: dir})
			for _, p := range tt.skipped {
				a := action(t, res, p)
				if a.Action != ActionSkipped || !strings.Contains(a.Note, "symbolic link") || !strings.Contains(a.Note, "so ") {
					t.Errorf("%s reported as %+v, want skipped because of the link", p, a)
				}
			}
			for _, a := range res.Actions {
				if a.Action != ActionSkipped && a.Action != ActionUnchanged {
					t.Errorf("%s reported as %q; there was nothing remove may touch", a.Path, a.Action)
				}
			}
			sameTree(t, "after remove", tree(t, top), before)
			if len(res.Next) != 0 {
				t.Errorf("a remove that changed nothing leaves next steps: %q", res.Next)
			}
		})
	}
}

// A project file behind a link is neither read nor written, so the run knows no project.
// It says so, sets up what does not depend on the project, and leaves out what is named
// after it: the sandbox paths and the store directory. Once the link is gone, a second
// run completes the setup.
func TestProjectFileThatIsALink(t *testing.T) {
	top, dir := world(t)
	write(t, dir, "config/project.toml", "project = \"team-backlog\"\n", 0o644)
	link(t, dir, "config/project.toml", ".tq.toml")
	data := filepath.Join(top, "data")
	before := tree(t, top)

	res := install(t, Options{Root: dir, DataDir: data})
	if res.Project != "" {
		t.Errorf("the run names project %q, read through the link", res.Project)
	}
	a := action(t, res, ".tq.toml")
	for _, want := range []string{"the path is a symbolic link", "nor read through one", "knows no project", "the sandbox paths, the store directory", "run `tq init` again"} {
		if a.Action != ActionSkipped || !strings.Contains(a.Note, want) {
			t.Errorf(".tq.toml reported as %+v, want skipped with a note that says %q", a, want)
		}
	}
	settings := readFile(t, dir, ".claude/settings.json")
	if keys := topKeys(t, settings); strings.Join(keys, ",") != "hooks,permissions" {
		t.Errorf("settings.json has %v, want the hooks and the allow rules, without sandbox paths for a project nobody named", keys)
	}
	sameList(t, "permissions.allow", strs(t, decode(t, settings), "permissions", "allow"), allowRulesWant)
	if note := action(t, res, ".claude/settings.json").Note; !strings.Contains(note, "the sandbox paths were left out") {
		t.Errorf("the settings file's note does not say what is missing: %q", note)
	}
	if s := action(t, res, data); s.Action != ActionSkipped || !strings.Contains(s.Note, "named after the project") {
		t.Errorf("the data directory reported as %+v, want skipped: no project, no store directory", s)
	}
	if _, err := os.Stat(data); err == nil {
		t.Error("a directory was created in the data directory although the project is not known")
	}
	sameList(t, "files that differ after install", changed(before, tree(t, top)), in(without(initFiles, ".tq.toml")...))

	// With a regular file in the link's place, the next run adds what was left out.
	if err := os.Remove(filepath.Join(dir, ".tq.toml")); err != nil {
		t.Fatal(err)
	}
	res = install(t, Options{Root: dir, DataDir: data})
	if res.Project != "repo-3fa9" {
		t.Errorf("project %q, want a new name for a new project file", res.Project)
	}
	if got := readFile(t, dir, ".claude/settings.json"); got != claudeSettingsNew {
		t.Errorf("settings.json after the second run:\n%s", got)
	}
	if info, err := os.Stat(filepath.Join(data, "repo-3fa9")); err != nil || !info.IsDir() {
		t.Errorf("the store directory was not created: %v", err)
	}
	if got := readFile(t, dir, "config/project.toml"); got != "project = \"team-backlog\"\n" {
		t.Errorf("the file the link led to was changed: %q", got)
	}
}

// The config file of Codex is only read, to see whether the project keeps its hooks
// there. A link at it is followed on the same terms; one that fails them is not read, and
// the hooks file's note says that the check could not be made.
func TestCodexConfigBehindALink(t *testing.T) {
	t.Run("followed to a file init may read", func(t *testing.T) {
		top, dir := world(t)
		write(t, dir, "config/codex.toml", codexInlineHooksConfig, 0o644)
		link(t, dir, "../config/codex.toml", ".codex/config.toml")
		before := tree(t, top)
		res := install(t, Options{Root: dir, Harnesses: []Harness{Codex}})
		if a := action(t, res, ".codex/hooks.json"); a.Action != ActionSkipped || !strings.Contains(a.Note, "already defines hooks") {
			t.Errorf("hooks.json reported as %+v, want skipped because the config file defines hooks", a)
		}
		remove(t, Options{Root: dir, Harnesses: []Harness{Codex}})
		sameTree(t, "after remove", tree(t, top), before)
	})
	t.Run("hooks kept in the config file, and a link at the hooks file", func(t *testing.T) {
		// The hooks are where the project keeps them, so there is nothing to write at
		// the hooks file and the link there, wherever it leads, is not init's concern.
		top, dir := world(t)
		write(t, dir, ".codex/config.toml", codexInlineHooksConfig+"\n"+inlineHooksSnippet(), 0o644)
		link(t, dir, filepath.Join(top, "outside", "settings.json"), ".codex/hooks.json")
		before := tree(t, top)
		res := install(t, Options{Root: dir, Harnesses: []Harness{Codex}})
		if a := action(t, res, ".codex/hooks.json"); a.Action != ActionUnchanged || !strings.Contains(a.Note, "the hooks are defined in .codex/config.toml") {
			t.Errorf("hooks.json reported as %+v, want unchanged: the hooks are in the config file", a)
		}
		res = remove(t, Options{Root: dir, Harnesses: []Harness{Codex}})
		if a := action(t, res, ".codex/hooks.json"); a.Action != ActionSkipped || !strings.Contains(a.Note, "symbolic link") {
			t.Errorf("remove reports hooks.json as %+v, want skipped because of the link", a)
		}
		sameTree(t, "after remove", tree(t, top), before)
	})
	t.Run("not followed out of the repository", func(t *testing.T) {
		top, dir := world(t)
		write(t, top, "outside/codex.toml", codexInlineHooksConfig, 0o644)
		link(t, dir, "../../outside/codex.toml", ".codex/config.toml")
		before := tree(t, top)
		res := install(t, Options{Root: dir, Harnesses: []Harness{Codex}})
		if a := action(t, res, ".codex/hooks.json"); a.Action != ActionCreated || !strings.Contains(a.Note, ".codex/config.toml is a symbolic link that was not followed") {
			t.Errorf("hooks.json reported as %+v, want created with a note that the config file was not checked", a)
		}
		remove(t, Options{Root: dir, Harnesses: []Harness{Codex}})
		sameTree(t, "after remove", tree(t, top), before)
	})
}

// A failure after the file behind a followed link was rewritten puts that file back, and
// the link is a link throughout.
func TestFailureAfterAFollowedLinkIsUndone(t *testing.T) {
	real := renameFile
	t.Cleanup(func() { renameFile = real })
	for failAt := 1; failAt <= 7; failAt++ {
		top, dir := world(t)
		write(t, dir, "config/claude.json", claudeSettingsBefore, 0o600)
		write(t, dir, "CLAUDE.md", "# Project\n", 0o644)
		link(t, dir, "../config/claude.json", ".claude/settings.json")
		link(t, dir, "CLAUDE.md", "AGENTS.md")
		before := tree(t, top)
		calls := 0
		renameFile = func(root *os.Root, from, to string) error {
			if calls++; calls == failAt {
				return &os.LinkError{Op: "rename", Old: from, New: to, Err: errors.New("disk fell over")}
			}
			return real(root, from, to)
		}
		_, err := Install(Options{Root: dir, Rand: suffix()})
		if err == nil {
			t.Fatalf("failing rename %d: no error", failAt)
		}
		if e := apiError(t, err, api.CodeInternal); !strings.Contains(e.Message, "nothing was changed") {
			t.Errorf("failing rename %d: message %s", failAt, e.Message)
		}
		sameTree(t, "after a failure", tree(t, top), before)
		if info, err := os.Stat(filepath.Join(dir, "config/claude.json")); err != nil || info.Mode().Perm() != 0o600 {
			t.Errorf("failing rename %d: the file behind the link lost its mode: %v, %v", failAt, info, err)
		}
	}
	renameFile = real
}

// Writing goes through a temporary file and a rename, and a rename replaces whatever
// stands at its destination, a link included. Planning never asks for a link to be
// written at; this is the second line: when a link stands on a path at the moment of
// writing, the step is refused and the run is undone. Here another process puts a link
// in place after the plan was made.
func TestLinkThatAppearsWhileWriting(t *testing.T) {
	real := renameFile
	t.Cleanup(func() { renameFile = real })
	tests := []struct {
		name  string
		plant func(t *testing.T, top, dir string) // what the other process does
		link  string                              // the link it leaves behind
		path  string                              // the path init then refuses to write
	}{
		{
			name: "at a file",
			plant: func(t *testing.T, top, dir string) {
				link(t, dir, filepath.Join(top, "outside", "notes.md"), "AGENTS.md")
			},
			link: "AGENTS.md", path: "AGENTS.md",
		},
		{
			name: "at a file, to a file that is not there",
			plant: func(t *testing.T, top, dir string) {
				link(t, dir, ".git/hooks/post-checkout", "AGENTS.md")
			},
			link: "AGENTS.md", path: "AGENTS.md",
		},
		{
			name: "at a directory",
			plant: func(t *testing.T, top, dir string) {
				// The directory init made for the rule file is swapped for a link.
				if err := os.RemoveAll(filepath.Join(dir, ".codex/rules")); err != nil {
					t.Fatal(err)
				}
				link(t, dir, filepath.Join(top, "outside"), ".codex/rules")
			},
			link: ".codex/rules", path: ".codex/rules",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			top, dir := world(t)
			before := tree(t, top)
			calls := 0
			renameFile = func(root *os.Root, from, to string) error {
				if calls++; calls == 1 {
					tt.plant(t, top, dir)
				}
				return real(root, from, to)
			}
			defer func() { renameFile = real }()
			_, err := Install(Options{Root: dir, Rand: suffix()})
			if err == nil {
				t.Fatal("no error: init wrote where a link stands")
			}
			e := apiError(t, err, api.CodeConflict)
			if !strings.Contains(e.Message, tt.path) || !strings.Contains(e.Message, "a symbolic link stands on the path now") || !strings.Contains(e.Hints[0], "changed while `tq init` was running") {
				t.Errorf("error: %s / %q", e.Message, e.Hints)
			}
			// Everything init had done is undone. What is left is the other process's
			// link, which is not init's to remove, and nothing behind it was written.
			after := tree(t, top)
			planted := in(tt.link)[0]
			if !strings.HasPrefix(after[planted], "-> ") {
				t.Errorf("%s is %q, want the link the other process made", tt.link, after[planted])
			}
			for name, content := range before {
				if after[name] != content {
					t.Errorf("%s differs after the failed run", name)
				}
			}
			for name := range after {
				// The directories above the planted link stay with it.
				if _, ok := before[name]; !ok && name != planted && !strings.HasPrefix(planted, name) {
					t.Errorf("%s was left behind by the failed run", name)
				}
			}
		})
	}
}

// The same guard, asked directly: a change whose path is a link, or goes through one, is
// refused whether it writes or deletes, and the link and the file behind it stay.
func TestChangesAreRefusedAtALink(t *testing.T) {
	changes := []struct {
		name string
		c    change
	}{
		{"write at a link", change{path: "AGENTS.md", content: []byte("new\n")}},
		{"rewrite at a link", change{path: "AGENTS.md", existed: true, old: []byte("# Project\n"), mode: 0o644, content: []byte("new\n")}},
		{"delete a link", change{path: "AGENTS.md", existed: true, old: []byte("# Project\n"), mode: 0o644, remove: true}},
		{"write through a linked directory", change{path: "linked/new.md", content: []byte("new\n")}},
		{"delete through a linked directory", change{path: "linked/CLAUDE.md", existed: true, old: []byte("# Project\n"), mode: 0o644, remove: true}},
		{"write below a linked directory", change{path: "linked/deeper/new.md", content: []byte("new\n")}},
	}
	for _, tt := range changes {
		t.Run(tt.name, func(t *testing.T) {
			top, dir := world(t)
			write(t, dir, "docs/CLAUDE.md", "# Project\n", 0o644)
			link(t, dir, "docs/CLAUDE.md", "AGENTS.md")
			link(t, dir, "docs", "linked")
			before := tree(t, top)
			root, err := os.OpenRoot(dir)
			if err != nil {
				t.Fatal(err)
			}
			defer root.Close()

			tx := &tx{root: root, changes: []change{tt.c}}
			fe := tx.stage()
			if fe == nil {
				fe = tx.finish()
			}
			if fe == nil || !errors.Is(fe.err, errLinked) {
				t.Fatalf("the change went through: %+v", fe)
			}
			tx.abort()
			sameTree(t, "after the refused change", tree(t, top), before)
		})
	}
}
