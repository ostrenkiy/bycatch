// Package secondlook finds out what a fresh agent would read when a change is finished: the commits of
// a branch, or what was last sent to the main one, and how much code is in them. It asks git, and git
// answers from what is on this machine: nothing is fetched. The one package that may start a program does the asking.
package secondlook

import (
	"context"
	"path"
	"slices"
	"strconv"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/project"
)

// Change is a finished change.
type Change struct {
	Branch string `json:"branch"`           // its name, without refs/heads/
	Main   bool   `json:"main,omitempty"`   // the branch that changes go into
	Range  string `json:"range"`            // what to read: abc123..def456
	Onto   string `json:"onto,omitempty"`   // the branch it goes into; empty on the main one
	Lines  int    `json:"lines"`            // lines of code that were added or taken out, without texts
	Pushed bool   `json:"pushed,omitempty"` // a remote has its last commit
	Remote bool   `json:"remote,omitempty"` // the repository has a remote with this or the main branch

	// Began tells a branch from a later one of the same name. It is when its first commit was written,
	// which stays the same when the branch is rebased or takes in the main one.
	Began string `json:"-"`
}

// Of returns the change that the working tree at root holds. ok is false where there is none, or where git
// can't say.
func Of(ctx context.Context, ask Git, root string) (c Change, ok bool) {
	at, found := project.CheckoutOf(root)
	c.Branch = strings.TrimPrefix(at.Branch, "refs/heads/")
	if !found || c.Branch == "" || at.Tip == "" {
		return Change{}, false
	}
	g := git{ctx, at.Top, ask}
	remote := ""
	for _, ref := range strings.Fields(g.line("for-each-ref", "--format=%(refname)", "refs/remotes/*/"+c.Branch)) {
		remote = ref
		if c.Pushed = g.commit(ref) == at.Tip; c.Pushed {
			break
		}
	}
	c.Main = project.IsMain(root, c.Branch)

	from := ""
	if c.Main {
		c.Remote = remote != ""
		if c.Pushed {
			from = g.commit(remote + "@{1}") // where it stood before the push
		}
		if from == "" {
			from = g.commit("HEAD^")
		}
	} else {
		onto := g.main()
		if onto == "" {
			return Change{}, false
		}
		c.Remote = remote != "" || strings.HasPrefix(onto, "refs/remotes/")
		c.Onto = strings.TrimPrefix(strings.TrimPrefix(onto, "refs/heads/"), "refs/remotes/")
		from = g.line("merge-base", onto, "HEAD")
	}
	if from == "" || from == at.Tip {
		return Change{}, false
	}
	c.Range = short(from) + ".." + short(at.Tip)
	out, err := g.run("log", "--no-merges", "--format=%at", from+".."+at.Tip)
	if err != nil {
		return Change{}, false
	}
	if times := strings.Fields(out); len(times) > 0 {
		c.Began = slices.MinFunc(times, func(a, b string) int {
			x, _ := strconv.ParseInt(a, 10, 64)
			y, _ := strconv.ParseInt(b, 10, 64)
			return int(min(max(x-y, -1), 1))
		})
	}
	out, err = g.run("diff", "--numstat", "-z", "-M", "--no-ext-diff", "--no-textconv", from, at.Tip)
	if err != nil {
		return Change{}, false
	}
	c.Lines = codeLines(out)
	return c, true
}

func short(commit string) string { return commit[:min(len(commit), 12)] }

// texts are the endings of files that hold no code, or code that a program wrote.
var texts = []string{".md", ".mdx", ".markdown", ".txt", ".rst", ".adoc", ".svg", ".lock", ".sum", ".snap", ".csv", ".po"}

// written are files that a program writes and whose ending says nothing.
var written = []string{"package-lock.json", "npm-shrinkwrap.json", "pnpm-lock.yaml"}

// codeLines counts the lines in the answer of git diff --numstat -z: ADDED, REMOVED and the path, with tabs
// between them and a zero byte at the end. A binary file has dashes for numbers. A file that moved has no path
// there, and its two names come after it.
func codeLines(numstat string) int {
	n := 0
	parts := strings.Split(numstat, "\x00")
	for i := 0; i < len(parts); i++ {
		one := strings.SplitN(parts[i], "\t", 3)
		if len(one) < 3 {
			continue
		}
		name := one[2]
		if name == "" && i+2 < len(parts) {
			name = parts[i+2]
			i += 2
		}
		if slices.Contains(texts, strings.ToLower(path.Ext(name))) || slices.Contains(written, path.Base(name)) {
			continue
		}
		added, _ := strconv.Atoi(one[0])
		removed, _ := strconv.Atoi(one[1])
		n += added + removed
	}
	return n
}

// Git asks git in a folder and returns its answer (run.Git).
type Git func(ctx context.Context, dir string, args ...string) (string, error)

type git struct {
	ctx context.Context
	dir string
	ask Git
}

func (g git) run(args ...string) (string, error) { return g.ask(g.ctx, g.dir, args...) }

// line is the answer where it is one line, and "" where git has none.
func (g git) line(args ...string) string {
	out, err := g.run(args...)
	if err != nil {
		return ""
	}
	return strings.TrimSpace(out)
}

func (g git) commit(name string) string {
	return g.line("rev-parse", "--verify", "--quiet", "--end-of-options", name+"^{commit}")
}

// main is the ref of the branch that changes go into: the remote's before the one here, which can be behind.
func (g git) main() string {
	if ref := g.line("symbolic-ref", "--quiet", "refs/remotes/origin/HEAD"); ref != "" && g.commit(ref) != "" {
		return ref
	}
	for _, ref := range []string{"refs/remotes/origin/main", "refs/remotes/origin/master", "refs/heads/main", "refs/heads/master"} {
		if g.commit(ref) != "" {
			return ref
		}
	}
	return ""
}
