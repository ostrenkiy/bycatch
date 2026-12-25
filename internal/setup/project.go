package setup

import (
	"encoding/hex"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
)

// The project file names the inbox. It is committed, so every clone, worktree and
// sandbox of the repository resolves to the same one. It names nothing else that matters
// for where requests go: the file may come from a repository the user does not control,
// so the server is set in the environment and never read from here.

// projectName is the form of a project name. The name becomes a directory in the data
// directory, a path in the sandbox entries and a path segment in serve mode, so the form
// is also what keeps a name from being more than one path segment: it has no separator
// and cannot be "." or "..".
var projectName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// nameForm says what a project name looks like, for the errors that reject one.
const nameForm = "a name is at most 64 characters from a-z, 0-9, '.', '_' and '-' and starts with a letter or a digit"

// projectFile is the part of the project file that init looks at.
type projectFile struct {
	Project string // the name; empty when the file has none, or has one that is not text
	Server  bool   // the file has a server key, which nothing reads any more
}

func parseProjectFile(data []byte) (projectFile, error) {
	doc, err := decodeTOML(data)
	if err != nil {
		return projectFile{}, err
	}
	name, _ := doc.text("project")
	return projectFile{Project: name, Server: doc.has("server")}, nil
}

// checkProjectOptions rejects a name that could not be written to the project file.
func checkProjectOptions(opts Options) error {
	if opts.Project != "" && !projectName.MatchString(opts.Project) {
		return api.Errorf(api.CodeUsage, "%s cannot be a project name", quoted(opts.Project)).
			Hint("%s, as in `%s`", nameForm, brand.Cmd("init", "--project", "myrepo"))
	}
	return nil
}

// planProjectFile plans the project file and returns the project's name. A file that is
// already there is never rewritten: other clones resolve their inbox through it, and
// its name may be all that connects this repository to a store that holds work.
//
// The name is empty when the path is a symbolic link. The file is init's own, so it is
// neither read nor written through a link; the run goes on without a project and leaves
// out what is named after one.
func (r *run) planProjectFile() string {
	p := r.settledPath(brand.ProjectFile(), brand.FormerProjectFile())
	f := r.open(p, owned)
	if r.err != nil {
		return ""
	}
	if f.bar != nil {
		r.report(p, ActionSkipped, fmt.Sprintf(
			"%s, nor read through one, so this run knows no project and left out what is named after it (the sandbox paths, the store directory). "+
				"Put a regular file that names the project in the link's place, or remove the link to start a new inbox, then run `%s` again",
			f.bar, brand.Cmd("init")))
		return ""
	}
	if !f.exists {
		name := r.opts.Project
		if name == "" {
			var err error
			if name, err = defaultProjectName(r.dir, r.opts.randomSource()); err != nil {
				r.fail(api.Errorf(api.CodeInternal, "cannot get random bytes for the project name: %v", err).
					Hint("name the project yourself: `%s`", brand.Cmd("init", "--project", "NAME")))
				return ""
			}
		}
		r.write(f, []byte(projectFileText(name)), "")
		return name
	}
	pf, err := parseProjectFile(f.data)
	switch {
	case unreadTOML(err):
		r.fail(api.Errorf(api.CodeConflict, "%s exists but was not read: %v", p, err).
			Hint("fix %s, or delete it and run `%s` again to start a new inbox", p, brand.Cmd("init")))
	case err != nil:
		// The reader is init's own (toml.go) and says where it stopped, in its own words.
		r.fail(api.Errorf(api.CodeConflict, "%s exists but could not be read as TOML (%v)", p, err).
			Hint("fix %s, or delete it and run `%s` again to start a new inbox", p, brand.Cmd("init")))
	case pf.Project == "":
		r.fail(api.Errorf(api.CodeConflict, "%s exists but names no project", p).
			Hint("add a line `project = \"NAME\"` to %s, or delete the file and run `%s` again to start a new inbox", p, brand.Cmd("init")))
	case !projectName.MatchString(pf.Project):
		// The name is about to become a directory and a path the sandbox may write.
		r.fail(api.Errorf(api.CodeConflict, "%s names the project %s, which cannot be a project name", p, quoted(pf.Project)).
			Hint("%s: change the project line in %s by hand, then run `%s` again", nameForm, p, r.command()))
	case r.opts.Project != "" && r.opts.Project != pf.Project:
		r.fail(api.Errorf(api.CodeConflict, "%s already names project %q, and an existing project file is never rewritten", p, pf.Project).
			Hint("run `%s` without --project to keep %q", r.command(), pf.Project).
			Hint("to point this repository at %q instead, change the project line in %s by hand", r.opts.Project, p))
	default:
		note := ""
		if pf.Server {
			note = fmt.Sprintf("it has a `server` key, which is no longer read: the server comes from the environment (%s, with the token in %s), never from this file. Take the line out by hand; this file is not rewritten",
				brand.Env("SERVER"), brand.Env("TOKEN"))
		}
		if p == brand.ProjectFile() {
			r.report(p, ActionUnchanged, note)
		} else {
			r.moveFormer(f, brand.ProjectFile(), string(f.data), note)
		}
		return pf.Project
	}
	return ""
}

// defaultProjectName is the directory's name plus four random hexadecimal digits, so
// that two unrelated repositories that are both called "api" do not share an inbox.
func defaultProjectName(dir string, random io.Reader) (string, error) {
	var b [2]byte
	if _, err := io.ReadFull(random, b[:]); err != nil {
		return "", err
	}
	return slug(filepath.Base(dir)) + "-" + hex.EncodeToString(b[:]), nil
}

// slug turns a directory name into the first part of a project name: lower case, every
// run of other characters one hyphen, and short enough that the suffix still fits.
func slug(dir string) string {
	const max = 64 - len("-0000")
	var b strings.Builder
	for _, r := range strings.ToLower(dir) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '.', r == '_':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	s := strings.TrimLeft(b.String(), "._-")
	if len(s) > max {
		s = s[:max]
	}
	s = strings.TrimRight(s, "._-")
	if s == "" {
		return "project"
	}
	return s
}
