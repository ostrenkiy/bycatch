package server

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"strings"
	"unicode"

	"github.com/ostrenkiy/tq/internal/api"
	"github.com/ostrenkiy/tq/internal/project"
)

// tokenSet holds a digest of each accepted token. Comparing digests keeps the
// comparison constant-time whatever the length of the token a caller presents.
type tokenSet [][sha256.Size]byte

func newTokenSet(tokens []string) (tokenSet, error) {
	if len(tokens) == 0 {
		return nil, api.Errorf(api.CodeInternal, "the server was given no token to accept").
			Hint("set %s, name a token file, or let the server generate a token", project.EnvServeTokens)
	}
	set := make(tokenSet, 0, len(tokens))
	for _, t := range tokens {
		if err := checkToken(t); err != nil {
			return nil, err
		}
		set = append(set, sha256.Sum256([]byte(t)))
	}
	return set, nil
}

// match reports whether presented is one of the accepted tokens. It looks at every
// token every time, so the answer takes as long for a wrong token as for a right one.
func (s tokenSet) match(presented string) bool {
	sum := sha256.Sum256([]byte(presented))
	found := 0
	for i := range s {
		found |= subtle.ConstantTimeCompare(sum[:], s[i][:])
	}
	return found == 1
}

// LoadTokens gathers the accepted tokens from the server's variable (comma separated)
// and from a token file (one per line; blank lines and lines starting with # are
// skipped). Both sources count when both are given. Tokens are never taken from the
// command line, where every user of the machine could read them.
//
// It returns no tokens and no error when neither source is configured: the caller then
// generates one.
func LoadTokens(fromEnv, file string) ([]string, error) {
	var tokens []string
	seen := map[string]bool{}
	add := func(t, source string) error {
		t = strings.TrimSpace(t)
		if t == "" || seen[t] {
			return nil
		}
		if err := checkToken(t); err != nil {
			e := api.AsError(err)
			e.Message = source + ": " + e.Message
			return e
		}
		seen[t] = true
		tokens = append(tokens, t)
		return nil
	}

	for _, t := range strings.Split(fromEnv, ",") {
		if err := add(t, project.EnvServeTokens); err != nil {
			return nil, err
		}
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
