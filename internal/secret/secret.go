// Package secret says whether a text looks as if it held a password or a key, for whoever copies
// text that nobody chose word by word.
//
// It goes by the look alone and errs on the side of yes: a text that is left out for nothing costs
// a reader a line, and a key that is copied can cost everything. It is no proof that a text is
// clean, so what it lets through is still kept as privately as the rest.
package secret

import (
	"path"
	"regexp"
	"strings"
	"unicode"
)

// names are the words that stand in front of a secret, in the languages that were at hand.
const names = `pass(?:word|wd|phrase|code)?|pwd|secret|token|api[ _-]?key|(?:access|private|encryption|signing|account|auth|secret)[ _-]?key|credentials?|authorization|cookie|otp|pin(?:[ _-]?code)?|` +
	`пароль|пароля|ключ|токен|passwort|kennwort|contraseña|clave|mot de passe|senha|hasło`

// nameParts are in every one of names. The expressions with names in them are slow, and most text
// holds none.
var nameParts = strings.Fields("pass pwd secret token key credential authorization cookie otp pin парол ключ токен kennwort contraseña clave senha hasło")

func hasName(text string) bool {
	text = strings.ToLower(text)
	for _, p := range nameParts {
		if strings.Contains(text, p) {
			return true
		}
	}
	return false
}

var (
	// known are the forms that say themselves what they are.
	known = regexp.MustCompile(`-----BEGIN [A-Z0-9 ]*PRIVATE KEY` +
		`|\b(?:gh[pousr]_|github_pat_|glpat-|sk-|[srp]k_(?:live|test)_|xox[a-z]-|xapp-|npm_|pypi-|hf_|dop_v1_|lin_(?:api|oauth)_|ntn_|secret_|shp[a-z]{2}_|ATATT|ya29\.|AIza|SG\.)[A-Za-z0-9_.=-]{12,}` +
		`|\b(?:AKIA|ASIA)[A-Z0-9]{12,}` +
		`|\beyJ[A-Za-z0-9_-]{8,}\.` +
		`|://[^/\s:@]*:[^/\s@]+@` + // https://ana:secret@example.com
		`|(?i:\b(?:bearer|basic)\s+[a-z0-9_.~+/=-]{12,})`)

	// named is a word for a secret, and what stands behind it.
	named = regexp.MustCompile(`(?i)(?:^|[^\p{L}])(?:[\p{L}\p{N}]+[_-])*(?:[\p{L}\p{N}]*(?:` + names + `))(?:[_-][\p{L}\p{N}]+)*["'` + "`" + `]?\s*(?::=|=>|==?|:|\s(?:is|was|lautet|ist|это|es|est)\s*:?\s)\s*(\S+)`)

	// flagged is the same on a command line, where a blank is enough.
	flagged = regexp.MustCompile(`(?i)--?(?:[a-z0-9]+-)*(?:` + names + `)[= ]\s*(\S+)`)

	run = regexp.MustCompile(`[A-Za-z0-9+=]{20,}`)
)

// harmless are words behind such a name that are no secret: types, and what is said about one.
var harmless = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`string str text bytes byte bool boolean int any null nil none undefined optional true false required
		wrong missing empty invalid incorrect expired unset set not no never always too also still only already now here there
		the a an in on at of for from to with without and or if when that this what where stored kept read sent shown printed checked
		used needed asked changed rotated accepted rejected refused lost gone leaked hashed encrypted falsch leer nicht неверный пустой не`) {
		harmless[w] = true
	}
}

// Likely reports whether the text looks as if it held a password or a key.
func Likely(text string) bool {
	if known.MatchString(text) {
		return true
	}
	for _, re := range []*regexp.Regexp{named, flagged} {
		if !hasName(text) {
			break
		}
		for _, m := range re.FindAllStringSubmatch(text, -1) {
			if value(m[1]) {
				return true
			}
		}
	}
	for _, s := range run.FindAllString(text, -1) {
		if random(s) {
			return true
		}
	}
	return false
}

// value reports whether what stands behind a name such as "password" can be the secret itself, and
// not a word about it, a piece of code that gets it, or a place for one.
func value(s string) bool {
	bare := strings.Trim(s, "\"'`.,;:!?()[]{}*")
	switch {
	case len(bare) < 3, harmless[strings.ToLower(bare)]:
		return false
	case strings.HasPrefix(bare, "$"), strings.HasPrefix(bare, "<"), strings.HasPrefix(bare, "%"), strings.Trim(bare, "xX.…•-") == "":
		return false // $TOKEN, <your key>, xxxx
	case strings.ContainsAny(s[:1], "\"'`"):
		return true
	case strings.Contains(s, "("):
		return false // token := read()
	case code.MatchString(bare):
		return false // cfg.Token, *string, os.environ["TOKEN"]
	}
	return true
}

var code = regexp.MustCompile(`^[*&]?[A-Za-z_][A-Za-z_]*(?:(?:\.|->|::)[A-Za-z_]+)+(?:\[.*)?$`)

// random reports whether letters and digits are mixed as in a key and not as in a name: how often
// the sort of character changes. Where a capital begins a word it does not count.
func random(s string) bool {
	class := func(r rune) int {
		switch {
		case unicode.IsDigit(r):
			return 1
		case unicode.IsUpper(r):
			return 2
		case unicode.IsLower(r):
			return 3
		}
		return 0
	}
	changes, digits, last := 0, 0, -1
	for _, r := range s {
		c := class(r)
		if c == 1 {
			digits++
		}
		if last >= 0 && c != last && !(last == 2 && c == 3) {
			changes++
		}
		last = c
	}
	return digits > 0 && changes*10 >= len(s)*3
}

// File reports whether a file is one that people keep secrets in, by its name.
func File(name string) bool {
	base := strings.ToLower(path.Base(strings.ReplaceAll(name, `\`, "/")))
	switch path.Ext(base) {
	case ".pem", ".key", ".p12", ".pfx", ".jks", ".keystore", ".kdbx", ".ppk", ".asc", ".gpg", ".tfstate", ".tfvars":
		return true
	}
	for _, part := range []string{"credential", "secret", "password", "passwd", "token"} {
		if strings.Contains(base, part) && !source[path.Ext(base)] {
			return true
		}
	}
	for _, start := range []string{".env", ".npmrc", ".netrc", "_netrc", ".pypirc", ".pgpass", ".htpasswd", ".git-credentials", "id_rsa", "id_dsa", "id_ecdsa", "id_ed25519"} {
		if strings.HasPrefix(base, start) {
			return true
		}
	}
	return strings.HasSuffix(base, ".env")
}

// source are the endings of files that are about secrets by name and hold code or prose.
var source = map[string]bool{".go": true, ".py": true, ".js": true, ".ts": true, ".tsx": true, ".jsx": true, ".rs": true, ".java": true, ".kt": true,
	".rb": true, ".c": true, ".h": true, ".cc": true, ".cpp": true, ".cs": true, ".php": true, ".swift": true, ".md": true}
