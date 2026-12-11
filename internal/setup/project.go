package setup

import (
	"encoding/hex"
	"io"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
)

// The project file names the backlog. It is committed, so every clone, worktree and
// sandbox of the repository resolves to the same one.

// projectName is the form of a project name: it becomes a file name in the data
// directory and a path segment in serve mode.
var projectName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)

// projectFile is the part of the project file that init looks at.
type projectFile struct {
	Project string `toml:"project"`
	Server  string `toml:"server"`
}

func parseProjectFile(data []byte) (projectFile, error) {
	var pf projectFile
	err := toml.Unmarshal(data, &pf)
	return pf, err
}

// checkProjectOptions rejects a name or a server address that could not be written to
// the project file as it stands.
func checkProjectOptions(opts Options) error {
	if opts.Project != "" && !projectName.MatchString(opts.Project) {
		return api.Errorf(api.CodeUsage, "%q cannot be a project name", opts.Project).
			Hint("a name is at most 64 characters from a-z, 0-9, '.', '_' and '-' and starts with a letter or a digit, as in `%s`",
				brand.Cmd("init", "--project", "myrepo"))
	}
	if opts.Server != "" && !serverAddress(opts.Server) {
		return api.Errorf(api.CodeUsage, "%q is not a server address", opts.Server).
			Hint("give the server's URL, as in `%s`", brand.Cmd("init", "--server", "https://backlog.example.com"))
	}
	return nil
}

// serverAddress reports whether s is an http or https URL that can stand between
// quotes in the project file without escaping.
func serverAddress(s string) bool {
	for _, r := range s {
		if r <= ' ' || r == '"' || r == '\\' || r == 0x7f {
			return false
		}
	}
	u, err := url.Parse(s)
	return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Host != ""
}

// planProjectFile plans the project file and returns the project's name. A file that is
// already there is never rewritten: other clones resolve their backlog through it, and
// its name may be all that connects this repository to a store that holds work.
func (r *run) planProjectFile() string {
	p := brand.ProjectFile()
	f := r.open(p)
	if r.err != nil {
		return ""
	}
	if f.blocked != nil {
		r.fail(r.fileFailure(&fileError{op: "read", path: p, err: f.blocked}))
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
		r.write(f, []byte(projectFileText(name, r.opts.Server)), "")
		return name
	}
	pf, err := parseProjectFile(f.data)
	switch {
	case err != nil:
		r.fail(api.Errorf(api.CodeConflict, "%s exists but is not valid TOML: %v", p, err).
			Hint("fix %s, or delete it and run `%s` again to start a new backlog", p, r.command()))
	case pf.Project == "":
		r.fail(api.Errorf(api.CodeConflict, "%s exists but names no project", p).
			Hint("add a line `project = \"NAME\"` to %s, or delete the file and run `%s` again to start a new backlog", p, r.command()))
	case r.opts.Project != "" && r.opts.Project != pf.Project:
		r.fail(api.Errorf(api.CodeConflict, "%s already names project %q, and an existing project file is never rewritten", p, pf.Project).
			Hint("run `%s` without --project to keep %q", r.command(), pf.Project).
			Hint("to point this repository at %q instead, change the project line in %s by hand", r.opts.Project, p))
	case r.opts.Server != "" && r.opts.Server != pf.Server:
		r.fail(api.Errorf(api.CodeConflict, "%s already exists and does not name that server, and an existing project file is never rewritten", p).
			Hint("add the line `server = %q` to %s by hand", r.opts.Server, p).
			Hint("run `%s` without --server to leave it as it is", r.command()))
	default:
		r.report(p, ActionUnchanged, "")
	}
	return pf.Project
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
