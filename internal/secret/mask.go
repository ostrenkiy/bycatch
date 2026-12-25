package secret

import (
	"regexp"
	"strings"
	"unicode"
)

// Hidden stands where a secret was.
const Hidden = "[hidden]"

// A place is where a secret can stand in a text: the group of the expression that holds it.
// Everything else of the match stays.
type place struct {
	re    *regexp.Regexp
	group int
	is    func(string) bool // nil: always
	where func(string) bool // only in a text that this is true of, because the expression is slow
}

var places = []place{
	{regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY(?: BLOCK)?-----.*?(?:-----END [A-Z ]*PRIVATE KEY(?: BLOCK)?-----|$)`), 0, nil, nil},
	{regexp.MustCompile(`(?i)https://(?:hooks\.slack\.com/(?:services|workflows)|(?:\w+\.)?discord(?:app)?\.com/api/webhooks)/(\S+)`), 1, nil, nil},
	{regexp.MustCompile(`(?i)\b[a-z][a-z0-9+.-]*://([^\s/@"'<>]+)@`), 1, nil, nil},
	// Keys that say by their first letters what they are.
	{regexp.MustCompile(`\b(?:sk[-_]|rk_|pk_live_|gh[pousr]_|github_pat_|glpat-|xox[a-z]-|xapp-|npm_|pypi-|AKIA|ASIA|AIza|ya29\.|hf_|lin_api_|lin_oauth_|ntn_|secret_|dop_v1_|SG\.|shpat_|whsec_|figd_|ATATT|eyJ)[A-Za-z0-9_\-./+=]{10,}`), 0, hasDigit, nil},
	{regexp.MustCompile(`\b[0-9]{8,10}:[A-Za-z0-9_-]{35}\b`), 0, nil, nil},
	{regexp.MustCompile(`(?i)\b(?:bearer|basic)\s+([a-z0-9._~+/=-]{12,})`), 1, nil, nil},
	// Words that are a secret together: only the line's end says where they stop.
	{regexp.MustCompile(`(?i)\b(?:passphrase|seed phrase|recovery (?:phrase|key|codes?)|mnemonic)["']?\s*(?::|=|\bis\b)\s*([^\n]+)`), 1, nil, nil},
	// Behind a name for one: a quoted text with everything in it, or one word.
	{regexp.MustCompile(`(?i)(?:` + names + `)[\w-]*["'` + "`" + `]*\s*(?::=|=>|=|:|\bis\b|\bwas\b|\blautet\b|\bist\b|это|\bes\b|\best\b)\s*("[^"\n]+"|'[^'\n]+'|` + "`[^`\\n]+`" + `)`), 1, nil, hasName},
	{named, 1, value, hasName},
	// The same in a sentence: "the password for the staging shop is X", "change the password to X",
	// "X is the password", "use X as the password", "the password X does not work".
	{regexp.MustCompile(`(?i)(?:` + spoken + `)(?:[ \t]+[\p{L}\p{N}'’_-]+){0,6}?[ \t]*(?::|=|[ \t](?:is|was|lautet|ist|это|es|est))[ \t]+(?:now[ \t]+|still[ \t]+|jetzt[ \t]+)?(\S+)`), 1, told, isSpoken},
	{regexp.MustCompile(`(?i)\b(?:chang|set|reset|geändert|ändere)[^.\n]{0,40}?(?:` + spoken + `)(?:[ \t]+[\p{L}\p{N}'’_-]+){0,6}?[ \t]+(?:to|auf)[ \t]+(\S+)`), 1, told, isSpoken},
	{regexp.MustCompile(`(?i)(\S+)[ \t]+(?:is|was|as|ist|als)[ \t]+(?:(?:the|our|my|your|a|das|mein|unser)[ \t]+)?(?:[\p{L}\p{N}_-]+[ \t]+)?(?:` + spoken + `)`), 1, told, isSpoken},
	{regexp.MustCompile(`(?i)(?:` + spoken + `)[ \t]+(\S+)`), 1, looksChosen, isSpoken},
	{flagged, 1, value, hasName},
	{regexp.MustCompile(`\b[0-9a-fA-F]{32,}\b`), 0, nil, nil},
	{regexp.MustCompile(`[A-Za-z0-9_+/=-]{20,}`), 0, mixed, nil},
	{run, 0, random, nil},
}

// spoken are the names that people give a password in a sentence, where a program would not.
const spoken = `password|passwd|passphrase|passcode|passwort|kennwort|пароль|contraseña|mot de passe|senha|` +
	`(?:magic|secret|code|pass)[ -]?word|(?:door|entry|access|alarm|safe)[ -]code|zauberwort|codewort|losungswort|кодовое слово`

// spokenParts are in every one of spoken.
var spokenParts = []string{
	"passw", "passphrase", "passcode", "pass word", "pass-word", "kennwort", "парол", "contraseña", "mot de passe", "senha",
	"magic word", "magic-word", "magicword", "secret word", "secret-word", "secretword", "code word", "code-word", "codeword", "codewort",
	"door code", "door-code", "entry code", "entry-code", "access code", "access-code", "alarm code", "alarm-code", "safe code", "safe-code",
	"zauberwort", "losungswort", "кодовое слово",
}

// isSpoken reports whether one of them can be in the text.
func isSpoken(text string) bool {
	text = strings.ToLower(text)
	for _, p := range spokenParts {
		if strings.Contains(text, p) {
			return true
		}
	}
	return false
}

// told is value for a sentence, in which more words can follow that are no secret.
func told(s string) bool {
	return value(s) && !following[strings.ToLower(strings.Trim(s, "\"'`.,;:!?()[]{}*"))]
}

// following are words that stand behind "the password for X is", or before "is the password".
var following = map[string]bool{}

func init() {
	for _, w := range strings.Fields(`it that this which what who one be been being have has do does did get log login use used using reset change update
		known unknown correct right okay ok good bad safe secure weak strong short long old new same different visible hidden public private
		plain clear mandatory optional ready done empty generated saved stored written typed entered checked sent shared given taken
		where why how when because before after they you we he she people somebody someone everybody nobody our my your their his her its
		add show hide enter type store save send check test keep see make let work works about into by via per more less very too out up down off on
		ist war das der die ein eine nicht noch schon`) {
		following[w] = true
	}
}

// Mask is for a reader who needs the rest of the text: it puts Hidden in the place of every secret
// that it recognises. It also returns the secrets, so that a caller with more texts of the same
// origin can hide them there too.
//
// An expression can be wrong about where a secret ends. So what is left is looked at once more as
// Likely does, and a line that still looks like one goes as a whole.
func Mask(text string) (masked string, found []string) {
	if alone := strings.TrimSpace(text); typedAlone(alone) {
		return Hidden, []string{alone}
	}
	for _, p := range places {
		if p.where != nil && !p.where(text) {
			continue
		}
		text = p.hide(text, func(s string) { found = append(found, s) })
	}
	if !stillLikely(text) {
		return text, found
	}
	lines := strings.Split(text, "\n")
	for i, line := range lines {
		if stillLikely(line) {
			lines[i] = Hidden
			found = append(found, strings.TrimSpace(line))
		}
	}
	if text = strings.Join(lines, "\n"); stillLikely(text) {
		return Hidden, append(found, strings.TrimSpace(text))
	}
	return text, found
}

// stillLikely is Likely for a text in which secrets are hidden already.
func stillLikely(text string) bool { return Likely(strings.ReplaceAll(text, Hidden, "$")) }

func (p place) hide(text string, found func(string)) string {
	var b strings.Builder
	done := 0
	for _, m := range p.re.FindAllStringSubmatchIndex(text, -1) {
		from, to := m[2*p.group], m[2*p.group+1]
		if from < done {
			continue
		}
		whole := text[from:to]
		// Quotes and the full stop or bracket behind a word belong to the sentence.
		s := strings.TrimLeft(strings.TrimRight(whole, "\"'`.,;:)]}"), "\"'`")
		if s == "" || strings.Contains(s, Hidden) || p.is != nil && !p.is(whole) {
			continue
		}
		at := from + strings.Index(whole, s)
		b.WriteString(text[done:at])
		b.WriteString(Hidden)
		done = at + len(s)
		found(s)
	}
	if done == 0 {
		return text
	}
	b.WriteString(text[done:])
	return b.String()
}

// Elsewhere hides secrets that were recognised in one text wherever they stand in another. Short
// ones and plain words are left alone: they would take ordinary text with them.
func Elsewhere(text string, found []string) (masked string, hidden int) {
	for _, s := range found {
		if len(s) < 6 || !looksChosen(s) {
			continue
		}
		if n := strings.Count(text, s); n > 0 {
			text, hidden = strings.ReplaceAll(text, s, Hidden), hidden+n
		}
	}
	return text, hidden
}

func hasDigit(s string) bool { return strings.ContainsAny(s, "0123456789") }

type classes struct{ lower, upper, digit, symbol, strong bool }

func classesOf(s string) (c classes) {
	for _, r := range s {
		switch {
		case unicode.IsDigit(r):
			c.digit = true
		case unicode.IsUpper(r):
			c.upper = true
		case unicode.IsLetter(r):
			c.lower = true
		default:
			c.symbol = true
			c.strong = c.strong || !strings.ContainsRune(`-.,_:;()'"`, r)
		}
	}
	return c
}

// looksChosen tells a password from the next word of a sentence ("the password is wrong").
func looksChosen(s string) bool {
	s = strings.TrimRight(s, ".,;:!?)]}")
	if len(s) < 4 {
		return false
	}
	c := classesOf(s)
	return c.digit || c.strong || c.lower && c.upper && s != strings.ToUpper(s[:1])+strings.ToLower(s[1:])
}

// mixed counts how often a run changes between small letters, capitals and digits, as random
// does, for runs that can also be a path, a date or the id of a session.
func mixed(s string) bool {
	c := classesOf(s)
	if !c.lower || !c.upper || !c.digit {
		return false
	}
	class := func(b byte) int {
		switch {
		case b >= '0' && b <= '9':
			return 1
		case b >= 'A' && b <= 'Z':
			return 2
		case b >= 'a' && b <= 'z':
			return 3
		}
		return 0
	}
	changes := 0
	for i := 1; i < len(s); i++ {
		if a, b := class(s[i-1]), class(s[i]); a != 0 && b != 0 && a != b {
			changes++
		}
	}
	return changes*10 >= len(s)*3
}

// typedAlone is a message that is one word, and a word that nobody writes: what a person
// sends who was asked for a password.
func typedAlone(s string) bool {
	if len(s) < 8 || len(s) > 128 || strings.ContainsAny(s, " \t\n/\\") || strings.ContainsAny(s[:1], "@#") || strings.Contains(s, Hidden) {
		return false
	}
	c := classesOf(s)
	return c.lower && c.digit && (c.upper || c.strong)
}
