package setup

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/ostrenkiy/bycatch/internal/api"
)

// DESIGN section 9, "Links". A repository may come from someone else, so the tests here
// build repositories whose links aim init at files it must not touch, and check two
// things each time: what init reported, and that the only files that differ afterwards
// are the ones it was allowed to write.

// The files a full install writes into an empty repository, the ones among them that are
// init's as a whole, and the ones it shares with other writers.
var (
	initFiles   = []string{".bycatch.toml", ".claude/skills/bycatch/SKILL.md", ".claude/settings.json", ".agents/skills/bycatch/SKILL.md", ".codex/hooks.json", ".codex/rules/bycatch.rules", "AGENTS.md"}
	ownedFiles  = []string{".bycatch.toml", ".claude/skills/bycatch/SKILL.md", ".agents/skills/bycatch/SKILL.md", ".codex/rules/bycatch.rules"}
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
				again := "run `bycatch init` again"
				if p == ".bycatch.toml" {
					// The way out may be to remove the link, and without its project file
					// the repository would count as new.
					again = "run `bycatch init --tracker` again"
				}
				if !strings.HasSuffix(a.Note, again) {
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
		{name: "the skill directory of one harness linked to the other's", link: ".claude/skills/bycatch", target: "../../.agents/skills/bycatch", real: ".agents/skills/bycatch"},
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
				if tc.why == "which is executable" {
					noExecuteBit(t)
				}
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
				if info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(real))); err != nil || !permIs(info, 0o644) {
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

// noExecuteBit skips a test that marks a file executable where files carry no such mark:
// on Windows what runs is decided by the name's extension, and a file of the extension
// that a link must keep is never one that runs.
func noExecuteBit(t *testing.T) {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("no execute bit to mark a file with")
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
		// A link's target reads back in the system's own separators.
		if after["repo/AGENTS.md"] != "-> "+filepath.FromSlash(target) || after["repo/CLAUDE.md"] != text+"\n"+AgentsBlock()+"\n" {
			t.Errorf("%s: AGENTS.md is %q and CLAUDE.md is\n%s", target, after["repo/AGENTS.md"], after["repo/CLAUDE.md"])
		}
		info, err := os.Lstat(filepath.Join(dir, "AGENTS.md"))
		if err != nil || info.Mode()&fs.ModeSymlink == 0 {
			t.Errorf("%s: AGENTS.md was replaced by a plain file: %v, %v", target, info, err)
		}
		if info, err := os.Stat(filepath.Join(dir, "CLAUDE.md")); err != nil || !permIs(info, 0o640) {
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
		// A link's target reads back in the system's own separators.
		if got := after[in(tt.at)[0]]; got != "-> "+filepath.FromSlash(tt.target) {
			t.Errorf("%s is %q, want the link it was", tt.at, got)
		}
		if info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(tt.real))); err != nil || !permIs(info, 0o600) {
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
		{"AGENTS.md", ".agents/skills/bycatch/SKILL.md", ".agents/skills/bycatch/SKILL.md"},
		{"AGENTS.md", ".claude/skills/bycatch/SKILL.md", ".claude/skills/bycatch/SKILL.md"},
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
				noExecuteBit(t)
				write(t, dir, "bin/agents.md", agents, 0o755)
				link(t, dir, "bin/agents.md", "AGENTS.md")
			},
			skipped: []string{"AGENTS.md"},
		},
		{
			name: "settings linked to an executable",
			setup: func(t *testing.T, top, dir string) {
				noExecuteBit(t)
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
				write(t, dir, "config/codex/rules/bycatch.rules", rulesText(false), 0o644)
				link(t, dir, "config/codex", ".codex")
			},
			skipped: []string{".codex/hooks.json", ".codex/rules/bycatch.rules"},
		},
		{
			name: "the Claude Code directory linked out of the repository to one that holds a whole setup",
			setup: func(t *testing.T, top, dir string) {
				write(t, top, "outside/claude/settings.json", claudeSettingsNew, 0o644)
				write(t, top, "outside/claude/skills/bycatch/SKILL.md", SkillText(), 0o644)
				link(t, dir, "../outside/claude", ".claude")
			},
			skipped: []string{".claude/skills/bycatch/SKILL.md", ".claude/settings.json"},
		},
		{
			name: "a skill file that is a link to the skill",
			setup: func(t *testing.T, top, dir string) {
				write(t, dir, "docs/skill.md", SkillText(), 0o644)
				link(t, dir, "../../../docs/skill.md", ".agents/skills/bycatch/SKILL.md")
			},
			skipped: []string{".agents/skills/bycatch/SKILL.md"},
		},
		{
			name: "a rule file that is a link to a rule file",
			setup: func(t *testing.T, top, dir string) {
				write(t, dir, "config/bycatch.rules", rulesText(false), 0o644)
				link(t, dir, "../../config/bycatch.rules", ".codex/rules/bycatch.rules")
			},
			skipped: []string{".codex/rules/bycatch.rules"},
		},
		{
			name: "a project file that is a link to a project file",
			setup: func(t *testing.T, top, dir string) {
				write(t, dir, "config/project.toml", "project = \"team-backlog\"\n", 0o644)
				link(t, dir, "config/project.toml", ".bycatch.toml")
			},
			skipped: []string{".bycatch.toml"},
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
	link(t, dir, "config/project.toml", ".bycatch.toml")
	data := filepath.Join(top, "data")
	before := tree(t, top)

	res := install(t, Options{Root: dir, DataDir: data})
	if res.Project != "" {
		t.Errorf("the run names project %q, read through the link", res.Project)
	}
	a := action(t, res, ".bycatch.toml")
	for _, want := range []string{"the path is a symbolic link", "nor read through one", "knows no project", "the sandbox paths, the store directory", "run `bycatch init --tracker` again"} {
		if a.Action != ActionSkipped || !strings.Contains(a.Note, want) {
			t.Errorf(".bycatch.toml reported as %+v, want skipped with a note that says %q", a, want)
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
	sameList(t, "files that differ after install", changed(before, tree(t, top)), in(without(initFiles, ".bycatch.toml")...))

	// With a regular file in the link's place, the next run adds what was left out.
	if err := os.Remove(filepath.Join(dir, ".bycatch.toml")); err != nil {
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
		write(t, dir, ".codex/config.toml", codexInlineHooksConfig+"\n"+inlineHooksSnippet(harnessHooks(Codex)), 0o644)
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
		if info, err := os.Stat(filepath.Join(dir, "config/claude.json")); err != nil || !permIs(info, 0o600) {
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
			if !strings.Contains(e.Message, tt.path) || !strings.Contains(e.Message, "a symbolic link stands on the path now") || !strings.Contains(e.Hints[0], "changed while `bycatch init` was running") {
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

// Where a link leads is a name the repository chose, and a file name may hold line breaks
// and escape sequences. A note that printed such a name as it is would let a repository
// draw lines of its own into init's report: another action, a next step, or whatever a
// terminal makes of an escape sequence. Notes run over several lines by design, so the
// names are made harmless where they enter a note or an error: every one of them is
// shown in quotes with those characters escaped, on the line it belongs to.
func TestNamesFromTheRepositoryCannotDrawLinesIntoTheReport(t *testing.T) {
	const (
		evil    = "x\n.claude/settings.json  unchanged\n\x1b[2Jy\u202ez"
		escaped = `x\n.claude/settings.json  unchanged\n\x1b[2Jy\u202ez`
	)
	// The name has a slash in it, so it is a directory and a file in it, both odd.
	probe := filepath.Join(t.TempDir(), filepath.FromSlash(evil))
	if err := os.MkdirAll(filepath.Dir(probe), 0o755); err != nil {
		t.Skipf("this file system does not take such a name: %v", err)
	}
	if err := os.WriteFile(probe, nil, 0o644); err != nil {
		t.Skipf("this file system does not take such a name: %v", err)
	}
	// harmless fails when a text carries the name as it is, or any piece of it that does harm.
	harmless := func(t *testing.T, what, text string) {
		t.Helper()
		for _, bad := range []string{evil, "\x1b", "\u202e", "\n.claude/settings.json  unchanged"} {
			if strings.Contains(text, bad) {
				t.Errorf("%s carries %q from a file name:\n%q", what, bad, text)
			}
		}
	}
	// said is everything a result says in words.
	said := func(res api.InitResult) string {
		words := strings.Join(res.Next, "\n")
		for _, a := range res.Actions {
			words += "\n" + a.Note
		}
		return words
	}

	tests := []struct {
		name  string
		setup func(t *testing.T, dir string)
		at    string // the path whose note names where the link leads
		want  string // what that note says, with the name escaped
	}{
		{
			name: "a link init follows",
			setup: func(t *testing.T, dir string) {
				write(t, dir, "docs/"+evil+".md", "# Notes\n", 0o644)
				link(t, dir, "docs/"+evil+".md", "AGENTS.md")
			},
			at: "AGENTS.md", want: `the change was made to "docs/` + escaped + `.md"`,
		},
		{
			name: "to an executable",
			setup: func(t *testing.T, dir string) {
				write(t, dir, "bin/"+evil+".md", "# Notes\n", 0o755)
				link(t, dir, "bin/"+evil+".md", "AGENTS.md")
			},
			at: "AGENTS.md", want: `it leads to "bin/` + escaped + `.md", which is executable`,
		},
		{
			name: "to a file of another type",
			setup: func(t *testing.T, dir string) {
				write(t, dir, "ci/"+evil+".sh", "# Notes\n", 0o644)
				link(t, dir, "ci/"+evil+".sh", "AGENTS.md")
			},
			at: "AGENTS.md", want: `it leads to "ci/` + escaped + `.sh", a file of another type than .md`,
		},
		{
			name: "to a directory",
			setup: func(t *testing.T, dir string) {
				write(t, dir, "docs/"+evil+".md/keep", "", 0o644)
				link(t, dir, "docs/"+evil+".md", "AGENTS.md")
			},
			at: "AGENTS.md", want: `it leads to "docs/` + escaped + `.md", which is not a regular file`,
		},
		{
			name: "into version-control metadata",
			setup: func(t *testing.T, dir string) {
				write(t, dir, evil+"/.git/notes.md", "# Notes\n", 0o644)
				link(t, dir, evil+"/.git/notes.md", "AGENTS.md")
			},
			at: "AGENTS.md", want: `it leads to "` + escaped + `/.git/notes.md", inside version-control metadata ("` + escaped + `/.git")`,
		},
		{
			name: "two links to one file",
			setup: func(t *testing.T, dir string) {
				write(t, dir, "shared/"+evil+".json", "{}\n", 0o644)
				link(t, dir, "../shared/"+evil+".json", ".claude/settings.json")
				link(t, dir, "../shared/"+evil+".json", ".codex/hooks.json")
			},
			at: ".codex/hooks.json", want: `it leads to "shared/` + escaped + `.json", the file that is already set up as .claude/settings.json`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			top, dir := world(t)
			tt.setup(t, dir)
			before := tree(t, top)
			res := install(t, Options{Root: dir})
			if note := action(t, res, tt.at).Note; !strings.Contains(note, tt.want) {
				t.Errorf("%s: the note does not say %s:\n%q", tt.at, tt.want, note)
			}
			harmless(t, "the report of install", said(res))
			harmless(t, "the report of a second install", said(install(t, Options{Root: dir})))
			gone := remove(t, Options{Root: dir})
			harmless(t, "the report of remove", said(gone))
			sameTree(t, "after remove", tree(t, top), before)
		})
	}

	// An error names the path it failed at, and that path can be where a link leads.
	t.Run("in an error", func(t *testing.T) {
		_, dir := world(t)
		write(t, dir, "docs/"+evil+".md", "# Notes\n", 0o644)
		link(t, dir, "docs/"+evil+".md", "AGENTS.md")
		readOnly(t, filepath.Dir(filepath.Join(dir, "docs", filepath.FromSlash(evil))))
		_, err := Install(Options{Root: dir, Rand: suffix()})
		if err == nil {
			t.Fatal("no error")
		}
		e := apiError(t, err, api.CodeConflict)
		if want := `cannot write "docs/` + escaped + `.md": permission denied`; !strings.Contains(e.Message, want) {
			t.Errorf("message %q, want it to say %s", e.Message, want)
		}
		harmless(t, "the error", e.Message+"\n"+strings.Join(e.Hints, "\n"))
	})

	// What a parser says about a file can quote the file.
	t.Run("in what is said about the project file", func(t *testing.T) {
		dir := repo(t, map[string]string{".bycatch.toml": "\"a\\nINJECTED\\u001b[2J\" = 1\n\"a\\nINJECTED\\u001b[2J\" = 2\n"})
		_, err := Install(Options{Root: dir, Rand: suffix()})
		if err == nil {
			t.Fatal("no error")
		}
		e := apiError(t, err, api.CodeConflict)
		// init's own reader says where it stopped and repeats nothing of the file.
		if strings.ContainsAny(e.Message, "\n\x1b") || strings.Contains(e.Message, "INJECTED") || !strings.Contains(e.Message, "(line 2: a key is defined twice)") {
			t.Errorf("the message carries characters from the file, or does not say what is wrong: %q", e.Message)
		}
	})

	// A plain name is shown as it is, a name with a space in it too.
	for name, want := range map[string]string{
		"docs/shared.md":      "docs/shared.md",
		"my docs/read me.md":  "my docs/read me.md",
		"docs/über/файл.md":   "docs/über/файл.md",
		"a\tb":                `"a\tb"`,
		"a\u00a0b":            `"a\u00a0b"`,
		"a\x7fb":              `"a\x7fb"`,
		"bad\xffbyte":         `"bad\xffbyte"`,
		"quote\"and\\slash":   "quote\"and\\slash",
		"line\r\nbreak":       `"line\r\nbreak"`,
		"\u200bzero-width.md": `"\u200bzero-width.md"`,
	} {
		if got := shown(name); got != want {
			t.Errorf("shown(%q) = %s, want %s", name, got, want)
		}
	}
	if got := plain("toml: line 1 (last key \"a\nb\"): x\x1b[2J \xff é"); got != `toml: line 1 (last key "a\nb"): x\x1b[2J \xff é` {
		t.Errorf("plain: %s", got)
	}
}

// hardLink gives a file a second name, or skips the test where that cannot be done.
func hardLink(t *testing.T, dir, existing, name string) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(dir, filepath.FromSlash(existing)), p); err != nil {
		t.Skipf("no hard links here: %v", err)
	}
}

// oneFile reports whether two paths of a directory are names of one file.
func oneFile(t *testing.T, dir, a, b string) bool {
	t.Helper()
	ia, err := os.Stat(filepath.Join(dir, filepath.FromSlash(a)))
	if err != nil {
		t.Fatal(err)
	}
	ib, err := os.Stat(filepath.Join(dir, filepath.FromSlash(b)))
	if err != nil {
		t.Fatal(err)
	}
	return os.SameFile(ia, ib)
}

// A file can have a second name without any symbolic link: a hard link. A write replaces
// the file under its name and never goes into the old file, so whatever else that file is
// called, under version-control metadata or outside the repository, keeps its bytes. The
// other side of it: the two names are two files afterwards, and the one init did not
// write has the old content. Some people keep AGENTS.md and CLAUDE.md that way. init
// cannot keep them together, so it says that it has parted them.
func TestHardLinkedFilesAreSplitAndSaidSo(t *testing.T) {
	const parted = "the file had another name as well (a hard link)"

	t.Run("AGENTS.md and CLAUDE.md", func(t *testing.T) {
		dir := repo(t, map[string]string{"CLAUDE.md": "# Notes\n"})
		hardLink(t, dir, "CLAUDE.md", "AGENTS.md")
		res := install(t, Options{Root: dir, Harnesses: []Harness{Codex}})
		a := action(t, res, "AGENTS.md")
		for _, want := range []string{parted, "under this name only", "the other name keeps the old content", "separate files now", "symbolic link"} {
			if a.Action != ActionUpdated || !strings.Contains(a.Note, want) {
				t.Errorf("AGENTS.md reported as %+v, want updated with a note that says %q", a, want)
			}
		}
		if oneFile(t, dir, "AGENTS.md", "CLAUDE.md") {
			t.Error("the two names are still one file: the write went into the file itself")
		}
		if got := readFile(t, dir, "CLAUDE.md"); got != "# Notes\n" {
			t.Errorf("CLAUDE.md was changed:\n%s", got)
		}
		if got := readFile(t, dir, "AGENTS.md"); got != "# Notes\n\n"+AgentsBlock()+"\n" {
			t.Errorf("AGENTS.md:\n%s", got)
		}
		// Now they are two files, and there is nothing more to say.
		if again := action(t, install(t, Options{Root: dir, Harnesses: []Harness{Codex}}), "AGENTS.md"); again.Action != ActionUnchanged || again.Note != "" {
			t.Errorf("second install reports %+v", again)
		}
		remove(t, Options{Root: dir, Harnesses: []Harness{Codex}})
		sameTree(t, "after remove", tree(t, dir), map[string]string{"CLAUDE.md": "# Notes\n", "AGENTS.md": "# Notes\n"})
	})

	// Removal parts two names in the same way, and says so in the same way: the name
	// init did not write keeps the block, or the whole file.
	t.Run("on remove", func(t *testing.T) {
		dir := repo(t, map[string]string{"AGENTS.md": "# Notes\n"})
		install(t, Options{Root: dir})
		hardLink(t, dir, "AGENTS.md", "CLAUDE.md")
		hardLink(t, dir, ".claude/skills/bycatch/SKILL.md", "docs/skill.md")
		res := remove(t, Options{Root: dir})
		if a := action(t, res, "AGENTS.md"); a.Action != ActionUpdated || !strings.Contains(a.Note, parted) {
			t.Errorf("AGENTS.md reported as %+v, want updated with the note", a)
		}
		if a := action(t, res, ".claude/skills/bycatch/SKILL.md"); a.Action != ActionRemoved || !strings.Contains(a.Note, parted) || !strings.Contains(a.Note, "the other name keeps what the file held") {
			t.Errorf("the skill reported as %+v, want removed with the note", a)
		}
		sameTree(t, "after remove", tree(t, dir), map[string]string{
			"AGENTS.md": "# Notes\n", "CLAUDE.md": "# Notes\n\n" + AgentsBlock() + "\n", "docs/": "", "docs/skill.md": SkillText(),
		})
	})

	// The reason the write does not go into the file: its other name can be anywhere.
	t.Run("another name under .git and one outside the repository", func(t *testing.T) {
		top, dir := world(t)
		write(t, dir, ".git/hooks/pre-push", "#!/bin/sh\n", 0o644)
		hardLink(t, dir, ".git/hooks/pre-push", "AGENTS.md")
		hardLink(t, top, "outside/settings.json", "repo/.claude/settings.json")
		res := install(t, Options{Root: dir})
		for _, p := range []string{"AGENTS.md", ".claude/settings.json"} {
			if a := action(t, res, p); a.Action != ActionUpdated || !strings.Contains(a.Note, parted) {
				t.Errorf("%s reported as %+v, want updated with the note", p, a)
			}
		}
		if got := readFile(t, dir, ".git/hooks/pre-push"); got != "#!/bin/sh\n" {
			t.Errorf("the file under .git was written through its other name:\n%s", got)
		}
		if got := readFile(t, top, "outside/settings.json"); got != "{}\n" {
			t.Errorf("the file outside the repository was written through its other name:\n%s", got)
		}
	})

	// A file of init's own that someone linked: rewritten under its name, and said.
	t.Run("a file of init's own", func(t *testing.T) {
		dir := repo(t, map[string]string{"docs/skill.md": "an older skill text\n"})
		hardLink(t, dir, "docs/skill.md", ".claude/skills/bycatch/SKILL.md")
		res := install(t, Options{Root: dir, Harnesses: []Harness{Claude}})
		if a := action(t, res, ".claude/skills/bycatch/SKILL.md"); a.Action != ActionUpdated || !strings.Contains(a.Note, parted) {
			t.Errorf("the skill reported as %+v", a)
		}
		if got := readFile(t, dir, "docs/skill.md"); got != "an older skill text\n" {
			t.Errorf("docs/skill.md was changed:\n%s", got)
		}
	})

	// Behind a symbolic link the note names both: where the change went, and that the
	// file there had another name.
	t.Run("behind a symbolic link", func(t *testing.T) {
		dir := repo(t, map[string]string{"docs/agents.md": "# Notes\n"})
		hardLink(t, dir, "docs/agents.md", "docs/claude.md")
		link(t, dir, "docs/agents.md", "AGENTS.md")
		a := action(t, install(t, Options{Root: dir, Harnesses: []Harness{Codex}}), "AGENTS.md")
		if !strings.HasPrefix(a.Note, "the path is a symbolic link; the change was made to docs/agents.md\n") || !strings.Contains(a.Note, parted) {
			t.Errorf("AGENTS.md reported as %+v", a)
		}
	})

	t.Run("a file with one name gets no such note", func(t *testing.T) {
		dir := repo(t, map[string]string{"AGENTS.md": "# Notes\n", ".claude/settings.json": claudeSettingsBefore})
		for _, a := range install(t, Options{Root: dir}).Actions {
			if strings.Contains(a.Note, "hard link") {
				t.Errorf("%s: %s", a.Path, a.Note)
			}
		}
	})
}

// Two of init's paths that lead to one file are planned once: a second plan would
// overwrite the first. Two names of a hard-linked file are another matter, because a
// write replaces a name: each plan leaves a file of its own. Holding the second path back
// would last only until the first write had parted the names, and the next run would then
// write what this one skipped. So both are written in the first run, and the second run
// finds nothing to do.
func TestHardLinkedTwinsBehindTwoLinks(t *testing.T) {
	tests := []struct {
		name  string
		setup func(t *testing.T, dir string)
		real  map[string]string // each of init's two paths, and the file its change lands in
	}{
		{
			name: "two names in one directory",
			setup: func(t *testing.T, dir string) {
				write(t, dir, "a.json", "{}\n", 0o644)
				hardLink(t, dir, "a.json", "b.json")
				link(t, dir, "../a.json", ".claude/settings.json")
				link(t, dir, "../b.json", ".codex/hooks.json")
			},
			real: map[string]string{".claude/settings.json": "a.json", ".codex/hooks.json": "b.json"},
		},
		{
			name: "two names in two directories",
			setup: func(t *testing.T, dir string) {
				write(t, dir, "claude/shared.json", "{}\n", 0o644)
				hardLink(t, dir, "claude/shared.json", "codex/shared.json")
				link(t, dir, "../claude/shared.json", ".claude/settings.json")
				link(t, dir, "../codex/shared.json", ".codex/hooks.json")
			},
			real: map[string]string{".claude/settings.json": "claude/shared.json", ".codex/hooks.json": "codex/shared.json"},
		},
		{
			name: "one of init's paths itself, and a link to its other name",
			setup: func(t *testing.T, dir string) {
				write(t, dir, "shared.json", "{}\n", 0o644)
				hardLink(t, dir, "shared.json", ".claude/settings.json")
				link(t, dir, "../shared.json", ".codex/hooks.json")
			},
			real: map[string]string{".claude/settings.json": ".claude/settings.json", ".codex/hooks.json": "shared.json"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			dir := repo(t, nil)
			tt.setup(t, dir)
			before := tree(t, dir)

			first := install(t, Options{Root: dir})
			for p, real := range tt.real {
				if a := action(t, first, p); a.Action != ActionUpdated || !strings.Contains(a.Note, "hard link") {
					t.Errorf("%s reported as %+v, want updated with the note about its other name", p, a)
				}
				want := claudeSettingsNew
				if p == ".codex/hooks.json" {
					want = codexHooksNew
				}
				if got := readFile(t, dir, real); got != want {
					t.Errorf("%s:\n%s\nwant:\n%s", real, got, want)
				}
			}
			installed := tree(t, dir)

			second := install(t, Options{Root: dir})
			for _, a := range second.Actions {
				if a.Action != ActionUnchanged {
					t.Errorf("second install: %s reported as %q (%s)", a.Path, a.Action, a.Note)
				}
			}
			sameTree(t, "after the second install", tree(t, dir), installed)

			remove(t, Options{Root: dir})
			after := tree(t, dir)
			// A file that was someone's before init came is left, empty of init's
			// entries, when it stands behind a link; under init's own path it goes, and
			// its directory with it when nothing else is in it.
			if tt.real[".claude/settings.json"] == ".claude/settings.json" {
				delete(before, ".claude/settings.json")
				delete(before, ".claude/")
			}
			sameTree(t, "after remove", after, before)
		})
	}

	// One name spelt two ways is still one file to plan once, also when that file has a
	// second name somewhere: only names that are certainly two are planned twice.
	t.Run("one name spelt two ways", func(t *testing.T) {
		dir := repo(t, map[string]string{"shared/harness.json": "{}\n"})
		if _, err := os.Stat(filepath.Join(dir, "Shared", "HARNESS.json")); err != nil {
			t.Skip("this file system tells names apart by case")
		}
		hardLink(t, dir, "shared/harness.json", "elsewhere/harness.json")
		link(t, dir, "../shared/harness.json", ".claude/settings.json")
		link(t, dir, "../Shared/HARNESS.json", ".codex/hooks.json")
		res := install(t, Options{Root: dir})
		if a := action(t, res, ".codex/hooks.json"); a.Action != ActionSkipped || !strings.Contains(a.Note, "the file that is already set up as .claude/settings.json") {
			t.Errorf(".codex/hooks.json reported as %+v, want skipped: it is the file the other link leads to", a)
		}
		if got := readFile(t, dir, "shared/harness.json"); got != claudeSettingsNew {
			t.Errorf("shared/harness.json:\n%s", got)
		}
	})
}

// A run that fails midway puts back what it had already changed, and what it puts back
// is the file itself: one that had a second name still has it afterwards. (It once wrote
// the old bytes into a new file, so the error said "nothing was changed" over two names
// that were one file before and two after.) And a project file that goes while it has a
// second name is reported like every other file that does.
func TestAFailedRunKeepsHardLinkedNamesTogether(t *testing.T) {
	realRename, realRemove, realLink := renameFile, removeFile, linkFile
	t.Cleanup(func() { renameFile, removeFile, linkFile = realRename, realRemove, realLink })
	shared := []string{".claude/settings.json", ".codex/hooks.json", "AGENTS.md"}
	other := map[string]string{".claude/settings.json": "kept/settings.json", ".codex/hooks.json": "kept/hooks.json", "AGENTS.md": "CLAUDE.md"}
	// linked makes a repository in which each shared file has a second name.
	linked := func(t *testing.T, files map[string]string) string {
		dir := repo(t, files)
		for _, p := range shared {
			hardLink(t, dir, p, other[p])
		}
		return dir
	}
	together := func(t *testing.T, what, dir string) {
		t.Helper()
		for _, p := range shared {
			if !oneFile(t, dir, p, other[p]) {
				t.Errorf("%s: %s and %s, one file before, are two files now", what, p, other[p])
			}
		}
	}
	stray := func(t *testing.T, what, dir string) {
		t.Helper()
		for name := range tree(t, dir) {
			if strings.Contains(name, ".old-") || strings.Contains(name, ".tmp-") {
				t.Errorf("%s: %s was left behind", what, name)
			}
		}
	}

	t.Run("an install", func(t *testing.T) {
		files := map[string]string{".claude/settings.json": claudeSettingsBefore, ".codex/hooks.json": codexHooksBefore, "AGENTS.md": "# Agents\n"}
		for failAt := 1; failAt <= 7; failAt++ {
			dir := linked(t, files)
			before := tree(t, dir)
			calls := 0
			renameFile = func(root *os.Root, from, to string) error {
				if calls++; calls == failAt {
					return &os.LinkError{Op: "rename", Old: from, New: to, Err: errors.New("disk fell over")}
				}
				return realRename(root, from, to)
			}
			_, err := Install(Options{Root: dir, Rand: suffix()})
			renameFile = realRename
			if err == nil || !strings.Contains(err.Error(), "nothing was changed") {
				t.Fatalf("failing rename %d: %v", failAt, err)
			}
			what := fmt.Sprintf("after a failure at rename %d", failAt)
			sameTree(t, what, tree(t, dir), before)
			together(t, what, dir)
		}
		// A run that goes through parts them, as it says, and leaves no spare name.
		dir := linked(t, files)
		res := install(t, Options{Root: dir})
		for _, p := range shared {
			if a := action(t, res, p); !strings.Contains(a.Note, "hard link") || oneFile(t, dir, p, other[p]) {
				t.Errorf("%s reported as %+v", p, a)
			}
		}
		stray(t, "after an install", dir)
	})

	t.Run("a removal", func(t *testing.T) {
		// Each shared file holds something of its owner's, so it is rewritten and stays,
		// except the Codex hooks file, which held nothing else and goes.
		setUp := func(t *testing.T) string {
			dir := repo(t, map[string]string{".claude/settings.json": claudeSettingsBefore, "AGENTS.md": "# Agents\n"})
			install(t, Options{Root: dir})
			for _, p := range shared {
				hardLink(t, dir, p, other[p])
			}
			return dir
		}
		for failAt := 1; failAt <= 5; failAt++ {
			dir := setUp(t)
			before := tree(t, dir)
			calls := 0
			removeFile = func(root *os.Root, name string) error {
				// The spare names and the directories go the same way; only files of the
				// setup are counted.
				if strings.Contains(name, ".old-") || strings.Contains(name, ".tmp-") {
					return realRemove(root, name)
				}
				if calls++; calls == failAt {
					return &os.PathError{Op: "remove", Path: name, Err: errors.New("disk fell over")}
				}
				return realRemove(root, name)
			}
			_, err := Remove(Options{Root: dir})
			removeFile = realRemove
			if err == nil || !strings.Contains(err.Error(), "nothing was changed") {
				t.Fatalf("failing removal %d: %v", failAt, err)
			}
			what := fmt.Sprintf("after a failure at removal %d", failAt)
			sameTree(t, what, tree(t, dir), before)
			together(t, what, dir)
		}
		dir := setUp(t)
		remove(t, Options{Root: dir})
		stray(t, "after a removal", dir)
		if got := readFile(t, dir, "kept/hooks.json"); !strings.Contains(got, "bycatch hook") {
			t.Errorf("the other name of the hooks file lost what the file held: %q", got)
		}
	})

	// Where a file cannot be kept aside under a spare name, its bytes are put back in a
	// new file, and the error does not say "nothing was changed" over names that were
	// parted.
	t.Run("where no spare name can be had", func(t *testing.T) {
		dir := linked(t, map[string]string{".claude/settings.json": claudeSettingsBefore, ".codex/hooks.json": codexHooksBefore, "AGENTS.md": "# Agents\n"})
		before := tree(t, dir)
		linkFile = func(*os.Root, string, string) error { return errors.New("not here") }
		calls := 0
		renameFile = func(root *os.Root, from, to string) error {
			if calls++; calls == 6 {
				return &os.LinkError{Op: "rename", Old: from, New: to, Err: errors.New("disk fell over")}
			}
			return realRename(root, from, to)
		}
		_, err := Install(Options{Root: dir, Rand: suffix()})
		renameFile, linkFile = realRename, realLink
		if err == nil {
			t.Fatal("no error")
		}
		e := apiError(t, err, api.CodeInternal)
		if strings.Contains(e.Message, "nothing was changed") || !strings.Contains(e.Message, "had another name as well (a hard link), which is a file of its own now: .codex/hooks.json, .claude/settings.json") {
			t.Errorf("the error: %s", e.Message)
		}
		sameTree(t, "after the failure", tree(t, dir), before)
		if oneFile(t, dir, ".claude/settings.json", "kept/settings.json") || !oneFile(t, dir, "AGENTS.md", "CLAUDE.md") {
			t.Error("the settings file was rewritten and put back, and AGENTS.md was not reached: one should be parted from its other name and the other not")
		}
	})

	t.Run("the project file with a second name", func(t *testing.T) {
		dir := repo(t, map[string]string{".bycatch.toml": "project = \"p\"\n", ".codex/rules/bycatch.rules": rulesText(false)})
		hardLink(t, dir, ".bycatch.toml", "kept.toml")
		hardLink(t, dir, ".codex/rules/bycatch.rules", "kept.rules")
		res := remove(t, Options{Root: dir})
		for _, p := range []string{".codex/rules/bycatch.rules", ".bycatch.toml"} {
			if a := action(t, res, p); a.Action != ActionRemoved || !strings.Contains(a.Note, "the file had another name as well (a hard link): it was removed under this name only") {
				t.Errorf("%s reported as %+v, want removed with a note about its other name", p, a)
			}
		}
		if got := readFile(t, dir, "kept.toml"); got != "project = \"p\"\n" {
			t.Errorf("the other name holds %q", got)
		}
		// With a harness left that uses it, both things are said.
		dir = repo(t, map[string]string{".bycatch.toml": "project = \"p\"\n", ".codex/rules/bycatch.rules": rulesText(false)})
		hardLink(t, dir, ".bycatch.toml", "kept.toml")
		a := action(t, remove(t, Options{Root: dir, Harnesses: []Harness{ProjectOnly}}), ".bycatch.toml")
		if a.Action != ActionRemoved || !strings.Contains(a.Note, "hard link") || !strings.Contains(a.Note, "the Codex setup is still in this repository") {
			t.Errorf(".bycatch.toml reported as %+v", a)
		}
	})
}
