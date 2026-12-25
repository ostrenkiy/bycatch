package server

import (
	"cmp"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strings"
	"unicode"

	"github.com/ostrenkiy/bycatch/internal/api"
	"github.com/ostrenkiy/bycatch/internal/project"
)

// Key is a bearer token that a server accepts, and what it stands for.
type Key struct {
	Token string

	// Name says whose key it is: a person or a cloud environment. The server writes it on
	// what comes with the key. Empty for a key that says nothing.
	Name string

	// Projects are the ones it opens; none means every project of the server.
	Projects []string
}

// opens reports whether the key opens a project.
func (k *Key) opens(project string) bool {
	return len(k.Projects) == 0 || slices.Contains(k.Projects, project)
}

// keySet holds a digest of each accepted token. Comparing digests keeps the comparison
// constant-time whatever the length of the token a caller presents.
type keySet []struct {
	sum [sha256.Size]byte
	key Key
}

func newKeySet(tokens []string, keys []Key) (keySet, error) {
	all := make([]Key, 0, len(tokens)+len(keys))
	for _, t := range tokens {
		all = append(all, Key{Token: t})
	}
	all = append(all, keys...)
	if len(all) == 0 {
		return nil, api.Errorf(api.CodeInternal, "the server was given no token to accept").
			Hint("set %s, name a token file, or let the server generate a token", project.EnvServeTokens)
	}
	set := make(keySet, len(all))
	for i, k := range all {
		if err := checkToken(k.Token); err != nil {
			return nil, err
		}
		set[i].sum = sha256.Sum256([]byte(k.Token))
		k.Token = "" // not needed any more
		set[i].key = k
	}
	return set, nil
}

// match returns the key that was presented, or nil. It looks at every key every time, so
// the answer takes as long for a wrong token as for a right one.
func (s keySet) match(presented string) *Key {
	sum := sha256.Sum256([]byte(presented))
	found := -1
	for i := range s {
		found = subtle.ConstantTimeSelect(subtle.ConstantTimeCompare(sum[:], s[i].sum[:]), i, found)
	}
	if found < 0 {
		return nil
	}
	return &s[found].key
}

// keyForm is how a key with a name is written.
const keyForm = "NAME: TOKEN PROJECT PROJECT, where no PROJECT means every one"

var keyNamed = regexp.MustCompile(`^(\S*):(?:\s+(.*))?$`)

// parseKey reads one entry: a token alone, or a name with a colon, a token, and the projects
// it opens. The blank behind the colon is what tells the two apart: a token holds none. Two
// words without a colon stay an error, so that a passphrase is not taken for a name and a
// short key.
func parseKey(entry string) (Key, error) {
	bad := func(format string, args ...any) (Key, error) {
		return Key{}, api.Errorf(api.CodeUsage, format, args...).Hint("write %s", keyForm)
	}
	m := keyNamed.FindStringSubmatch(entry)
	if m == nil || !strings.HasSuffix(entry, ":") && m[2] == "" {
		return Key{Token: entry}, checkToken(entry)
	}
	words := strings.Fields(m[2])
	k := Key{Name: m[1]}
	if !keyName.MatchString(k.Name) {
		return bad("the name of a key is 1 to 40 letters, digits, dots, dashes and underscores")
	}
	if len(words) == 0 {
		return bad("there is no key behind the name %s", k.Name)
	}
	k.Token = words[0]
	if err := checkToken(k.Token); err != nil {
		return Key{}, err
	}
	for _, p := range words[1:] {
		if !project.ValidName(p) {
			return bad("the key of %s names %q, which cannot be a project", k.Name, p)
		}
		k.Projects = append(k.Projects, p)
	}
	return k, nil
}

var keyName = regexp.MustCompile(`^[A-Za-z0-9._-]{1,40}$`)

// LoadTokens gathers the accepted tokens from the server's variable (comma separated)
// and from a token file (one per line; blank lines and lines starting with # are
// skipped), each a token alone or with a name and projects (parseKey). Both sources count
// when both are given. Tokens are never taken from the
// command line, where every user of the machine could read them.
//
// It returns no tokens and no error when neither source is configured: the caller then
// generates one.
func LoadTokens(fromEnv, file string) ([]Key, error) {
	var tokens []Key
	seen := map[string]Key{}
	add := func(t, source string) error {
		t = strings.TrimSpace(t)
		if t == "" {
			return nil
		}
		k, err := parseKey(t)
		if err != nil {
			e := api.AsError(err)
			e.Message = source + ": " + e.Message
			return e
		}
		if old, ok := seen[k.Token]; ok {
			if k.Name == "" && old.Name == "" {
				return nil
			}
			// One of the two would silently decide what the key opens.
			return api.Errorf(api.CodeUsage, "%s: the same key is there twice, for %s", source, cmp.Or(k.Name, old.Name)).
				Hint("give each its own key, and name all its projects in one line")
		}
		seen[k.Token] = k
		tokens = append(tokens, k)
		return nil
	}

	for _, t := range strings.Split(fromEnv, ",") {
		if err := add(t, project.EnvServeTokens); err != nil {
			return nil, err
		}
	}
	// A comma between two projects ends the entry, and the second project would be a key by
	// itself, one that opens everything and that anybody can guess. So where one entry of the
	// variable has a name, all have. In the file every key has a line, and this cannot happen.
	named := slices.ContainsFunc(tokens, func(k Key) bool { return k.Name != "" })
	if named && slices.ContainsFunc(tokens, func(k Key) bool { return k.Name == "" }) {
		return nil, api.Errorf(api.CodeUsage, "%s holds keys with a name and one without a name", project.EnvServeTokens).
			Hint("between two projects of a key stands a blank and no comma: write %s", keyForm).
			Hint("give every key there a name, or use a token file")
	}
	if file != "" {
		data, err := os.ReadFile(file)
		if err != nil {
			var pe *fs.PathError
			if errors.As(err, &pe) {
				err = pe.Err
			}
			return nil, api.Errorf(api.CodeUsage, "cannot read the token file %s: %v", file, err).
				Hint("write one token per line into a file only you can read, or set %s", project.EnvServeTokens)
		}
		before := len(tokens)
		for _, line := range strings.Split(string(data), "\n") {
			line = strings.TrimSpace(line)
			if strings.HasPrefix(line, "#") {
				continue
			}
			if err := add(line, file); err != nil {
				return nil, err
			}
		}
		// A file that was named but holds nothing is a mistake; quietly generating a
		// token instead would leave the operator's clients locked out.
		if len(tokens) == before && len(tokens) == 0 {
			return nil, api.Errorf(api.CodeUsage, "the token file %s holds no token", file).
				Hint("write one token per line; lines starting with # are comments")
		}
	}
	return tokens, nil
}

// checkToken rejects a token that cannot travel in an Authorization header.
func checkToken(t string) error {
	if t == "" {
		return api.Errorf(api.CodeUsage, "a token is empty").Hint("use a long random string")
	}
	for _, r := range t {
		if unicode.IsSpace(r) || unicode.IsControl(r) || r > unicode.MaxASCII {
			return api.Errorf(api.CodeUsage, "a token holds a character that cannot be sent in a header").
				Hint("use letters, digits and punctuation without spaces")
		}
	}
	return nil
}

// GenerateToken returns a fresh random token: 32 bytes as hex.
func GenerateToken() (string, error) {
	var b [32]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", api.Errorf(api.CodeInternal, "cannot generate a token: %v", err).
			Hint("set %s to a token of your own", project.EnvServeTokens)
	}
	return hex.EncodeToString(b[:]), nil
}
