package setup

import (
	"bytes"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
)

// The project file names the backlog. It is committed, so every clone, worktree and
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
	name, _ := doc["project"].(string)
	_, server := doc["server"]
	return projectFile{Project: name, Server: server}, nil
}

// What a TOML file may hold and still be handed to the TOML reader. The two files init
// reads may come from anyone, and the reader has two weak spots that a file can aim at.
//
// It calls itself once for every array or inline table that stands inside another, and
// a file that nests a couple of million of them ends the process with a stack overflow,
// which no code can catch. A value never nests deeper than the file has opening
// brackets, whatever those stand in, so counting them bounds the depth.
//
// And the time it takes for a dotted key grows with the square of the key's parts: a
// key of 40,000 parts, 80 kB on one line, keeps it busy for half a minute, and one that
// fills a megabyte for hours. A key stands on one line, so no key has more parts than
// its line has dots.
//
// Neither bound needs init to read TOML on its own account: they hold whatever the
// bytes turn out to mean. The files init reads stay far below them: a handful of
// brackets, a few dots to a line, a few hundred bytes. Within the bounds the reader is
// through with any file in a second or two.
const (
	tomlMaxSize     = 1 << 20
	tomlMaxBrackets = 10000
	tomlMaxDots     = 100
)

// tomlBound is a TOML file beyond one of those bounds.
type tomlBound struct{ what string }

func (e *tomlBound) Error() string {
	return "it " + e.what + ", far more than a file of its kind has, and a reader of TOML can stall or end on such a file"
}

var (
	errTOMLSize     = &tomlBound{fmt.Sprintf("is larger than %d MiB", tomlMaxSize>>20)}
	errTOMLBrackets = &tomlBound{fmt.Sprintf("holds more than %d opening brackets", tomlMaxBrackets)}
	errTOMLDots     = &tomlBound{fmt.Sprintf("has a line with more than %d dots", tomlMaxDots)}
)

// unreadTOML reports whether a file was not handed to the TOML reader at all.
func unreadTOML(err error) bool {
	var bound *tomlBound
	return errors.As(err, &bound)
}

// decodeTOML reads a TOML document that may come from anyone.
func decodeTOML(data []byte) (map[string]any, error) {
	if len(data) > tomlMaxSize {
		return nil, errTOMLSize
	}
	if bytes.Count(data, []byte("["))+bytes.Count(data, []byte("{")) > tomlMaxBrackets {
		return nil, errTOMLBrackets
	}
	dots := 0
	for _, c := range data {
		switch c {
		case '\n':
			dots = 0
		case '.':
			if dots++; dots > tomlMaxDots {
				return nil, errTOMLDots
			}
		}
	}
	var doc map[string]any
	if err := toml.Unmarshal(data, &doc); err != nil {
		return nil, err
	}
	return doc, nil
}

// checkProjectOptions rejects a name that could not be written to the project file.
func checkProjectOptions(opts Options) error {
	if opts.Project != "" && !projectName.MatchString(opts.Project) {
		return api.Errorf(api.CodeUsage, "%q cannot be a project name", opts.Project).
			Hint("%s, as in `%s`", nameForm, brand.Cmd("init", "--project", "myrepo"))
	}
	return nil
}

// planProjectFile plans the project file and returns the project's name. A file that is
// already there is never rewritten: other clones resolve their backlog through it, and
// its name may be all that connects this repository to a store that holds work.
//
// The name is empty when the path is a symbolic link. The file is init's own, so it is
// neither read nor written through a link; the run goes on without a project and leaves
// out what is named after one.
func (r *run) planProjectFile() string {
	p := brand.ProjectFile()
	f := r.open(p, owned)
	if r.err != nil {
		return ""
	}
	if f.bar != nil {
		r.report(p, ActionSkipped, fmt.Sprintf(
			"%s, nor read through one, so this run knows no project and left out what is named after it (the sandbox paths, the store directory). "+
				"Put a regular file that names the project in the link's place, or remove the link to start a new backlog, then run `%s` again",
			f.bar, r.command()))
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
			Hint("fix %s, or delete it and run `%s` again to start a new backlog", p, r.command()))
	case err != nil:
		// What the reader says about the file can quote the file.
		r.fail(api.Errorf(api.CodeConflict, "%s exists but is not valid TOML: %s", p, plain(err.Error())).
			Hint("fix %s, or delete it and run `%s` again to start a new backlog", p, r.command()))
	case pf.Project == "":
		r.fail(api.Errorf(api.CodeConflict, "%s exists but names no project", p).
			Hint("add a line `project = \"NAME\"` to %s, or delete the file and run `%s` again to start a new backlog", p, r.command()))
	case !projectName.MatchString(pf.Project):
		// The name is about to become a directory and a path the sandbox may write.
		r.fail(api.Errorf(api.CodeConflict, "%s names the project %q, which cannot be a project name", p, pf.Project).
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
		r.report(p, ActionUnchanged, note)
		return pf.Project
	}
	return ""
}

// defaultProjectName is the directory's name plus four random hexadecimal digits, so
// that two unrelated repositories that are both called "api" do not share a backlog.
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
