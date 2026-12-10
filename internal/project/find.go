package project

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/brand"
)

// NamePattern is the shape of a project name. It is also a directory name (the store's)
// and a URL path segment (the server), which is why it allows so little.
const NamePattern = `^[a-z0-9][a-z0-9._-]{0,63}$`

var nameRE = regexp.MustCompile(NamePattern)

// ValidName reports whether s can name a project.
func ValidName(s string) bool { return nameRE.MatchString(s) }

// File is the content of a project file.
type File struct {
	Project  string // names the backlog
	ClaimTTL string // optional: a duration, unparsed
}

// The keys a project file may hold. Two settings are deliberately absent, because the
// file is committed and may come from a repository the user does not control: the
// server, since such a file must never decide where requests and the token go, and the
// webhook URL, which is a secret. Both are read from the environment only.
const (
	keyProject  = "project"
	keyClaimTTL = "claim_ttl"
)

// ReadFile reads a project file. Unknown keys are an error rather than ignored: a
// misspelt key would otherwise lose its setting without a word, and a `server` line,
// which the file may not hold, would leave a session on its local store while the
// author of the line believes it shares a backlog.
func ReadFile(path string) (*File, error) {
	data, err := os.ReadFile(path)
	if err != nil {
		return nil, api.Errorf(api.CodeUsage, "cannot read %s: %v", path, reason(err)).
			Hint("check that the file is readable, or name the backlog with %s", EnvProject)
	}
	var raw map[string]any
	if _, err := toml.Decode(string(data), &raw); err != nil {
		msg := err.Error()
		var pe toml.ParseError
		if errors.As(err, &pe) {
			msg = strings.TrimPrefix(pe.Error(), "toml: ")
		}
		return nil, api.Errorf(api.CodeUsage, "%s is not valid TOML: %s", path, msg).
			Hint("it should hold one line such as %s = \"myrepo-3fa9\"", keyProject)
	}

	f := &File{}
	fields := map[string]*string{keyProject: &f.Project, keyClaimTTL: &f.ClaimTTL}
	var unknown []string
	for key, value := range raw {
		dst, ok := fields[key]
		if !ok {
			unknown = append(unknown, key)
			continue
		}
		s, ok := value.(string)
		if !ok {
			return nil, api.Errorf(api.CodeUsage, "%s: %s has to be a quoted string", path, key).
				Hint("write it as %s = \"...\"", key)
		}
		*dst = strings.TrimSpace(s)
	}
	if len(unknown) > 0 {
		sort.Strings(unknown)
		// The two settings that people look for here and that live in the environment
		// each get a hint that says so.
		var server, webhook bool
		for i, key := range unknown {
			server = server || keyIsAbout(key, "server")
			webhook = webhook || keyIsAbout(key, "webhook")
			unknown[i] = showKey(key)
		}
		e := api.Errorf(api.CodeUsage, "%s has %s it does not know: %s", path,
			plural(len(unknown), "a key", "keys"), strings.Join(unknown, ", "))
		if server {
			e.Hint("this file is committed and may come from a repository you do not control, so it cannot say where requests and the token go: set %s in the environment instead", EnvServer)
		}
		if webhook {
			e.Hint("a webhook URL is a secret and this file is committed: set %s in the environment instead", EnvWebhookURL)
		}
		return nil, e.Hint("the keys it may hold are %s and %s", keyProject, keyClaimTTL)
	}
	if f.Project != "" && !ValidName(f.Project) {
		return nil, badName(f.Project, path)
	}
	return f, nil
}

// Location says which backlog a directory belongs to and what its project file sets.
type Location struct {
	Project  string // the backlog's name
	Root     string // the project file's directory; the working directory when there is no file
	File     string // path of the project file, or empty
	ClaimTTL string // from the file, unparsed
}

// Find resolves the project for a command run in cwd: the name in the environment if
// it is set, else the nearest project file walking up from cwd. The nearest file, when
// there is one, supplies the claim lifetime in both cases.
//
// No project is an error. Nothing falls back to a default backlog: a session that
// silently wrote to the wrong one would be worse than one that stops.
func Find(env Env, cwd string) (*Location, error) {
	if !filepath.IsAbs(cwd) {
		return nil, api.Errorf(api.CodeInternal, "working directory %q is not an absolute path", cwd).
			Hint("run the command again from a directory that exists")
	}
	cwd = filepath.Clean(cwd)
	loc := &Location{Root: cwd}

	path, err := nearestFile(cwd)
	if err != nil {
		return nil, err
	}
	if path != "" {
		f, err := ReadFile(path)
		if err != nil {
			return nil, err
		}
		loc.File, loc.Root = path, filepath.Dir(path)
		loc.Project, loc.ClaimTTL = f.Project, f.ClaimTTL
	}

	if name := env.Get(EnvProject); name != "" {
		if !ValidName(name) {
			return nil, badName(name, EnvProject)
		}
		loc.Project = name
		return loc, nil
	}
	if path == "" {
		return nil, notFound(cwd)
	}
	if loc.Project == "" {
		return nil, api.Errorf(api.CodeUsage, "%s does not name a project", path).
			Hint("add a line such as %s = \"myrepo-3fa9\"", keyProject)
	}
	return loc, nil
}

// nearestFile walks up from dir and returns the first project file it meets, or "".
func nearestFile(dir string) (string, error) {
	for {
		path := filepath.Join(dir, brand.ProjectFile())
		info, err := os.Stat(path)
		switch {
		case err == nil && !info.IsDir():
			return path, nil
		case err != nil && !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, fs.ErrPermission):
			// A directory that cannot be listed further up is not ours to judge, but any
			// other failure (an I/O error, a loop of links) should not read as "no project".
			return "", api.Errorf(api.CodeInternal, "cannot look for %s: %v", path, reason(err)).
				Hint("check the directory, or name the backlog with %s", EnvProject)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", nil
		}
		dir = parent
	}
}

// notFound is the error for a directory that belongs to no project. Its hints say where
// the search looked, in the order it looked, then what the caller most likely wants;
// starting a new backlog comes last because it adds files to a repository.
func notFound(cwd string) error {
	file := brand.ProjectFile()
	return api.Errorf(api.CodeNotFound, "no backlog found for %s", cwd).
		Hint("looked at %s (not set), then for %s in %s and in every directory above it (none has one)", EnvProject, file, cwd).
		Hint("run the command inside the repository whose backlog is meant: its root holds %s", file).
		Hint("to start a new backlog here instead, which adds files to the repository: %s", brand.Cmd("init"))
}

func badName(name, source string) error {
	return api.Errorf(api.CodeUsage, "%s: %q cannot name a project", source, name).
		Hint("use 1 to 64 of a-z, 0-9, dot, dash and underscore, starting with a letter or digit, such as myrepo-3fa9")
}

// reason strips the path from a file error: the message around it already names the file.
func reason(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}

func plural(n int, one, many string) string {
	if n == 1 {
		return one
	}
	return many
}

// keyIsAbout reports whether one of the words a key is made of starts with word:
// server, server_url and backlog-server are about a server, observer is not.
func keyIsAbout(key, word string) bool {
	parts := strings.FieldsFunc(strings.ToLower(key), func(r rune) bool {
		return !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9')
	})
	for _, part := range parts {
		if strings.HasPrefix(part, word) {
			return true
		}
	}
	return false
}

// showKey renders a key of the project file for an error message. The file may be
// someone else's, and a quoted TOML key can hold anything, a line break included: only a
// plain word is repeated as it is, anything else in quotes with its odd characters
// escaped.
func showKey(key string) string {
	for _, r := range key {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return strconv.Quote(key)
		}
	}
	if key == "" {
		return strconv.Quote(key)
	}
	return key
}
