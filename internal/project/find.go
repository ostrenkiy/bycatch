package project

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"

	"github.com/BurntSushi/toml"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/brand"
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

// MaxFileBytes is the largest project file that is read. The file holds a line or two;
// this leaves room for a screen of comments around them.
//
// The bound is this low on purpose. The file may come from a repository the user does
// not control, every command run below it reads it, and what the TOML parser spends on
// a text grows with the square of how deep the text nests: 4 KiB of nested keys take
// 80 ms to refuse, 64 KiB take twenty seconds, and 6 MiB of nested brackets end the
// process with a stack overflow that nothing recovers from.
const MaxFileBytes = 4 << 10

// ReadFile reads a project file. Unknown keys are an error rather than ignored: a
// misspelt key would otherwise lose its setting without a word, and a `server` line,
// which the file may not hold, would leave a session on its local store while the
// author of the line believes it shares a backlog.
//
// What it reads is a regular file of at most MaxFileBytes, looked at before it is
// opened. A clone can bring anything under the file's name: a link to a named pipe
// would otherwise hold every command for ever, a link to a device would be read until
// memory runs out. A link to a regular file is followed.
func ReadFile(path string) (*File, error) {
	data, err := readSmallFile(path)
	if err != nil {
		return nil, err
	}
	shown := showPath(path)
	var raw map[string]any
	if _, err := toml.Decode(string(data), &raw); err != nil {
		msg := err.Error()
		var pe toml.ParseError
		if errors.As(err, &pe) {
			msg = strings.TrimPrefix(pe.Error(), "toml: ")
		}
		return nil, api.Errorf(api.CodeUsage, "%s is not valid TOML: %s", shown, msg).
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
			return nil, api.Errorf(api.CodeUsage, "%s: %s has to be a quoted string", shown, key).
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
		e := api.Errorf(api.CodeUsage, "%s has %s it does not know: %s", shown,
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
		return nil, badName(f.Project, shown)
	}
	return f, nil
}

// readSmallFile returns the content of the project file at path, or says why it is not
// one to read.
func readSmallFile(path string) ([]byte, error) {
	unreadable := func(err error) error {
		return api.Errorf(api.CodeUsage, "cannot read %s: %v", showPath(path), reason(err)).
			Hint("check that the file can be read by the user who runs the command")
	}
	// Stat follows a link and opens nothing: a device or a pipe behind the name is
	// recognised without touching it.
	info, err := os.Stat(path)
	if err != nil {
		return nil, unreadable(err)
	}
	if !info.Mode().IsRegular() {
		return nil, notAFile(path, info.Mode())
	}
	if info.Size() > MaxFileBytes {
		return nil, tooLarge(path, info.Size())
	}

	f, err := os.Open(path)
	if err != nil {
		return nil, unreadable(err)
	}
	defer f.Close()
	// What was opened is what counts, should the name have changed hands in between.
	if info, err = f.Stat(); err != nil {
		return nil, unreadable(err)
	}
	if !info.Mode().IsRegular() {
		return nil, notAFile(path, info.Mode())
	}
	data, over, err := readAtMost(f, MaxFileBytes)
	switch {
	case err != nil:
		return nil, unreadable(err)
	case over:
		return nil, tooLarge(path, -1)
	}
	return data, nil
}

// readAtMost reads r to its end, or to one byte past limit and no further. over says
// that there was more than limit: the size a file reports is a hint, and what bounds the
// memory a project file can cost is this count.
func readAtMost(r io.Reader, limit int64) (data []byte, over bool, err error) {
	data, err = io.ReadAll(io.LimitReader(r, limit+1))
	if err != nil {
		return nil, false, err
	}
	if int64(len(data)) > limit {
		return nil, true, nil
	}
	return data, false, nil
}

// notAFile is the error for something under the project file's name that is not a
// regular file. It is refused, never skipped: the search does not go on to a file
// further up as if this one were not there.
func notAFile(path string, mode fs.FileMode) error {
	kind := "a special file"
	switch {
	case mode.IsDir():
		kind = "a directory"
	case mode&fs.ModeNamedPipe != 0:
		kind = "a named pipe"
	case mode&fs.ModeSocket != 0:
		kind = "a socket"
	case mode&fs.ModeDevice != 0:
		kind = "a device"
	}
	return api.Errorf(api.CodeUsage, "%s is %s, not a regular file, so it was not read", showPath(path), kind).
		Hint("replace it with a plain text file that holds one line such as %s = \"myrepo-3fa9\"", keyProject)
}

// tooLarge is the error for a project file over the limit. size is what the file
// reports, or negative when reading it found more than it reported.
func tooLarge(path string, size int64) error {
	limit, shown := MaxFileBytes>>10, showPath(path)
	e := api.Errorf(api.CodeUsage, "%s is larger than a project file may be (%d KiB), so it was not read", shown, limit)
	if size >= 0 {
		e = api.Errorf(api.CodeUsage, "%s is %d KiB, larger than a project file may be (%d KiB), so it was not read", shown, (size+1023)>>10, limit)
	}
	return e.Hint("it should hold one line such as %s = \"myrepo-3fa9\" and little else: move the rest out of it", keyProject)
}

// Location says which backlog a directory belongs to and what its project file sets.
type Location struct {
	Project  string // the backlog's name
	Root     string // the project file's directory; the working directory when there is no file
	File     string // path of the project file, or empty
	ClaimTTL string // from the file, unparsed

	// FromEnv says that the environment named the project, not the project file.
	FromEnv bool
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
		loc.Project, loc.FromEnv = name, true
		return loc, nil
	}
	if path == "" {
		return nil, notFound(cwd)
	}
	if loc.Project == "" {
		return nil, api.Errorf(api.CodeUsage, "%s does not name a project", showPath(path)).
			Hint("add a line such as %s = \"myrepo-3fa9\"", keyProject)
	}
	return loc, nil
}

// FileIn returns where the project file of a directory is, whether or not it has one.
func FileIn(dir string) string {
	return brand.Settled(filepath.Join(dir, brand.ProjectFile()), filepath.Join(dir, brand.FormerProjectFile()))
}

// nearestFile walks up from dir and returns the first project file it meets, or "".
// Whatever bears the file's name and is not a directory is that file: a pipe or a
// device there is ReadFile's to refuse, not something to walk past. Neither is a link
// under that name whose target is missing or out of reach. To a look through the link
// nothing is there, and the search would go on to the project file of a directory
// further up and work on that backlog without a word: so the name itself is looked at
// as well.
func nearestFile(dir string) (string, error) {
	for {
		path := FileIn(dir)
		info, err := os.Stat(path)
		switch {
		case err == nil && !info.IsDir():
			return path, nil
		case errors.Is(err, fs.ErrNotExist) || errors.Is(err, fs.ErrPermission):
			// Nothing by that name, or a directory further up that may not be looked
			// into, which is not ours to judge: the walk goes on, unless the name is
			// there and is a link.
			if link, lerr := os.Lstat(path); lerr == nil && link.Mode()&fs.ModeSymlink != 0 {
				return "", deadLink(path, err)
			}
		case err != nil:
			// Any other failure (an I/O error, a loop of links) should not read as "no
			// project" either.
			return "", api.Errorf(api.CodeInternal, "cannot look for %s: %v", showPath(path), reason(err)).
				Hint("look at what is at that path, a link that leads back to itself for instance, and repair or remove it")
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", nil
		}
		dir = parent
	}
}

// deadLink is the error for a project file that is a link to something that is not
// there or cannot be reached; err is what following the link came to. The part of a
// checkout it points into was not fetched (a submodule, a sparse checkout), or the link
// was committed on another machine with a path of that machine. Like everything else
// under the file's name it is refused, never skipped.
func deadLink(path string, err error) error {
	to := "a file"
	if target, rerr := os.Readlink(path); rerr == nil {
		to = showPath(target)
	}
	if errors.Is(err, fs.ErrPermission) {
		return api.Errorf(api.CodeUsage, "%s is a link to %s, which the user who runs the command may not reach, so no project file was read", showPath(path), to).
			Hint("check the permissions of the directories on the way to what the link points to").
			Hint("or replace the link with a plain text file that holds one line such as %s = \"myrepo-3fa9\"", keyProject)
	}
	return api.Errorf(api.CodeUsage, "%s is a link to %s, which is not there, so no project file was read", showPath(path), to).
		Hint("fetch what the link points into, a submodule or a part of the checkout that was left out for instance").
		Hint("or replace the link with a plain text file that holds one line such as %s = \"myrepo-3fa9\"", keyProject)
}

// notFound is the error for a directory that belongs to no project. Its hints say where
// the search looked, in the order it looked, then what the caller most likely wants;
// starting a new backlog comes last because it adds files to a repository.
func notFound(cwd string) error {
	file, shown := brand.ProjectFile(), showPath(cwd)
	return api.Errorf(api.CodeNotFound, "no backlog found for %s", shown).
		Hint("looked at %s (not set), then for %s in %s and in every directory above it (none has one)", EnvProject, file, shown).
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

// showPath renders a path for an error message or a hint. A path is one line by
// definition, and the names in it may be someone else's: a clone brings its directories,
// and Git stores a name with a line break in it. The command line prints a newline and
// a tab as they are, so a path that holds one would go on as further lines of the
// error, in whatever shape its author chose. A path with a line break or a tab in it
// is therefore shown in quotes with those spelt out, in the JSON form of the error as
// well; any other path is repeated as it is.
func showPath(path string) string {
	if strings.ContainsAny(path, "\n\r\t") {
		return strconv.Quote(path)
	}
	return path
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
